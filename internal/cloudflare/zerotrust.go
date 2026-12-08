package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultCFAPIBase = "https://api.cloudflare.com/client/v4"

type ZeroTrustClient struct {
	BaseURL    string
	HTTPClient *http.Client
}

func NewZeroTrustClient() *ZeroTrustClient {
	return &ZeroTrustClient{
		BaseURL: defaultCFAPIBase,
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

type CFAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CFTunnelSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Connections []struct {
		ID string `json:"id"`
	} `json:"connections"`
}

type CFZone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DiscoverySummary struct {
	Accounts        []CFAccount       `json:"accounts"`
	Tunnels         []CFTunnelSummary `json:"tunnels"`
	Zones           []CFZone          `json:"zones"`
	SuggestedAccID  string            `json:"suggestedAccountId,omitempty"`
	SuggestedTunID  string            `json:"suggestedTunnelId,omitempty"`
	MatchedLocalSvc bool              `json:"matchedLocalService"`
}

type cfEnvelope[T any] struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result T `json:"result"`
}

func (c *ZeroTrustClient) Discover(ctx context.Context, apiToken string, activeConnectorID string) (*DiscoverySummary, error) {
	if strings.TrimSpace(apiToken) == "" {
		return nil, fmt.Errorf("chưa nhập Cloudflare API Token")
	}
	var accounts []CFAccount
	if err := c.doJSON(ctx, apiToken, http.MethodGet, "/accounts?per_page=20", nil, &accounts); err != nil {
		return nil, fmt.Errorf("không thể đọc danh sách Account Cloudflare: %w", err)
	}
	if len(accounts) == 0 {
		return nil, fmt.Errorf("API Token không có quyền truy cập Account nào (cần quyền Cloudflare Tunnel:Read/Edit)")
	}

	out := &DiscoverySummary{
		Accounts:       accounts,
		SuggestedAccID: accounts[0].ID,
	}

	// List Zones (optional if DNS permission is present)
	var zones []CFZone
	if err := c.doJSON(ctx, apiToken, http.MethodGet, "/zones?per_page=50", nil, &zones); err == nil {
		out.Zones = zones
	}

	for _, acc := range accounts {
		var tunnels []CFTunnelSummary
		path := fmt.Sprintf("/accounts/%s/cfd_tunnel?is_deleted=false&per_page=50", url.PathEscape(acc.ID))
		if err := c.doJSON(ctx, apiToken, http.MethodGet, path, nil, &tunnels); err != nil {
			continue
		}
		for _, tun := range tunnels {
			out.Tunnels = append(out.Tunnels, tun)
			if out.SuggestedTunID == "" && tun.Status == "healthy" {
				out.SuggestedAccID = acc.ID
				out.SuggestedTunID = tun.ID
			}
			if activeConnectorID != "" {
				for _, conn := range tun.Connections {
					if strings.EqualFold(conn.ID, activeConnectorID) {
						out.SuggestedAccID = acc.ID
						out.SuggestedTunID = tun.ID
						out.MatchedLocalSvc = true
					}
				}
			}
		}
	}
	if out.SuggestedTunID == "" && len(out.Tunnels) > 0 {
		out.SuggestedTunID = out.Tunnels[0].ID
	}
	return out, nil
}

type UpsertRouteRequest struct {
	AccountID string
	TunnelID  string
	Hostname  string
	Path      string
	Port      int
	Protocol  string // "http" (default) or "https"
}

