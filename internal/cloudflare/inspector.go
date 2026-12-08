package cloudflare

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tunnel-manager/internal/project"
	"tunnel-manager/internal/winproc"
)

type ConnectorInstance struct {
	PID              uint32 `json:"pid"`
	MetricsPort      int    `json:"metricsPort"`
	Kind             string `json:"kind"` // "zerotrust" | "quick" | "unknown"
	Managed          bool   `json:"managed"`
	Ready            bool   `json:"ready"`
	ReadyConnections int    `json:"readyConnections"`
	ConnectorID      string `json:"connectorId,omitempty"`
	ConfigVersion    int    `json:"configVersion,omitempty"`
	TotalRequests    int64  `json:"totalRequests"`
	RequestErrors    int64  `json:"requestErrors"`
	ActiveRequests   int64  `json:"activeRequests"`
}

type IngressRoute struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"` // "zerotrust" | "quick"
	Hostname     string `json:"hostname"`
	Path         string `json:"path,omitempty"`
	PublicURL    string `json:"publicUrl"`
	Service      string `json:"service"`
	TargetPort   int    `json:"targetPort"`
	OriginOnline bool   `json:"originOnline"`
	ConnectorPID uint32 `json:"connectorPid"`
	Managed      bool   `json:"managed"`
	Status       string `json:"status"` // "online" | "offline_origin" | "starting"
}

type TunnelSnapshot struct {
	Connectors   []ConnectorInstance           `json:"connectors"`
	Routes       []IngressRoute                `json:"routes"`
	BadgesByPort map[int][]project.TunnelBadge `json:"-"`
}

type ManagedQuickMeta struct {
	ID         string
	TargetPort int
	PublicURL  string
	Status     string
}

var (
	cmdURLPortRe = regexp.MustCompile(`(?i)(?:--url[\s=]+|https?://)(?:localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0):(\d+)`)
)

func InspectAllCloudflared(
	ctx context.Context,
	listeners []winproc.TCPListener,
	activePorts map[int]bool,
	managedByPID map[uint32]ManagedQuickMeta,
) TunnelSnapshot {
	snap := winproc.SnapshotAllProcesses()

	// Find all TCP ports owned by cloudflared processes.
	type cfEndpoint struct {
		pid  uint32
		port int
	}
	var endpoints []cfEndpoint
	seenEP := make(map[string]bool)

	for _, l := range listeners {
		pEntry, ok := snap[l.PID]
		if !ok {
			continue
		}
		pName := strings.ToLower(strings.TrimSuffix(pEntry.Name, ".exe"))
		if pName != "cloudflared" {
			continue
		}
		key := fmt.Sprintf("%d:%d", l.PID, l.Port)
		if seenEP[key] {
			continue
		}
		seenEP[key] = true
		endpoints = append(endpoints, cfEndpoint{pid: l.PID, port: l.Port})
	}

	client := &http.Client{Timeout: 600 * time.Millisecond}

	type probeResult struct {
		connector *ConnectorInstance
		routes    []IngressRoute
	}

	results := make([]probeResult, len(endpoints))
	var wg sync.WaitGroup
	for i, ep := range endpoints {
		wg.Add(1)
		go func(idx int, item cfEndpoint) {
			defer wg.Done()
			c, r := probeMetricsEndpoint(ctx, client, item.pid, item.port, snap, activePorts, managedByPID)
			results[idx] = probeResult{connector: c, routes: r}
		}(i, ep)
	}
	wg.Wait()

	out := TunnelSnapshot{
		Connectors:   make([]ConnectorInstance, 0, len(endpoints)),
		Routes:       make([]IngressRoute, 0, 8),
		BadgesByPort: make(map[int][]project.TunnelBadge),
	}

	coveredPID := make(map[uint32]bool)
	for _, res := range results {
		if res.connector == nil {
			continue
		}
		coveredPID[res.connector.PID] = true
		out.Connectors = append(out.Connectors, *res.connector)
		out.Routes = append(out.Routes, res.routes...)
	}

	// Include managed quick tunnels that are still starting up before their metrics socket binds.
	for pid, meta := range managedByPID {
		if coveredPID[pid] {
			continue
		}
		pubURL := meta.PublicURL
		hostname := strings.TrimPrefix(strings.TrimPrefix(pubURL, "https://"), "http://")
		status := meta.Status
		if status == "" {
			status = "starting"
		}
		out.Connectors = append(out.Connectors, ConnectorInstance{
			PID:     pid,
			Kind:    "quick",
			Managed: true,
			Ready:   pubURL != "",
		})
		out.Routes = append(out.Routes, IngressRoute{
			ID:           meta.ID,
			Kind:         "quick",
			Hostname:     hostname,
			PublicURL:    pubURL,
			Service:      fmt.Sprintf("http://127.0.0.1:%d", meta.TargetPort),
			TargetPort:   meta.TargetPort,
			OriginOnline: activePorts[meta.TargetPort],
			ConnectorPID: pid,
			Managed:      true,
			Status:       status,
		})
	}

	sort.Slice(out.Connectors, func(i, j int) bool {
		if out.Connectors[i].Kind != out.Connectors[j].Kind {
			return out.Connectors[i].Kind > out.Connectors[j].Kind // zerotrust first
		}
		return out.Connectors[i].PID < out.Connectors[j].PID
	})

	sort.Slice(out.Routes, func(i, j int) bool {
		if out.Routes[i].Kind != out.Routes[j].Kind {
			return out.Routes[i].Kind > out.Routes[j].Kind // zerotrust first
		}
		if out.Routes[i].TargetPort != out.Routes[j].TargetPort {
			return out.Routes[i].TargetPort < out.Routes[j].TargetPort
		}
		return out.Routes[i].Hostname < out.Routes[j].Hostname
	})

	for _, r := range out.Routes {
		if r.TargetPort <= 0 {
			continue
		}
		out.BadgesByPort[r.TargetPort] = append(out.BadgesByPort[r.TargetPort], project.TunnelBadge{
			ID:        r.ID,
			Kind:      r.Kind,
			PublicURL: r.PublicURL,
			Hostname:  r.Hostname,
			Path:      r.Path,
			Managed:   r.Managed,
			Status:    r.Status,
		})
	}

	return out
}

