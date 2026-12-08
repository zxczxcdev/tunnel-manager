package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"tunnel-manager/internal/project"
	"tunnel-manager/internal/store"
)

func TestTelegramConflictAnd502AlertsWithRecovery(t *testing.T) {
	var mu sync.Mutex
	var sent []string

	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ChatID string `json:"chat_id"`
			Text   string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		sent = append(sent, body.Text)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tgSrv.Close()

	st, err := store.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tok := "123456:ABC-DEF"
	if err := st.UpdateTelegram(store.UpdateTelegramInput{
		Enabled:              true,
		BotToken:             &tok,
		ChatID:               "-100998877",
		AlertOnPortConflict:  true,
		AlertOnOfflineOrigin: true,
		AlertOnRecovery:      true,
	}); err != nil {
		t.Fatal(err)
	}

	alerter := NewTelegramAlerter(st)
	alerter.apiBase = tgSrv.URL
	alerter.offlineGrace = 0 // instant for unit test

	// 1. Trigger both a Port Conflict (:8000) and a 502 Offline Origin (:8001)
	input1 := EvalInput{
		Ports: []project.PortEntry{
			{Port: 8000, PID: 101, ProcessName: "python.exe", ProjectName: "AppA / backend", WorkingDir: `D:\AppA\backend`, Addresses: []string{"127.0.0.1"}, HasConflict: true},
			{Port: 8000, PID: 202, ProcessName: "pythonw.exe", ProjectName: "AppB / backend", WorkingDir: `D:\AppB\backend`, Addresses: []string{"0.0.0.0"}, HasConflict: true},
		},
		Routes: []RouteAlertItem{
			{Kind: "zerotrust", Hostname: "api.example.com", PublicURL: "https://api.example.com", TargetPort: 8001, OriginOnline: false, Status: "offline_origin"},
		},
	}

	alerter.Evaluate(context.Background(), input1)

	mu.Lock()
	if len(sent) != 2 {
		t.Fatalf("expected 2 alerts (1 conflict + 1 offline 502), got %d: %v", len(sent), sent)
	}
	if !strings.Contains(sent[0], "TRÙNG PORT :8000") || !strings.Contains(sent[1], "502 OFFLINE ORIGIN") {
		t.Fatalf("unexpected alert contents: %v", sent)
	}
	mu.Unlock()

	// 2. Repeated identical evaluation must NOT spam duplicate alerts!
	alerter.Evaluate(context.Background(), input1)
	mu.Lock()
	if len(sent) != 2 {
		t.Fatalf("expected deduplication (still 2 alerts), got %d", len(sent))
	}
	mu.Unlock()

	// 3. Resolve both issues -> expect 2 recovery alerts
	input2 := EvalInput{
		Ports: []project.PortEntry{
			{Port: 8000, PID: 101, ProcessName: "python.exe", ProjectName: "AppA / backend", WorkingDir: `D:\AppA\backend`, HasConflict: false},
			{Port: 8001, PID: 303, ProcessName: "node.exe", ProjectName: "ApiService", WorkingDir: `D:\ApiService`, Category: project.CategoryDev},
		},
		Routes: []RouteAlertItem{
			{Kind: "zerotrust", Hostname: "api.example.com", PublicURL: "https://api.example.com", TargetPort: 8001, OriginOnline: true, Status: "online"},
		},
	}
	alerter.Evaluate(context.Background(), input2)

	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 4 {
		t.Fatalf("expected 4 total messages after recovery, got %d: %v", len(sent), sent)
	}
	if !strings.Contains(sent[2], "ĐÃ KHẮC PHỤC") || !strings.Contains(sent[3], "ONLINE TRỞ LẠI") {
		t.Fatalf("expected recovery messages, got: %v", sent[2:])
	}
}
