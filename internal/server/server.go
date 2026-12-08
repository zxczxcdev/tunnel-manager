//go:build windows

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tunnel-manager/internal/alert"
	"tunnel-manager/internal/cloudflare"
	"tunnel-manager/internal/eradicate"
	"tunnel-manager/internal/project"
	"tunnel-manager/internal/store"
	"tunnel-manager/internal/supervisor"
	"tunnel-manager/internal/winproc"
)

const runRegistryPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const runRegistryName = "TunnelManager"

type EnrichedRoute struct {
	cloudflare.IngressRoute
	ProjectName string `json:"projectName,omitempty"`
	WorkingDir  string `json:"workingDir,omitempty"`
	Stack       string `json:"stack,omitempty"`
}

type SnapshotStats struct {
	DevPorts      int `json:"devPorts"`
	ActiveTunnels int `json:"activeTunnels"`
	ConflictPorts int `json:"conflictPorts"`
	OfflineRoutes int `json:"offlineRoutes"`
}

type SafeTelegramView struct {
	Enabled              bool       `json:"enabled"`
	HasBotToken          bool       `json:"hasBotToken"`
	ChatID               string     `json:"chatId,omitempty"`
	AlertOnPortConflict  bool       `json:"alertOnPortConflict"`
	AlertOnOfflineOrigin bool       `json:"alertOnOfflineOrigin"`
	AlertOnRecovery      bool       `json:"alertOnRecovery"`
	LastAlertAt          *time.Time `json:"lastAlertAt,omitempty"`
	LastAlertError       string     `json:"lastAlertError,omitempty"`
}

type SafeSettingsView struct {
	DaemonPort       int              `json:"daemonPort"`
	HasAPIToken      bool             `json:"hasApiToken"`
	AccountID        string           `json:"accountId,omitempty"`
	AccountName      string           `json:"accountName,omitempty"`
	TunnelID         string           `json:"tunnelId,omitempty"`
	TunnelName       string           `json:"tunnelName,omitempty"`
	DefaultZone      string           `json:"defaultZone,omitempty"`
	AutostartEnabled bool             `json:"autostartEnabled"`
	Telegram         SafeTelegramView `json:"telegram"`
}

type SystemSnapshot struct {
	GeneratedAt time.Time                       `json:"generatedAt"`
	Ports       []project.PortEntry             `json:"ports"`
	Projects    []supervisor.SavedProjectStatus `json:"projects"`
	Connectors  []cloudflare.ConnectorInstance  `json:"connectors"`
	Routes      []EnrichedRoute                 `json:"routes"`
	Settings    SafeSettingsView                `json:"settings"`
	Stats       SnapshotStats                   `json:"stats"`
}

type DaemonServer struct {
	store      *store.Store
	logs       *supervisor.LogHub
	quick      *cloudflare.QuickTunnelManager
	zt         *cloudflare.ZeroTrustClient
	sup        *supervisor.Supervisor
	alerter    *alert.TelegramAlerter
	httpServer *http.Server

	sseMu      sync.Mutex
	sseClients map[chan []byte]struct{}
	refreshCh  chan struct{}
	stopCh     chan struct{}
	stopOnce   sync.Once
}

func NewDaemonServer(st *store.Store) *DaemonServer {
	d := &DaemonServer{
		store:      st,
		logs:       supervisor.NewLogHub(st.LogsDir()),
		zt:         cloudflare.NewZeroTrustClient(),
		alerter:    alert.NewTelegramAlerter(st),
		sseClients: make(map[chan []byte]struct{}),
		refreshCh:  make(chan struct{}, 1),
		stopCh:     make(chan struct{}),
	}
	d.quick = cloudflare.NewQuickTunnelManager(
		d.TriggerRefresh,
		func(tunnelID string, line string) {
			d.logs.Append("tunnel:"+tunnelID, line)
		},
	)
	d.sup = supervisor.NewSupervisor(st, d.logs, d.quick, d.zt, d.TriggerRefresh)
	return d
}

func (d *DaemonServer) TriggerRefresh() {
	select {
	case d.refreshCh <- struct{}{}:
	default:
	}
}

