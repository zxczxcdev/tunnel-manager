package cloudflare

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseServicePort(t *testing.T) {
	cases := []struct {
		svc  string
		want int
	}{
		{"http://localhost:4100", 4100},
		{"https://127.0.0.1:8001", 8001},
		{"http://[::1]:3000", 3000},
		{"http_status:404", 0},
		{"https://external.example.com:8443", 0},
	}
	for _, tc := range cases {
		if got := ParseServicePort(tc.svc); got != tc.want {
			t.Fatalf("ParseServicePort(%q) = %d, want %d", tc.svc, got, tc.want)
		}
	}
}

func TestZeroTrustUpsertAndDeleteRoute(t *testing.T) {
	var storedIngress []map[string]any
	storedIngress = []map[string]any{
		{"hostname": "web.example.com", "service": "http://localhost:3000"},
		{"service": "http_status:404"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc1/cfd_tunnel/tun1/configurations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"config": map[string]any{"ingress": storedIngress},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acc1/cfd_tunnel/tun1/configurations":
			var body struct {
				Config struct {
					Ingress []map[string]any `json:"ingress"`
				} `json:"config"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			storedIngress = body.Config.Ingress
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": body})
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  []map[string]any{{"id": "zone1", "name": "example.com"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/zone1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/zone1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "dns1"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewZeroTrustClient()
	client.BaseURL = srv.URL

	dnsCreated, err := client.UpsertRoute(context.Background(), "tok", UpsertRouteRequest{
		AccountID: "acc1",
		TunnelID:  "tun1",
		Hostname:  "demo.example.com",
		Port:      5173,
	})
	if err != nil {
		t.Fatalf("UpsertRoute: %v", err)
	}
	if !dnsCreated {
		t.Fatalf("expected DNS CNAME to be created")
	}
	if len(storedIngress) != 3 {
		t.Fatalf("expected 3 ingress rules (including catch-all), got %d", len(storedIngress))
	}
	// Verify catch-all remains last
	if storedIngress[2]["service"] != "http_status:404" {
		t.Fatalf("expected catch-all rule last, got %v", storedIngress[2])
	}

	if err := client.DeleteRoute(context.Background(), "tok", "acc1", "tun1", "demo.example.com", "", false); err != nil {
		t.Fatalf("DeleteRoute: %v", err)
	}
	if len(storedIngress) != 2 {
		t.Fatalf("expected 2 ingress rules after delete, got %d", len(storedIngress))
	}
}