func probeMetricsEndpoint(
	ctx context.Context,
	client *http.Client,
	pid uint32,
	metricsPort int,
	snap map[uint32]winproc.ProcessSnapshotEntry,
	activePorts map[int]bool,
	managedByPID map[uint32]ManagedQuickMeta,
) (*ConnectorInstance, []IngressRoute) {
	base := fmt.Sprintf("http://127.0.0.1:%d", metricsPort)

	var readyDoc struct {
		Status           int    `json:"status"`
		ReadyConnections int    `json:"readyConnections"`
		ConnectorID      string `json:"connectorId"`
	}
	readyOK := fetchJSON(ctx, client, base+"/ready", &readyDoc) == nil

	var qtDoc struct {
		Hostname string `json:"hostname"`
	}
	qtOK := fetchJSON(ctx, client, base+"/quicktunnel", &qtDoc) == nil

	var cfgDoc struct {
		Version int `json:"version"`
		Config  struct {
			Ingress []struct {
				Hostname string `json:"hostname"`
				Path     string `json:"path"`
				Service  string `json:"service"`
			} `json:"ingress"`
		} `json:"config"`
	}
	cfgOK := fetchJSON(ctx, client, base+"/config", &cfgDoc) == nil

	if !readyOK && !qtOK && !cfgOK {
		return nil, nil
	}

	managedMeta, isManaged := managedByPID[pid]
	conn := &ConnectorInstance{
		PID:              pid,
		MetricsPort:      metricsPort,
		Kind:             "unknown",
		Managed:          isManaged,
		Ready:            readyDoc.ReadyConnections > 0 || readyDoc.Status == 200,
		ReadyConnections: readyDoc.ReadyConnections,
		ConnectorID:      readyDoc.ConnectorID,
		ConfigVersion:    cfgDoc.Version,
	}

	if metricsBody, err := fetchText(ctx, client, base+"/metrics"); err == nil {
		parsePrometheusMetrics(metricsBody, conn)
	}

	var routes []IngressRoute

	// Case 1: Quick Tunnel
	if qtDoc.Hostname != "" || isManaged {
		conn.Kind = "quick"
		hostname := strings.TrimSpace(qtDoc.Hostname)
		pubURL := ""
		if hostname != "" {
			pubURL = "https://" + hostname
		} else if managedMeta.PublicURL != "" {
			pubURL = managedMeta.PublicURL
			hostname = strings.TrimPrefix(pubURL, "https://")
		}

		targetPort := managedMeta.TargetPort
		serviceURL := ""
		if targetPort == 0 {
			for _, ing := range cfgDoc.Config.Ingress {
				if p := ParseServicePort(ing.Service); p > 0 {
					targetPort = p
					serviceURL = ing.Service
					break
				}
			}
		}
		if targetPort == 0 {
			pInfo := winproc.InspectProcess(pid, snap)
			if m := cmdURLPortRe.FindStringSubmatch(pInfo.CommandLine); len(m) == 2 {
				targetPort, _ = strconv.Atoi(m[1])
			}
		}
		if serviceURL == "" && targetPort > 0 {
			serviceURL = fmt.Sprintf("http://127.0.0.1:%d", targetPort)
		}

		routeID := managedMeta.ID
		if routeID == "" {
			routeID = fmt.Sprintf("qt-%d", pid)
		}
		online := targetPort > 0 && activePorts[targetPort]
		status := "online"
		if pubURL == "" {
			status = "starting"
		} else if !online {
			status = "offline_origin"
		}

		routes = append(routes, IngressRoute{
			ID:           routeID,
			Kind:         "quick",
			Hostname:     hostname,
			PublicURL:    pubURL,
			Service:      serviceURL,
			TargetPort:   targetPort,
			OriginOnline: online,
			ConnectorPID: pid,
			Managed:      isManaged,
			Status:       status,
		})
		return conn, routes
	}

	// Case 2: Zero Trust / Named Tunnel with ingress config
	if len(cfgDoc.Config.Ingress) > 0 {
		conn.Kind = "zerotrust"
		for idx, ing := range cfgDoc.Config.Ingress {
			if strings.HasPrefix(strings.ToLower(ing.Service), "http_status:") && ing.Hostname == "" {
				continue
			}
			port := ParseServicePort(ing.Service)
			pubURL := ""
			if ing.Hostname != "" {
				pubURL = "https://" + ing.Hostname
			}
			online := port > 0 && activePorts[port]
			status := "online"
			if port > 0 && !online {
				status = "offline_origin"
			}
			routes = append(routes, IngressRoute{
				ID:           fmt.Sprintf("zt-%d-%d", pid, idx),
				Kind:         "zerotrust",
				Hostname:     ing.Hostname,
				Path:         ing.Path,
				PublicURL:    pubURL,
				Service:      ing.Service,
				TargetPort:   port,
				OriginOnline: online,
				ConnectorPID: pid,
				Managed:      false,
				Status:       status,
			})
		}
	}

	return conn, routes
}