func (d *DaemonServer) BuildSnapshot(ctx context.Context) SystemSnapshot {
	cfg := d.store.GetConfig()
	listeners, _ := winproc.ListTCPListeners()

	activePorts := make(map[int]bool, len(listeners))
	for _, l := range listeners {
		activePorts[l.Port] = true
	}

	cfSnap := cloudflare.InspectAllCloudflared(ctx, listeners, activePorts, d.quick.ManagedPIDMap())
	ports := project.BuildPortEntries(project.BuildPortEntriesInput{
		Listeners:      listeners,
		DaemonPort:     cfg.DaemonPort,
		TunnelsByPort:  cfSnap.BadgesByPort,
		SavedPortMatch: d.sup.MatchPort,
	})
	projStatuses := d.sup.BuildProjectStatuses(ports, cfSnap.BadgesByPort)

	portLookup := make(map[int]project.PortEntry, len(ports))
	for _, pe := range ports {
		if _, exists := portLookup[pe.Port]; !exists || pe.Category == project.CategoryDev {
			portLookup[pe.Port] = pe
		}
	}

	enrichedRoutes := make([]EnrichedRoute, 0, len(cfSnap.Routes))
	offlineRoutes := 0
	for _, r := range cfSnap.Routes {
		er := EnrichedRoute{IngressRoute: r}
		if pe, ok := portLookup[r.TargetPort]; ok {
			er.ProjectName = pe.ProjectName
			er.WorkingDir = pe.WorkingDir
			er.Stack = pe.Stack
		}
		if r.Status == "offline_origin" {
			offlineRoutes++
		}
		enrichedRoutes = append(enrichedRoutes, er)
	}

	devPorts := 0
	conflictPortSet := make(map[int]bool)
	for _, pe := range ports {
		if pe.Category == project.CategoryDev {
			devPorts++
		}
		if pe.HasConflict {
			conflictPortSet[pe.Port] = true
		}
	}

	lastAlertAt, lastAlertErr := d.alerter.Status()

	snap := SystemSnapshot{
		GeneratedAt: time.Now(),
		Ports:       ports,
		Projects:    projStatuses,
		Connectors:  cfSnap.Connectors,
		Routes:      enrichedRoutes,
		Settings: SafeSettingsView{
			DaemonPort:       cfg.DaemonPort,
			HasAPIToken:      d.store.HasAPIToken(),
			AccountID:        cfg.Cloudflare.AccountID,
			AccountName:      cfg.Cloudflare.AccountName,
			TunnelID:         cfg.Cloudflare.TunnelID,
			TunnelName:       cfg.Cloudflare.TunnelName,
			DefaultZone:      cfg.Cloudflare.DefaultZone,
			AutostartEnabled: isAutostartEnabled(),
			Telegram: SafeTelegramView{
				Enabled:              cfg.Telegram.Enabled,
				HasBotToken:          d.store.HasTelegramBotToken(),
				ChatID:               cfg.Telegram.ChatID,
				AlertOnPortConflict:  cfg.Telegram.AlertOnPortConflict,
				AlertOnOfflineOrigin: cfg.Telegram.AlertOnOfflineOrigin,
				AlertOnRecovery:      cfg.Telegram.AlertOnRecovery,
				LastAlertAt:          lastAlertAt,
				LastAlertError:       lastAlertErr,
			},
		},
		Stats: SnapshotStats{
			DevPorts:      devPorts,
			ActiveTunnels: len(enrichedRoutes),
			ConflictPorts: len(conflictPortSet),
			OfflineRoutes: offlineRoutes,
		},
	}

	if cfg.Telegram.Enabled {
		routeItems := make([]alert.RouteAlertItem, 0, len(enrichedRoutes))
		for _, r := range enrichedRoutes {
			routeItems = append(routeItems, alert.RouteAlertItem{
				Kind:         r.Kind,
				Hostname:     r.Hostname,
				Path:         r.Path,
				PublicURL:    r.PublicURL,
				TargetPort:   r.TargetPort,
				OriginOnline: r.OriginOnline,
				Status:       r.Status,
				ProjectName:  r.ProjectName,
				WorkingDir:   r.WorkingDir,
			})
		}
		evalIn := alert.EvalInput{
			Ports:    ports,
			Routes:   routeItems,
			Projects: cfg.Projects,
		}
		go func() {
			evalCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			d.alerter.Evaluate(evalCtx, evalIn)
		}()
	}

	return snap
}

