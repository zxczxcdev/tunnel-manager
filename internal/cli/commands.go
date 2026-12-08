//go:build windows

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"tunnel-manager/internal/project"
	"tunnel-manager/internal/server"
	"tunnel-manager/internal/store"
)

const (
	cReset  = "\x1b[0m"
	cBold   = "\x1b[1m"
	cDim    = "\x1b[2m"
	cGreen  = "\x1b[32m"
	cYellow = "\x1b[33m"
	cCyan   = "\x1b[36m"
	cRed    = "\x1b[31m"
	cOrange = "\x1b[38;5;208m"
)

func enableANSIConsole() {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err == nil {
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}

func Run(args []string) int {
	enableANSIConsole()

	st, err := store.NewStore("")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%sLỗi khởi tạo cấu hình:%s %v\n", cRed, cReset, err)
		return 1
	}
	cfg := st.GetConfig()
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", cfg.DaemonPort)

	cmd := "ui"
	if len(args) > 0 {
		cmd = strings.ToLower(args[0])
	}

	switch cmd {
	case "ui", "open", "dashboard":
		if err := ensureDaemonRunning(baseURL); err != nil {
			fmt.Fprintf(os.Stderr, "%sKhông thể khởi động background daemon:%s %v\n", cRed, cReset, err)
			return 1
		}
		fmt.Printf("%sTunnel Manager đang chạy tại:%s %s%s%s\n", cGreen, cReset, cBold, baseURL, cReset)
		_ = exec.Command("cmd.exe", "/c", "start", "", baseURL).Start()
		return 0

	case "ls", "ports", "status", "ps":
		showAll := false
		for _, a := range args[1:] {
			if a == "-a" || a == "--all" {
				showAll = true
			}
		}
		return cmdListPorts(st, baseURL, showAll)

	case "share":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm share <port>")
			return 1
		}
		port, err := strconv.Atoi(args[1])
		if err != nil || port <= 0 {
			fmt.Fprintf(os.Stderr, "Port không hợp lệ: %s\n", args[1])
			return 1
		}
		return cmdSharePort(baseURL, port)

	case "unshare":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm unshare <port>")
			return 1
		}
		port, _ := strconv.Atoi(args[1])
		return cmdUnsharePort(baseURL, port)

	case "kill":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm kill <port> [--pid <pid>]")
			return 1
		}
		port, _ := strconv.Atoi(args[1])
		var pid uint32
		for i := 2; i < len(args)-1; i++ {
			if args[i] == "--pid" {
				v, _ := strconv.ParseUint(args[i+1], 10, 32)
				pid = uint32(v)
			}
		}
		return cmdKillPort(st, baseURL, port, pid)

	case "project", "proj", "p":
		return cmdProject(baseURL, args[1:])

	case "route", "routes", "domain":
		return cmdRoutes(st, baseURL, args[1:])

	case "daemon", "serve":
		return cmdDaemon(st, baseURL, args[1:])

	case "help", "-h", "--help":
		printHelp(baseURL)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "%sLệnh không hợp lệ:%s %s\n\n", cRed, cReset, cmd)
		printHelp(baseURL)
		return 1
	}
}

