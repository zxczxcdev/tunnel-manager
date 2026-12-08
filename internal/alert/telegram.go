package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"tunnel-manager/internal/project"
	"tunnel-manager/internal/store"
)

const defaultTelegramAPIBase = "https://api.telegram.org"

type RouteAlertItem struct {
	Kind         string
	Hostname     string
	Path         string
	PublicURL    string
	TargetPort   int
	OriginOnline bool
	Status       string
	ProjectName  string
	WorkingDir   string
}

type EvalInput struct {
	Ports    []project.PortEntry
	Routes   []RouteAlertItem
	Projects []store.SavedProject
}

type offlineTracker struct {
	firstSeen time.Time
	alerted   bool
	route     RouteAlertItem
}

type conflictTracker struct {
	signature string
	alertedAt time.Time
	port      int
}

type TelegramAlerter struct {
	mu               sync.Mutex
	store            *store.Store
	apiBase          string
	httpClient       *http.Client
	offlineGrace     time.Duration
	repeatCooldown   time.Duration
	activeConflicts  map[int]conflictTracker
	activeOfflines   map[string]*offlineTracker
	lastAlertAt      time.Time
	lastAlertError   string
}

func NewTelegramAlerter(st *store.Store) *TelegramAlerter {
	return &TelegramAlerter{
		store:           st,
		apiBase:         defaultTelegramAPIBase,
		httpClient:      &http.Client{Timeout: 10 * time.Second},
		offlineGrace:    4 * time.Second,
		repeatCooldown:  30 * time.Minute,
		activeConflicts: make(map[int]conflictTracker),
		activeOfflines:  make(map[string]*offlineTracker),
	}
}

func (a *TelegramAlerter) Status() (lastSent *time.Time, lastErr string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.lastAlertAt.IsZero() {
		t := a.lastAlertAt
		lastSent = &t
	}
	return lastSent, a.lastAlertError
}

func (a *TelegramAlerter) SendTestMessage(ctx context.Context, overrideToken, overrideChatID string, summary string) error {
	cfg := a.store.GetConfig()
	tok := strings.TrimSpace(overrideToken)
	if tok == "" {
		var err error
		tok, err = a.store.GetTelegramBotToken()
		if err != nil {
			return err
		}
	}
	chatID := strings.TrimSpace(overrideChatID)
	if chatID == "" {
		chatID = strings.TrimSpace(cfg.Telegram.ChatID)
	}
	if tok == "" {
		return fmt.Errorf("chưa nhập Telegram Bot Token")
	}
	if chatID == "" {
		return fmt.Errorf("chưa nhập Telegram Chat ID")
	}

	host, _ := os.Hostname()
	msg := fmt.Sprintf(
		"<b>[Tunnel Manager] Kết nối Telegram thành công!</b>\n"+
			"• Máy: <code>%s</code>\n"+
			"• Trạng thái hiện tại: %s\n"+
			"• Bot sẽ tự động báo ngay khi phát hiện <b>Trùng Port</b> hoặc <b>Lỗi 502 Offline Origin</b>.",
		html.EscapeString(host),
		html.EscapeString(summary),
	)
	return a.sendHTML(ctx, tok, chatID, msg)
}

func (a *TelegramAlerter) Evaluate(ctx context.Context, in EvalInput) {
	cfg := a.store.GetConfig()
	if !cfg.Telegram.Enabled || strings.TrimSpace(cfg.Telegram.ChatID) == "" {
		return
	}
	tok, err := a.store.GetTelegramBotToken()
	if err != nil || strings.TrimSpace(tok) == "" {
		return
	}
	chatID := strings.TrimSpace(cfg.Telegram.ChatID)
	host, _ := os.Hostname()
	now := time.Now()

	var messages []string

	a.mu.Lock()
	// 1. Evaluate Multi-PID Port Conflicts
	if cfg.Telegram.AlertOnPortConflict {
		conflictsByPort := make(map[int][]project.PortEntry)
		for _, pe := range in.Ports {
			if pe.HasConflict {
				conflictsByPort[pe.Port] = append(conflictsByPort[pe.Port], pe)
			}
		}

		for port, entries := range conflictsByPort {
			sig := buildConflictSignature(entries)
			prev, exists := a.activeConflicts[port]
			if !exists || prev.signature != sig || now.Sub(prev.alertedAt) >= a.repeatCooldown {
				a.activeConflicts[port] = conflictTracker{
					signature: sig,
					alertedAt: now,
					port:      port,
				}
				messages = append(messages, formatConflictMessage(host, port, entries))
			}
		}

		// Detect resolved conflicts
		for port := range a.activeConflicts {
			if _, stillConflicting := conflictsByPort[port]; !stillConflicting {
				delete(a.activeConflicts, port)
				if cfg.Telegram.AlertOnRecovery {
					messages = append(messages, fmt.Sprintf(
						"<b>[ĐÃ KHẮC PHỤC] Hết xung đột Port :%d</b>\n• Máy: <code>%s</code>",
						port, html.EscapeString(host),
					))
				}
			}
		}
	}

	// 2. Evaluate 502 Offline Origins (with anti-flap grace window)
	if cfg.Telegram.AlertOnOfflineOrigin {
		seenOfflineKeys := make(map[string]bool)
		savedByPort := make(map[int]store.SavedProject)
		for _, sp := range in.Projects {
			if sp.Port > 0 {
				savedByPort[sp.Port] = sp
			}
		}
		onlinePortInfo := make(map[int]project.PortEntry)
		for _, pe := range in.Ports {
			if _, ok := onlinePortInfo[pe.Port]; !ok || pe.Category == project.CategoryDev {
				onlinePortInfo[pe.Port] = pe
			}
		}

		for _, r := range in.Routes {
			if r.TargetPort <= 0 {
				continue
			}
			key := fmt.Sprintf("%s|%s|%s|%d", r.Kind, r.Hostname, r.Path, r.TargetPort)
			if r.Status == "offline_origin" || (!r.OriginOnline && r.Status != "starting") {
				seenOfflineKeys[key] = true
				tr, exists := a.activeOfflines[key]
				if !exists {
					tr = &offlineTracker{
						firstSeen: now,
						alerted:   false,
						route:     r,
					}
					a.activeOfflines[key] = tr
				} else {
					tr.route = r
				}
				if !tr.alerted && now.Sub(tr.firstSeen) >= a.offlineGrace {
					tr.alerted = true
					var matchedSaved *store.SavedProject
					if sp, ok := savedByPort[r.TargetPort]; ok {
						matchedSaved = &sp
					}
					messages = append(messages, formatOfflineRouteMessage(host, r, matchedSaved))
				}
			}
		}

		// Check recovered routes
		for key, tr := range a.activeOfflines {
			if !seenOfflineKeys[key] {
				wasAlerted := tr.alerted
				r := tr.route
				delete(a.activeOfflines, key)
				if wasAlerted && cfg.Telegram.AlertOnRecovery {
					projInfo := ""
					if pe, ok := onlinePortInfo[r.TargetPort]; ok && pe.ProjectName != "" {
						projInfo = fmt.Sprintf("\n• Dự án: <b>%s</b> (<code>%s</code>)",
							html.EscapeString(pe.ProjectName), html.EscapeString(pe.WorkingDir))
					}
					messages = append(messages, fmt.Sprintf(
						"<b>[ONLINE TRỞ LẠI] %s</b>\n• Origin <code>localhost:%d</code> đã hoạt động bình thường.%s",
						html.EscapeString(routeDisplayURL(r)), r.TargetPort, projInfo,
					))
				}
			}
		}
	}
	a.mu.Unlock()

	for _, msg := range messages {
		_ = a.sendHTML(ctx, tok, chatID, msg)
	}
}