func (c *ZeroTrustClient) UpsertRoute(ctx context.Context, apiToken string, req UpsertRouteRequest) (dnsCreated bool, err error) {
	hostname := strings.ToLower(strings.TrimSpace(req.Hostname))
	if hostname == "" || !strings.Contains(hostname, ".") {
		return false, fmt.Errorf("hostname không hợp lệ: %q", req.Hostname)
	}
	if req.Port <= 0 || req.Port > 65535 {
		return false, fmt.Errorf("port không hợp lệ: %d", req.Port)
	}
	if req.AccountID == "" || req.TunnelID == "" {
		return false, fmt.Errorf("thiếu AccountID hoặc TunnelID của Cloudflare Zero Trust")
	}
	scheme := strings.ToLower(strings.TrimSpace(req.Protocol))
	if scheme != "https" {
		scheme = "http"
	}
	serviceURL := fmt.Sprintf("%s://localhost:%d", scheme, req.Port)

	cfgPath := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations",
		url.PathEscape(req.AccountID), url.PathEscape(req.TunnelID))

	var rawResult map[string]any
	if err := c.doJSON(ctx, apiToken, http.MethodGet, cfgPath, nil, &rawResult); err != nil {
		return false, fmt.Errorf("đọc cấu hình tunnel thất bại: %w", err)
	}

	configObj, _ := rawResult["config"].(map[string]any)
	if configObj == nil {
		configObj = make(map[string]any)
	}
	ingressList := extractIngressSlice(configObj["ingress"])

	// Separate regular rules and catch-all fallback rule.
	var regularRules []map[string]any
	var catchAll map[string]any
	updated := false

	for _, rule := range ingressList {
		rHost, _ := rule["hostname"].(string)
		rPath, _ := rule["path"].(string)
		rSvc, _ := rule["service"].(string)

		if rHost == "" && strings.HasPrefix(strings.ToLower(rSvc), "http_status:") {
			catchAll = rule
			continue
		}
		if strings.EqualFold(rHost, hostname) && rPath == req.Path {
			rule["hostname"] = hostname
			if req.Path != "" {
				rule["path"] = req.Path
			} else {
				delete(rule, "path")
			}
			rule["service"] = serviceURL
			updated = true
		}
		regularRules = append(regularRules, rule)
	}

	if !updated {
		newRule := map[string]any{
			"hostname": hostname,
			"service":  serviceURL,
		}
		if req.Path != "" {
			newRule["path"] = req.Path
		}
		regularRules = append(regularRules, newRule)
	}
	if catchAll == nil {
		catchAll = map[string]any{"service": "http_status:404"}
	}
	regularRules = append(regularRules, catchAll)
	configObj["ingress"] = regularRules

	putPayload := map[string]any{"config": configObj}
	var putResp map[string]any
	if err := c.doJSON(ctx, apiToken, http.MethodPut, cfgPath, putPayload, &putResp); err != nil {
		return false, fmt.Errorf("cập nhật cấu hình Zero Trust thất bại: %w", err)
	}

	// Best-effort CNAME DNS provisioning
	dnsCreated, _ = c.ensureTunnelCNAME(ctx, apiToken, hostname, req.TunnelID)
	return dnsCreated, nil
}

func (c *ZeroTrustClient) DeleteRoute(ctx context.Context, apiToken, accountID, tunnelID, hostname, routePath string, removeDNS bool) error {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	if accountID == "" || tunnelID == "" || hostname == "" {
		return fmt.Errorf("thiếu thông tin AccountID, TunnelID hoặc Hostname")
	}
	cfgPath := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations",
		url.PathEscape(accountID), url.PathEscape(tunnelID))

	var rawResult map[string]any
	if err := c.doJSON(ctx, apiToken, http.MethodGet, cfgPath, nil, &rawResult); err != nil {
		return fmt.Errorf("đọc cấu hình tunnel thất bại: %w", err)
	}
	configObj, _ := rawResult["config"].(map[string]any)
	if configObj == nil {
		return fmt.Errorf("cấu hình tunnel trống")
	}
	ingressList := extractIngressSlice(configObj["ingress"])

	var filtered []map[string]any
	removed := false
	stillUsesHostname := false
	hasCatchAll := false

	for _, rule := range ingressList {
		rHost, _ := rule["hostname"].(string)
		rPath, _ := rule["path"].(string)
		rSvc, _ := rule["service"].(string)
		if rHost == "" && strings.HasPrefix(strings.ToLower(rSvc), "http_status:") {
			hasCatchAll = true
			filtered = append(filtered, rule)
			continue
		}
		if strings.EqualFold(rHost, hostname) && rPath == routePath {
			removed = true
			continue
		}
		if strings.EqualFold(rHost, hostname) {
			stillUsesHostname = true
		}
		filtered = append(filtered, rule)
	}

	if !removed {
		return fmt.Errorf("không tìm thấy route %s (path=%q) trong cấu hình Zero Trust", hostname, routePath)
	}
	if !hasCatchAll {
		filtered = append(filtered, map[string]any{"service": "http_status:404"})
	}
	configObj["ingress"] = filtered

	var putResp map[string]any
	if err := c.doJSON(ctx, apiToken, http.MethodPut, cfgPath, map[string]any{"config": configObj}, &putResp); err != nil {
		return fmt.Errorf("lưu cấu hình Zero Trust thất bại: %w", err)
	}

	if removeDNS && !stillUsesHostname {
		_ = c.deleteTunnelCNAME(ctx, apiToken, hostname, tunnelID)
	}
	return nil
}