func cmdListPorts(st *store.Store, baseURL string, showAll bool) int {
	snap, err := getSnapshotFast(st, baseURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%sLỗi đọc trạng thái hệ thống:%s %v\n", cRed, cReset, err)
		return 1
	}

	fmt.Printf("\n%s%sTUNNEL MANAGER%s  %sDev Ports: %d · Public Tunnels: %d · Conflicts: %d · Offline Routes: %d%s\n",
		cBold, cOrange, cReset,
		cDim, snap.Stats.DevPorts, snap.Stats.ActiveTunnels, snap.Stats.ConflictPorts, snap.Stats.OfflineRoutes, cReset)
	fmt.Println(strings.Repeat("─", 118))
	fmt.Printf("%s%-7s %-26s %-42s %-15s %s%s\n",
		cBold, "PORT", "DỰ ÁN & STACK", "THƯ MỤC DỰ ÁN", "PID / RAM", "PUBLIC TUNNEL", cReset)
	fmt.Println(strings.Repeat("─", 118))

	shown := 0
	for _, pe := range snap.Ports {
		if !showAll && pe.Category != project.CategoryDev {
			continue
		}
		shown++
		portStr := fmt.Sprintf(":%d", pe.Port)
		portColor := cCyan
		if pe.HasConflict {
			portStr += "!"
			portColor = cRed
		}

		projLabel := truncate(fmt.Sprintf("%s (%s)", pe.ProjectName, pe.Stack), 25)
		dirLabel := pe.WorkingDir
		if dirLabel == "" {
			dirLabel = "(không rõ thư mục)"
		}
		dirLabel = truncateMiddle(dirLabel, 41)

		memMB := float64(pe.MemoryBytes) / (1024 * 1024)
		pidMem := fmt.Sprintf("%d (%.0fM)", pe.PID, memMB)

		tunStr := cDim + "—" + cReset
		if len(pe.Tunnels) > 0 {
			parts := make([]string, 0, len(pe.Tunnels))
			for _, tb := range pe.Tunnels {
				label := tb.PublicURL
				if tb.Path != "" {
					label += " [" + tb.Path + "]"
				}
				if tb.Kind == "zerotrust" {
					parts = append(parts, cGreen+label+cReset)
				} else {
					parts = append(parts, cOrange+label+cReset)
				}
			}
			tunStr = strings.Join(parts, ", ")
		}

		fmt.Printf("%s%-7s%s %-26s %-42s %-15s %s\n",
			portColor, portStr, cReset,
			projLabel,
			dirLabel,
			pidMem,
			tunStr,
		)
	}

	if shown == 0 {
		fmt.Printf("%sKhông có Dev Port nào đang chạy. Dùng `tm ls --all` để xem cả Database & System ports.%s\n", cDim, cReset)
	}
	fmt.Println(strings.Repeat("─", 118))

	// Warn about conflicts
	printedConflict := make(map[int]bool)
	for _, pe := range snap.Ports {
		if pe.HasConflict && !printedConflict[pe.Port] {
			printedConflict[pe.Port] = true
			fmt.Printf("%s[CẢNH BÁO XUNG ĐỘT]%s Port %d đang có nhiều tiến trình cùng lắng nghe! Hãy kiểm tra và dừng PID thừa bằng `tm kill %d --pid <PID>`.\n",
				cRed, cReset, pe.Port, pe.Port)
		}
	}

	// Warn about offline Zero Trust origins
	for _, r := range snap.Routes {
		if r.Status == "offline_origin" {
			fmt.Printf("%s[OFFLINE ORIGIN]%s %s -> localhost:%d hiện chưa có dự án nào chạy ở port %d.\n",
				cYellow, cReset, r.PublicURL, r.TargetPort, r.TargetPort)
		}
	}
	fmt.Println()
	return 0
}

func cmdSharePort(baseURL string, port int) int {
	if err := ensureDaemonRunning(baseURL); err != nil {
		fmt.Fprintf(os.Stderr, "%sKhông thể khởi động daemon:%s %v\n", cRed, cReset, err)
		return 1
	}

	// Show which project directory owns this port before/while sharing!
	if snap, err := fetchDaemonSnapshot(baseURL); err == nil {
		for _, pe := range snap.Ports {
			if pe.Port == port {
				fmt.Printf("Đang mở Quick Tunnel cho Port %s%d%s (%s — %s)...\n",
					cCyan, port, cReset, pe.ProjectName, pe.WorkingDir)
				break
			}
		}
	}

	var resp struct {
		ID        string `json:"id"`
		PublicURL string `json:"publicUrl"`
		Status    string `json:"status"`
		Error     string `json:"error"`
	}
	if err := daemonJSON(baseURL, http.MethodPost, "/api/tunnels/quick", map[string]any{"port": port}, &resp, 15*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "%sTạo Quick Tunnel thất bại:%s %v\n", cRed, cReset, err)
		return 1
	}
	if resp.PublicURL != "" {
		fmt.Printf("%sPublic URL:%s %s%s%s\n", cGreen, cReset, cBold, resp.PublicURL, cReset)
	} else {
		fmt.Printf("%sQuick Tunnel đang khởi tạo (status=%s). Xem tiến trình tại %s%s\n", cYellow, resp.Status, baseURL, cReset)
	}
	return 0
}

func cmdUnsharePort(baseURL string, port int) int {
	if err := ensureDaemonRunning(baseURL); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	if err := daemonJSON(baseURL, http.MethodDelete, fmt.Sprintf("/api/tunnels/quick?port=%d", port), nil, nil, 5*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "%sLỗi:%s %v\n", cRed, cReset, err)
		return 1
	}
	fmt.Printf("%sĐã dừng Quick Tunnel trên port %d.%s\n", cGreen, port, cReset)
	return 0
}