func buildConflictSignature(entries []project.PortEntry) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, fmt.Sprintf("%d:%s", e.PID, e.ProjectName))
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func formatConflictMessage(host string, port int, entries []project.PortEntry) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>[CẢNH BÁO TRÙNG PORT :%d]</b>\n", port)
	fmt.Fprintf(&sb, "• Máy: <code>%s</code>\n", html.EscapeString(host))
	fmt.Fprintf(&sb, "• Phát hiện <b>%d tiến trình</b> cùng lắng nghe trên Port <code>%d</code>:\n", len(entries), port)
	for _, e := range entries {
		dir := e.WorkingDir
		if dir == "" {
			dir = "(không rõ thư mục)"
		}
		fmt.Fprintf(&sb, "  — <b>%s</b> (PID <code>%d</code> · %s · <code>%s</code>)\n    📁 <code>%s</code>\n",
			html.EscapeString(e.ProjectName),
			e.PID,
			html.EscapeString(e.ProcessName),
			html.EscapeString(strings.Join(e.Addresses, ",")),
			html.EscapeString(dir),
		)
	}
	fmt.Fprintf(&sb, "• Xử lý nhanh: <code>tm kill %d --pid &lt;PID&gt;</code>", port)
	return sb.String()
}

func formatOfflineRouteMessage(host string, r RouteAlertItem, sp *store.SavedProject) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>[LỖI 502 OFFLINE ORIGIN]</b>\n")
	fmt.Fprintf(&sb, "• Public URL: <b>%s</b>\n", html.EscapeString(routeDisplayURL(r)))
	fmt.Fprintf(&sb, "• Origin nội bộ: <code>localhost:%d</code> hiện <b>không có tiến trình nào lắng nghe</b>!\n", r.TargetPort)
	fmt.Fprintf(&sb, "• Máy: <code>%s</code>", html.EscapeString(host))
	if sp != nil {
		fmt.Fprintf(&sb, "\n• Dự án đã ghim: <b>%s</b> (<code>%s</code>)\n• Khởi chạy lại: <code>tm project start %s</code>",
			html.EscapeString(sp.Name),
			html.EscapeString(sp.WorkingDir),
			html.EscapeString(sp.ID),
		)
	}
	return sb.String()
}

func routeDisplayURL(r RouteAlertItem) string {
	u := r.PublicURL
	if u == "" {
		u = r.Hostname
	}
	if r.Path != "" {
		u += " (" + r.Path + ")"
	}
	return u
}

func (a *TelegramAlerter) sendHTML(ctx context.Context, botToken, chatID, htmlText string) error {
	endpoint := fmt.Sprintf("%s/bot%s/sendMessage", strings.TrimRight(a.apiBase, "/"), botToken)
	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     htmlText,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := a.httpClient.Do(req)
	if err != nil {
		a.recordResult(err)
		return err
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var tgResp struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(respBytes, &tgResp)
	if resp.StatusCode >= 400 || !tgResp.OK {
		desc := tgResp.Description
		if desc == "" {
			desc = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		sendErr := fmt.Errorf("Telegram API: %s", desc)
		a.recordResult(sendErr)
		return sendErr
	}

	a.recordResult(nil)
	return nil
}

func (a *TelegramAlerter) recordResult(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.lastAlertError = err.Error()
	} else {
		a.lastAlertAt = time.Now()
		a.lastAlertError = ""
	}
}