func (d *DaemonServer) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/health", d.handleHealth)
	mux.HandleFunc("/api/snapshot", d.handleSnapshot)
	mux.HandleFunc("/api/events", d.handleSSE)
	mux.HandleFunc("/api/ports/kill", d.handleKillPort)
	mux.HandleFunc("/api/os/open", d.handleOSOpen)

	mux.HandleFunc("/api/tunnels/quick", d.handleQuickTunnel)
	mux.HandleFunc("/api/tunnels/zerotrust/discover", d.handleZTDiscover)
	mux.HandleFunc("/api/tunnels/zerotrust/routes", d.handleZTRoutes)

	mux.HandleFunc("/api/projects", d.handleProjects)
	mux.HandleFunc("/api/projects/scan", d.handleProjectsScan)
	mux.HandleFunc("/api/projects/start", d.handleProjectStart)
	mux.HandleFunc("/api/projects/stop", d.handleProjectStop)

	mux.HandleFunc("/api/eradicate/all", d.handleEradicateAll)
	mux.HandleFunc("/api/eradicate/scan", d.handleEradicateScan)
	mux.HandleFunc("/api/eradicate/execute", d.handleEradicateExecute)

	mux.HandleFunc("/api/logs", d.handleLogs)
	mux.HandleFunc("/api/settings/cloudflare", d.handleCloudflareSettings)
	mux.HandleFunc("/api/settings/telegram", d.handleTelegramSettings)
	mux.HandleFunc("/api/settings/telegram/test", d.handleTelegramTest)
	mux.HandleFunc("/api/settings/autostart", d.handleAutostartSettings)
	mux.HandleFunc("/api/daemon/shutdown", d.handleShutdown)

	mux.Handle("/", spaHandler())

	return d.securityMiddleware(mux)
}

func (d *DaemonServer) Run(addr string) error {
	d.httpServer = &http.Server{
		Addr:    addr,
		Handler: d.Handler(),
	}
	go d.broadcastLoop()

	err := d.httpServer.ListenAndServe()
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (d *DaemonServer) Shutdown() {
	d.stopOnce.Do(func() {
		close(d.stopCh)
		d.quick.StopAll()
		d.sup.StopAll()
		if d.httpServer != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = d.httpServer.Shutdown(ctx)
		}
	})
}

func (d *DaemonServer) broadcastLoop() {
	ticker := time.NewTicker(2500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-d.stopCh:
			return
		case <-ticker.C:
			d.broadcastIfSubscribed()
		case <-d.refreshCh:
			time.Sleep(120 * time.Millisecond)
			d.broadcastIfSubscribed()
		}
	}
}

func (d *DaemonServer) broadcastIfSubscribed() {
	d.sseMu.Lock()
	count := len(d.sseClients)
	d.sseMu.Unlock()

	// Keep background scanning active even when no browser tab is open if Telegram alerting is enabled.
	tgEnabled := d.store.GetConfig().Telegram.Enabled
	if count == 0 && !tgEnabled {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	snap := d.BuildSnapshot(ctx)
	cancel()

	if count == 0 {
		return
	}

	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}

	d.sseMu.Lock()
	for ch := range d.sseClients {
		select {
		case ch <- raw:
		default:
		}
	}
	d.sseMu.Unlock()
}

func (d *DaemonServer) securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Prevent cross-origin CSRF / DNS rebinding on mutating API calls.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			host := strings.ToLower(r.Host)
			if !strings.HasPrefix(host, "127.0.0.1:") && !strings.HasPrefix(host, "localhost:") && host != "127.0.0.1" && host != "localhost" {
				writeError(w, http.StatusForbidden, "Forbidden host header")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				if origin := r.Header.Get("Origin"); origin != "" {
					oLower := strings.ToLower(origin)
					if !strings.HasPrefix(oLower, "http://127.0.0.1:") && !strings.HasPrefix(oLower, "http://localhost:") {
						writeError(w, http.StatusForbidden, "Cross-origin request rejected")
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (d *DaemonServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pid":     os.Getpid(),
		"version": "1.0.0",
	})
}

func (d *DaemonServer) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	snap := d.BuildSnapshot(r.Context())
	writeJSON(w, http.StatusOK, snap)
}