func cmdKillPort(st *store.Store, baseURL string, port int, pid uint32) int {
	snap, _ := getSnapshotFast(st, baseURL)
	for _, pe := range snap.Ports {
		if (port > 0 && pe.Port == port && (pid == 0 || pe.PID == pid)) || (pid > 0 && pe.PID == pid) {
			fmt.Printf("Đang dừng tiến trình: Port %d · PID %d · %s (%s)\n", pe.Port, pe.PID, pe.ProjectName, pe.WorkingDir)
		}
	}
	if err := ensureDaemonRunning(baseURL); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	var out struct {
		KilledPIDs []uint32 `json:"killedPids"`
	}
	if err := daemonJSON(baseURL, http.MethodPost, "/api/ports/kill", map[string]any{"port": port, "pid": pid}, &out, 6*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "%sKhông thể dừng tiến trình:%s %v\n", cRed, cReset, err)
		return 1
	}
	fmt.Printf("%sĐã dừng PID: %v%s\n", cGreen, out.KilledPIDs, cReset)
	return 0
}

func cmdProject(baseURL string, args []string) int {
	if err := ensureDaemonRunning(baseURL); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 1
	}
	sub := "ls"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "ls", "list":
		snap, err := fetchDaemonSnapshot(baseURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		if len(snap.Projects) == 0 {
			fmt.Println("Chưa có dự án nào được lưu. Bạn có thể ghim dự án trực tiếp trên Web UI (`tm`).")
			return 0
		}
		fmt.Printf("\n%s%-12s %-24s %-8s %-18s %s%s\n", cBold, "ID", "TÊN DỰ ÁN", "PORT", "TRẠNG THÁI", "THƯ MỤC", cReset)
		fmt.Println(strings.Repeat("─", 105))
		for _, p := range snap.Projects {
			fmt.Printf("%-12s %-24s :%-7d %-18s %s\n",
				p.ID, truncate(p.Name, 23), p.Port, p.RunState, p.WorkingDir)
		}
		fmt.Println()
		return 0

	case "start":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm project start <id_hoặc_tên>")
			return 1
		}
		if err := daemonJSON(baseURL, http.MethodPost, "/api/projects/start", map[string]any{"id": args[1]}, nil, 8*time.Second); err != nil {
			fmt.Fprintf(os.Stderr, "%sLỗi:%s %v\n", cRed, cReset, err)
			return 1
		}
		fmt.Printf("%sĐã khởi chạy dự án %q.%s\n", cGreen, args[1], cReset)
		return 0

	case "stop":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm project stop <id_hoặc_tên>")
			return 1
		}
		snap, _ := fetchDaemonSnapshot(baseURL)
		var extPID uint32
		for _, p := range snap.Projects {
			if p.ID == args[1] || strings.EqualFold(p.Name, args[1]) {
				extPID = p.ActivePID
				break
			}
		}
		if err := daemonJSON(baseURL, http.MethodPost, "/api/projects/stop", map[string]any{"id": args[1], "pid": extPID}, nil, 8*time.Second); err != nil {
			fmt.Fprintf(os.Stderr, "%sLỗi:%s %v\n", cRed, cReset, err)
			return 1
		}
		fmt.Printf("%sĐã dừng dự án %q.%s\n", cGreen, args[1], cReset)
		return 0

	case "logs":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm project logs <id_hoặc_tên>")
			return 1
		}
		snap, err := fetchDaemonSnapshot(baseURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		stream := ""
		for _, p := range snap.Projects {
			if p.ID == args[1] || strings.EqualFold(p.Name, args[1]) {
				stream = p.LogStreamID
				break
			}
		}
		if stream == "" {
			fmt.Fprintf(os.Stderr, "Không tìm thấy dự án %q\n", args[1])
			return 1
		}
		var lines []struct {
			TS   string `json:"ts"`
			Text string `json:"text"`
		}
		if err := daemonJSON(baseURL, http.MethodGet, "/api/logs?stream="+url.QueryEscape(stream), nil, &lines, 5*time.Second); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		for _, l := range lines {
			fmt.Printf("%s[%s]%s %s\n", cDim, l.TS, cReset, l.Text)
		}
		return 0

	default:
		fmt.Fprintln(os.Stderr, "Cách dùng: tm project <ls|start|stop|logs>")
		return 1
	}
}