func ParseServicePort(service string) int {
	service = strings.TrimSpace(service)
	if service == "" || strings.HasPrefix(strings.ToLower(service), "http_status:") {
		return 0
	}
	if !strings.Contains(service, "://") {
		service = "http://" + service
	}
	u, err := url.Parse(service)
	if err != nil {
		return 0
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && host != "127.0.0.1" && host != "::1" && host != "0.0.0.0" {
		return 0
	}
	portStr := u.Port()
	if portStr == "" {
		if u.Scheme == "https" {
			return 443
		}
		if u.Scheme == "http" {
			return 80
		}
		return 0
	}
	_, portNumStr, err := net.SplitHostPort(u.Host)
	if err == nil {
		portStr = portNumStr
	}
	p, _ := strconv.Atoi(portStr)
	return p
}

func parsePrometheusMetrics(body string, conn *ConnectorInstance) {
	lines := strings.Split(body, "\n")
	var totalResp int64
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "cloudflared_tunnel_response_by_code{"):
			totalResp += parsePromValue(line)
		case strings.HasPrefix(line, "cloudflared_tunnel_total_requests "):
			if v := parsePromValue(line); v > totalResp {
				totalResp = v
			}
		case strings.HasPrefix(line, "cloudflared_tunnel_request_errors "):
			conn.RequestErrors = parsePromValue(line)
		case strings.HasPrefix(line, "cloudflared_tunnel_concurrent_requests_per_tunnel "):
			conn.ActiveRequests = parsePromValue(line)
		case strings.HasPrefix(line, "cloudflared_tunnel_ha_connections "):
			if v := int(parsePromValue(line)); v > conn.ReadyConnections {
				conn.ReadyConnections = v
			}
		}
	}
	conn.TotalRequests = totalResp
}

func parsePromValue(line string) int64 {
	idx := strings.LastIndexAny(line, " \t")
	if idx < 0 {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(line[idx+1:]), 64)
	if err != nil {
		return 0
	}
	return int64(f)
}

func fetchJSON(ctx context.Context, client *http.Client, target string, dest any) error {
	body, err := fetchText(ctx, client, target)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(body), dest)
}

func fetchText(ctx context.Context, client *http.Client, target string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