func (d *DaemonServer) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan []byte, 4)
	d.sseMu.Lock()
	d.sseClients[ch] = struct{}{}
	d.sseMu.Unlock()
	defer func() {
		d.sseMu.Lock()
		delete(d.sseClients, ch)
		d.sseMu.Unlock()
	}()

	// Push initial snapshot immediately
	if initRaw, err := json.Marshal(d.BuildSnapshot(r.Context())); err == nil {
		_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", initRaw)
		flusher.Flush()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-d.stopCh:
			return
		case payload := <-ch:
			_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", payload)
			flusher.Flush()
		}
	}
}

func (d *DaemonServer) handleKillPort(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Port int    `json:"port"`
		PID  uint32 `json:"pid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	if req.PID > 0 {
		if err := winproc.KillProcessTree(req.PID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.TriggerRefresh()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "killedPids": []uint32{req.PID}})
		return
	}

	if req.Port <= 0 {
		writeError(w, http.StatusBadRequest, "thiếu port hoặc pid")
		return
	}

	listeners, err := winproc.ListTCPListeners()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var killed []uint32
	seen := make(map[uint32]bool)
	for _, l := range listeners {
		if l.Port == req.Port && !seen[l.PID] && l.PID > 4 && l.PID != uint32(os.Getpid()) {
			seen[l.PID] = true
			if err := winproc.KillProcessTree(l.PID); err == nil {
				killed = append(killed, l.PID)
			}
		}
	}
	if len(killed) == 0 {
		writeError(w, http.StatusNotFound, fmt.Sprintf("không tìm thấy tiến trình nào có thể đóng trên port %d", req.Port))
		return
	}
	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "killedPids": killed})
}

func (d *DaemonServer) handleOSOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Action string `json:"action"` // "explorer" | "vscode" | "terminal"
		Path   string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	cleanPath := filepath.Clean(strings.TrimSpace(req.Path))
	info, err := os.Stat(cleanPath)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "thư mục không tồn tại: "+cleanPath)
		return
	}

	var cmd *exec.Cmd
	switch req.Action {
	case "explorer":
		cmd = exec.Command("explorer.exe", cleanPath)
	case "vscode":
		cmd = exec.Command("cmd.exe", "/c", "code", cleanPath)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	case "terminal":
		cmd = exec.Command("cmd.exe", "/c", "start", "PowerShell - "+filepath.Base(cleanPath), "/D", cleanPath, "powershell.exe", "-NoExit")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	default:
		writeError(w, http.StatusBadRequest, "action không hợp lệ")
		return
	}
	if err := cmd.Start(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DaemonServer) handleQuickTunnel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req struct {
			Port int `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		inst, err := d.quick.Start(req.Port, 7*time.Second)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		d.TriggerRefresh()
		writeJSON(w, http.StatusOK, inst)
	case http.MethodDelete:
		port, _ := strconv.Atoi(r.URL.Query().Get("port"))
		if port <= 0 {
			writeError(w, http.StatusBadRequest, "thiếu tham số port")
			return
		}
		if err := d.quick.StopByPort(port); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		d.TriggerRefresh()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *DaemonServer) handleZTDiscover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		APIToken string `json:"apiToken"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	tok := strings.TrimSpace(req.APIToken)
	if tok == "" {
		var err error
		tok, err = d.store.GetAPIToken()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	// Detect active connectorId from local cloudflared service to match automatically.
	snap := d.BuildSnapshot(r.Context())
	activeConnID := ""
	for _, c := range snap.Connectors {
		if c.Kind == "zerotrust" && c.ConnectorID != "" {
			activeConnID = c.ConnectorID
			break
		}
	}

	res, err := d.zt.Discover(r.Context(), tok, activeConnID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (d *DaemonServer) handleZTRoutes(w http.ResponseWriter, r *http.Request) {
	cfg := d.store.GetConfig()
	tok, err := d.store.GetAPIToken()
	if err != nil || tok == "" {
		writeError(w, http.StatusBadRequest, "Chưa cấu hình Cloudflare API Token trong phần Cài đặt")
		return
	}
	if cfg.Cloudflare.AccountID == "" || cfg.Cloudflare.TunnelID == "" {
		writeError(w, http.StatusBadRequest, "Chưa chọn Account / Tunnel Zero Trust trong phần Cài đặt")
		return
	}

	switch r.Method {
	case http.MethodPost:
		var req struct {
			Hostname string `json:"hostname"`
			Path     string `json:"path"`
			Port     int    `json:"port"`
			Protocol string `json:"protocol"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		dnsCreated, err := d.zt.UpsertRoute(r.Context(), tok, cloudflare.UpsertRouteRequest{
			AccountID: cfg.Cloudflare.AccountID,
			TunnelID:  cfg.Cloudflare.TunnelID,
			Hostname:  req.Hostname,
			Path:      req.Path,
			Port:      req.Port,
			Protocol:  req.Protocol,
		})
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		go func() {
			time.Sleep(1800 * time.Millisecond)
			d.TriggerRefresh()
		}()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dnsCreated": dnsCreated})

	case http.MethodDelete:
		hostname := r.URL.Query().Get("hostname")
		path := r.URL.Query().Get("path")
		removeDNS := r.URL.Query().Get("removeDns") == "true"
		if err := d.zt.DeleteRoute(r.Context(), tok, cfg.Cloudflare.AccountID, cfg.Cloudflare.TunnelID, hostname, path, removeDNS); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		go func() {
			time.Sleep(1800 * time.Millisecond)
			d.TriggerRefresh()
		}()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *DaemonServer) handleProjects(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		snap := d.BuildSnapshot(r.Context())
		writeJSON(w, http.StatusOK, snap.Projects)
	case http.MethodPost:
		var p store.SavedProject
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
		saved, err := d.store.UpsertProject(p)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		d.TriggerRefresh()
		writeJSON(w, http.StatusOK, saved)
	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		if err := d.store.DeleteProject(id); err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		d.TriggerRefresh()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (d *DaemonServer) handleProjectsScan(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("dir")
	if strings.TrimSpace(dir) == "" {
		writeError(w, http.StatusBadRequest, "thiếu đường dẫn thư mục cần quét")
		return
	}
	list, err := supervisor.ScanWorkspaceFolder(dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (d *DaemonServer) handleProjectStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := d.sup.StartProject(r.Context(), req.ID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DaemonServer) handleProjectStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		ID  string `json:"id"`
		PID uint32 `json:"pid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := d.sup.StopProject(req.ID, req.PID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DaemonServer) handleEradicateAll(w http.ResponseWriter, r *http.Request) {
	items, err := eradicate.ScanAllMachinePersistence(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []eradicate.PersistenceItem{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (d *DaemonServer) handleEradicateScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var q eradicate.TargetQuery
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	items, err := eradicate.ScanForTarget(r.Context(), q)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []eradicate.PersistenceItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (d *DaemonServer) handleEradicateExecute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		IDs                  []string               `json:"ids"`
		Target               *eradicate.TargetQuery `json:"target,omitempty"`
		RemoveSavedProjectID string                 `json:"removeSavedProjectId,omitempty"`
		Elevate              bool                   `json:"elevate,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if len(req.IDs) == 0 && req.RemoveSavedProjectID == "" {
		writeError(w, http.StatusBadRequest, "chưa chọn mục nào để triệt tiêu")
		return
	}

	// Re-verify all requested IDs server-side against discovered persistence items!
	allowed := make(map[string]eradicate.PersistenceItem)
	if req.Target != nil {
		tItems, _ := eradicate.ScanForTarget(r.Context(), *req.Target)
		for _, it := range tItems {
			allowed[it.ID] = it
		}
	}
	allItems, _ := eradicate.ScanAllMachinePersistence(r.Context())
	for _, it := range allItems {
		if _, exists := allowed[it.ID]; !exists {
			allowed[it.ID] = it
		}
	}

	selected := make([]eradicate.PersistenceItem, 0, len(req.IDs))
	for _, id := range req.IDs {
		if it, ok := allowed[id]; ok {
			selected = append(selected, it)
		}
	}

	results := eradicate.ExecuteEradication(r.Context(), selected, d.store.BaseDir(), req.Elevate)
	if req.RemoveSavedProjectID != "" {
		_ = d.sup.StopProject(req.RemoveSavedProjectID, 0)
		_ = d.store.DeleteProject(req.RemoveSavedProjectID)
		results = append(results, eradicate.ActionResult{
			ID:      "saved:" + req.RemoveSavedProjectID,
			Name:    "Saved Project (" + req.RemoveSavedProjectID + ")",
			Success: true,
			Message: "Đã xóa khỏi danh sách Dự án đã lưu của Tunnel Manager",
		})
	}

	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (d *DaemonServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	stream := strings.TrimSpace(r.URL.Query().Get("stream"))
	if stream == "" {
		writeError(w, http.StatusBadRequest, "thiếu tham số stream")
		return
	}
	if r.URL.Query().Get("sse") != "1" {
		writeJSON(w, http.StatusOK, d.logs.History(stream))
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	hist, ch, unsub := d.logs.Subscribe(stream)
	defer unsub()

	for _, line := range hist {
		if raw, err := json.Marshal(line); err == nil {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		}
	}
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-d.stopCh:
			return
		case line := <-ch:
			if raw, err := json.Marshal(line); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
				flusher.Flush()
			}
		}
	}
}