func (c *ZeroTrustClient) ensureTunnelCNAME(ctx context.Context, apiToken, hostname, tunnelID string) (bool, error) {
	zoneID, err := c.findZoneID(ctx, apiToken, hostname)
	if err != nil || zoneID == "" {
		return false, err
	}
	target := fmt.Sprintf("%s.cfargotunnel.com", tunnelID)

	type dnsRec struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	var existing []dnsRec
	qPath := fmt.Sprintf("/zones/%s/dns_records?name=%s", url.PathEscape(zoneID), url.QueryEscape(hostname))
	if err := c.doJSON(ctx, apiToken, http.MethodGet, qPath, nil, &existing); err != nil {
		return false, err
	}

	payload := map[string]any{
		"type":    "CNAME",
		"name":    hostname,
		"content": target,
		"proxied": true,
		"comment": "Managed by Tunnel Manager",
	}

	for _, rec := range existing {
		if strings.EqualFold(rec.Name, hostname) && rec.Type == "CNAME" {
			if strings.EqualFold(rec.Content, target) {
				return false, nil
			}
			var out any
			uPath := fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(rec.ID))
			err := c.doJSON(ctx, apiToken, http.MethodPut, uPath, payload, &out)
			return err == nil, err
		}
	}

	var out any
	cPath := fmt.Sprintf("/zones/%s/dns_records", url.PathEscape(zoneID))
	if err := c.doJSON(ctx, apiToken, http.MethodPost, cPath, payload, &out); err != nil {
		return false, err
	}
	return true, nil
}

func (c *ZeroTrustClient) deleteTunnelCNAME(ctx context.Context, apiToken, hostname, tunnelID string) error {
	zoneID, err := c.findZoneID(ctx, apiToken, hostname)
	if err != nil || zoneID == "" {
		return err
	}
	target := fmt.Sprintf("%s.cfargotunnel.com", tunnelID)
	type dnsRec struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	var existing []dnsRec
	qPath := fmt.Sprintf("/zones/%s/dns_records?type=CNAME&name=%s", url.PathEscape(zoneID), url.QueryEscape(hostname))
	if err := c.doJSON(ctx, apiToken, http.MethodGet, qPath, nil, &existing); err != nil {
		return err
	}
	for _, rec := range existing {
		if strings.EqualFold(rec.Name, hostname) && strings.EqualFold(rec.Content, target) {
			dPath := fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(rec.ID))
			var out any
			_ = c.doJSON(ctx, apiToken, http.MethodDelete, dPath, nil, &out)
		}
	}
	return nil
}

func (c *ZeroTrustClient) findZoneID(ctx context.Context, apiToken, hostname string) (string, error) {
	var zones []CFZone
	if err := c.doJSON(ctx, apiToken, http.MethodGet, "/zones?per_page=50", nil, &zones); err != nil {
		return "", err
	}
	bestID := ""
	bestLen := 0
	hLower := strings.ToLower(hostname)
	for _, z := range zones {
		zLower := strings.ToLower(z.Name)
		if hLower == zLower || strings.HasSuffix(hLower, "."+zLower) {
			if len(zLower) > bestLen {
				bestLen = len(zLower)
				bestID = z.ID
			}
		}
	}
	return bestID, nil
}

func extractIngressSlice(raw any) []map[string]any {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func (c *ZeroTrustClient) doJSON(ctx context.Context, apiToken, method, relPath string, body any, dest any) error {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+relPath, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiToken))
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return err
	}

	var env cfEnvelope[json.RawMessage]
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if !env.Success || resp.StatusCode >= 400 {
		if len(env.Errors) > 0 {
			return fmt.Errorf("Cloudflare API (%d): %s", env.Errors[0].Code, env.Errors[0].Message)
		}
		return fmt.Errorf("Cloudflare API trả về HTTP %d", resp.StatusCode)
	}
	if dest != nil && len(env.Result) > 0 {
		return json.Unmarshal(env.Result, dest)
	}
	return nil
}