func cmdRoutes(st *store.Store, baseURL string, args []string) int {
	sub := "ls"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "ls", "list":
		snap, err := getSnapshotFast(st, baseURL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		fmt.Printf("\n%s%-12s %-34s %-10s %-16s %s%s\n", cBold, "LOẠI", "PUBLIC URL", "PORT", "TRẠNG THÁI", "DỰ ÁN & THƯ MỤC", cReset)
		fmt.Println(strings.Repeat("─", 112))
		for _, r := range snap.Routes {
			urlLabel := r.PublicURL
			if r.Path != "" {
				urlLabel += " (" + r.Path + ")"
			}
			projInfo := "—"
			if r.ProjectName != "" {
				projInfo = fmt.Sprintf("%s (%s)", r.ProjectName, r.WorkingDir)
			}
			statusCol := cGreen + "ONLINE" + cReset
			if r.Status == "offline_origin" {
				statusCol = cYellow + "OFFLINE (502)" + cReset
			}
			fmt.Printf("%-12s %-34s :%-9d %-25s %s\n",
				strings.ToUpper(r.Kind), truncate(urlLabel, 33), r.TargetPort, statusCol, truncateMiddle(projInfo, 42))
		}
		fmt.Println()
		return 0

	case "add":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm route add <hostname> <port> [--path ^/api]")
			return 1
		}
		if err := ensureDaemonRunning(baseURL); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		hostname := args[1]
		port, _ := strconv.Atoi(args[2])
		routePath := ""
		for i := 3; i < len(args)-1; i++ {
			if args[i] == "--path" {
				routePath = args[i+1]
			}
		}
		if err := daemonJSON(baseURL, http.MethodPost, "/api/tunnels/zerotrust/routes", map[string]any{
			"hostname": hostname,
			"port":     port,
			"path":     routePath,
			"protocol": "http",
		}, nil, 15*time.Second); err != nil {
			fmt.Fprintf(os.Stderr, "%sLỗi thêm Zero Trust route:%s %v\n", cRed, cReset, err)
			return 1
		}
		fmt.Printf("%sĐã trỏ https://%s -> http://localhost:%d thành công!%s\n", cGreen, hostname, port, cReset)
		return 0

	case "rm", "delete":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Cách dùng: tm route rm <hostname> [--path ^/api]")
			return 1
		}
		if err := ensureDaemonRunning(baseURL); err != nil {
			fmt.Fprintf(os.Stderr, "%v\n", err)
			return 1
		}
		hostname := args[1]
		routePath := ""
		for i := 2; i < len(args)-1; i++ {
			if args[i] == "--path" {
				routePath = args[i+1]
			}
		}
		ep := fmt.Sprintf("/api/tunnels/zerotrust/routes?hostname=%s&path=%s&removeDns=true",
			url.QueryEscape(hostname), url.QueryEscape(routePath))
		if err := daemonJSON(baseURL, http.MethodDelete, ep, nil, nil, 15*time.Second); err != nil {
			fmt.Fprintf(os.Stderr, "%sLỗi xóa Zero Trust route:%s %v\n", cRed, cReset, err)
			return 1
		}
		fmt.Printf("%sĐã xóa route %s.%s\n", cGreen, hostname, cReset)
		return 0

	default:
		fmt.Fprintln(os.Stderr, "Cách dùng: tm route <ls|add|rm>")
		return 1
	}
}