func (d *DaemonServer) handleCloudflareSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		APIToken    *string `json:"apiToken"`
		AccountID   string  `json:"accountId"`
		AccountName string  `json:"accountName"`
		TunnelID    string  `json:"tunnelId"`
		TunnelName  string  `json:"tunnelName"`
		DefaultZone string  `json:"defaultZone"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := d.store.UpdateCloudflare(store.UpdateCloudflareInput{
		APIToken:    req.APIToken,
		AccountID:   req.AccountID,
		AccountName: req.AccountName,
		TunnelID:    req.TunnelID,
		TunnelName:  req.TunnelName,
		DefaultZone: req.DefaultZone,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DaemonServer) handleTelegramSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Enabled              bool    `json:"enabled"`
		BotToken             *string `json:"botToken"`
		ChatID               string  `json:"chatId"`
		AlertOnPortConflict  bool    `json:"alertOnPortConflict"`
		AlertOnOfflineOrigin bool    `json:"alertOnOfflineOrigin"`
		AlertOnRecovery      bool    `json:"alertOnRecovery"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := d.store.UpdateTelegram(store.UpdateTelegramInput{
		Enabled:              req.Enabled,
		BotToken:             req.BotToken,
		ChatID:               req.ChatID,
		AlertOnPortConflict:  req.AlertOnPortConflict,
		AlertOnOfflineOrigin: req.AlertOnOfflineOrigin,
		AlertOnRecovery:      req.AlertOnRecovery,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DaemonServer) handleTelegramTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		BotToken string `json:"botToken"`
		ChatID   string `json:"chatId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	snap := d.BuildSnapshot(r.Context())
	summary := fmt.Sprintf(
		"%d Dev Ports · %d Public Tunnels · %d Trùng Port · %d Lỗi 502",
		snap.Stats.DevPorts, snap.Stats.ActiveTunnels, snap.Stats.ConflictPorts, snap.Stats.OfflineRoutes,
	)
	if err := d.alerter.SendTestMessage(r.Context(), req.BotToken, req.ChatID, summary); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (d *DaemonServer) handleAutostartSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := SetAutostart(req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	d.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": req.Enabled})
}

func (d *DaemonServer) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	go func() {
		time.Sleep(150 * time.Millisecond)
		d.Shutdown()
	}()
}

func isAutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegistryPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(runRegistryName)
	return err == nil && strings.TrimSpace(val) != ""
}

func SetAutostart(enable bool) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegistryPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enable {
		err := k.DeleteValue(runRegistryName)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmdStr := fmt.Sprintf(`"%s" daemon run`, exe)
	return k.SetStringValue(runRegistryName, cmdStr)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