func cmdDaemon(st *store.Store, baseURL string, args []string) int {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "run":
		cfg := st.GetConfig()
		addr := fmt.Sprintf("127.0.0.1:%d", cfg.DaemonPort)
		srv := server.NewDaemonServer(st)

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-sigCh
			srv.Shutdown()
		}()

		if err := srv.Run(addr); err != nil {
			fmt.Fprintf(os.Stderr, "Daemon stopped with error: %v\n", err)
			return 1
		}
		return 0

	case "start":
		if err := ensureDaemonRunning(baseURL); err != nil {
			fmt.Fprintf(os.Stderr, "%sLỗi:%s %v\n", cRed, cReset, err)
			return 1
		}
		fmt.Printf("%sDaemon đang chạy tại %s%s\n", cGreen, baseURL, cReset)
		return 0

	case "stop":
		if !isDaemonHealthy(baseURL) {
			fmt.Println("Daemon hiện không chạy.")
			return 0
		}
		_ = daemonJSON(baseURL, http.MethodPost, "/api/daemon/shutdown", nil, nil, 3*time.Second)
		fmt.Printf("%sĐã dừng Tunnel Manager daemon.%s\n", cGreen, cReset)
		return 0

	case "status":
		if isDaemonHealthy(baseURL) {
			fmt.Printf("%sDaemon đang hoạt động tại %s%s\n", cGreen, baseURL, cReset)
		} else {
			fmt.Printf("%sDaemon đang tắt.%s Dùng `tm` hoặc `tm daemon start` để bật.\n", cYellow, cReset)
		}
		return 0

	case "autostart":
		enable := true
		if len(args) > 1 && (args[1] == "off" || args[1] == "false" || args[1] == "0") {
			enable = false
		}
		if err := server.SetAutostart(enable); err != nil {
			fmt.Fprintf(os.Stderr, "%sLỗi cập nhật Windows Startup:%s %v\n", cRed, cReset, err)
			return 1
		}
		if enable {
			fmt.Printf("%sĐã bật khởi động cùng Windows.%s\n", cGreen, cReset)
		} else {
			fmt.Printf("%sĐã tắt khởi động cùng Windows.%s\n", cYellow, cReset)
		}
		return 0

	default:
		fmt.Fprintln(os.Stderr, "Cách dùng: tm daemon <start|stop|status|run|autostart on|off>")
		return 1
	}
}

func getSnapshotFast(st *store.Store, baseURL string) (server.SystemSnapshot, error) {
	if isDaemonHealthy(baseURL) {
		return fetchDaemonSnapshot(baseURL)
	}
	srv := server.NewDaemonServer(st)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return srv.BuildSnapshot(ctx), nil
}

func fetchDaemonSnapshot(baseURL string) (server.SystemSnapshot, error) {
	var snap server.SystemSnapshot
	err := daemonJSON(baseURL, http.MethodGet, "/api/snapshot", nil, &snap, 4*time.Second)
	return snap, err
}

func isDaemonHealthy(baseURL string) bool {
	client := &http.Client{Timeout: 350 * time.Millisecond}
	resp, err := client.Get(baseURL + "/api/health")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func ensureDaemonRunning(baseURL string) error {
	if isDaemonHealthy(baseURL) {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "daemon", "run")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if isDaemonHealthy(baseURL) {
			return nil
		}
		time.Sleep(120 * time.Millisecond)
	}
	return fmt.Errorf("daemon không phản hồi tại %s sau 4 giây", baseURL)
}

func daemonJSON(baseURL, method, path string, body any, dest any, timeout time.Duration) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var errDoc struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &errDoc) == nil && errDoc.Error != "" {
			return fmt.Errorf("%s", errDoc.Error)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if dest != nil && len(raw) > 0 {
		return json.Unmarshal(raw, dest)
	}
	return nil
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func truncateMiddle(s string, max int) string {
	r := []rune(s)
	if len(r) <= max || max < 10 {
		return s
	}
	head := (max - 1) / 2
	tail := max - 1 - head
	return string(r[:head]) + "…" + string(r[len(r)-tail:])
}

func printHelp(baseURL string) {
	fmt.Printf(`%s%sTunnel Manager (tm)%s — Quản lý Port, Thư mục Dự án & Cloudflare Tunnels
Web Dashboard: %s

%sCác lệnh chính:%s
  tm                         Khởi chạy daemon nền (nếu chưa bật) và mở Web Dashboard
  tm ls [--all]              Hiển thị bảng Port đang chạy ↔ Thư mục dự án ↔ Public Tunnel
  tm share <port>            Tạo nhanh Quick Tunnel (*.trycloudflare.com) cho port
  tm unshare <port>          Tắt Quick Tunnel của port
  tm kill <port> [--pid N]   Dừng sạch cây tiến trình đang giữ port
  tm route ls                Xem toàn bộ domain Zero Trust & Quick Tunnel đang hoạt động
  tm route add <host> <port> Trỏ domain Zero Trust mới (tự tạo CNAME DNS)
  tm route rm <host>         Xóa domain Zero Trust
  tm project <ls|start|stop|logs> Quản lý các dự án đã lưu
  tm daemon <start|stop|status|autostart on|off> Quản lý tiến trình nền
`, cBold, cOrange, cReset, baseURL, cBold, cReset)
}
