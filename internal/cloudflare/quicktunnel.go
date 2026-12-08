//go:build windows

package cloudflare

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"tunnel-manager/internal/winproc"
)

var tryCloudflareRe = regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`)

type QuickTunnelInstance struct {
	ID         string    `json:"id"`
	TargetPort int       `json:"targetPort"`
	PID        uint32    `json:"pid"`
	PublicURL  string    `json:"publicUrl"`
	Status     string    `json:"status"` // "starting" | "online" | "stopped" | "error"
	Error      string    `json:"error,omitempty"`
	StartedAt  time.Time `json:"startedAt"`

	mu       sync.Mutex
	job      *winproc.JobObject
	cmd      *exec.Cmd
	urlReady chan struct{}
	once     sync.Once
}

type QuickTunnelManager struct {
	mu       sync.Mutex
	byPort   map[int]*QuickTunnelInstance
	onChange func()
	logFn    func(tunnelID string, line string)
}

func NewQuickTunnelManager(onChange func(), logFn func(tunnelID string, line string)) *QuickTunnelManager {
	return &QuickTunnelManager{
		byPort:   make(map[int]*QuickTunnelInstance),
		onChange: onChange,
		logFn:    logFn,
	}
}

func FindCloudflaredBinary() (string, error) {
	if p, err := exec.LookPath("cloudflared"); err == nil {
		return p, nil
	}
	candidates := []string{
		`C:\Program Files (x86)\cloudflared\cloudflared.exe`,
		`C:\Program Files\cloudflared\cloudflared.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("không tìm thấy cloudflared.exe trên máy")
}

func (m *QuickTunnelManager) Start(port int, waitTimeout time.Duration) (*QuickTunnelInstance, error) {
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("port không hợp lệ: %d", port)
	}

	m.mu.Lock()
	if existing, ok := m.byPort[port]; ok {
		existing.mu.Lock()
		st := existing.Status
		existing.mu.Unlock()
		if st == "online" || st == "starting" {
			m.mu.Unlock()
			if waitTimeout > 0 {
				select {
				case <-existing.urlReady:
				case <-time.After(waitTimeout):
				}
			}
			return existing.Clone(), nil
		}
	}
	m.mu.Unlock()

	bin, err := FindCloudflaredBinary()
	if err != nil {
		return nil, err
	}

	job, err := winproc.NewKillOnCloseJob()
	if err != nil {
		return nil, err
	}

	targetURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	cmd := exec.Command(bin, "tunnel", "--no-autoupdate", "--metrics", "127.0.0.1:0", "--url", targetURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		_ = job.TerminateAndClose()
		return nil, fmt.Errorf("không thể khởi chạy cloudflared: %w", err)
	}

	pid := uint32(cmd.Process.Pid)
	_ = job.AssignPID(pid)

	inst := &QuickTunnelInstance{
		ID:         fmt.Sprintf("qt-%d-%d", port, pid),
		TargetPort: port,
		PID:        pid,
		Status:     "starting",
		StartedAt:  time.Now(),
		job:        job,
		cmd:        cmd,
		urlReady:   make(chan struct{}),
	}

	m.mu.Lock()
	m.byPort[port] = inst
	m.mu.Unlock()
	m.notify()

	// Output scanner goroutine
	go func() {
		defer pr.Close()
		scanner := bufio.NewScanner(pr)
		for scanner.Scan() {
			line := scanner.Text()
			if m.logFn != nil {
				m.logFn(inst.ID, line)
			}
			if match := tryCloudflareRe.FindString(line); match != "" {
				inst.mu.Lock()
				if inst.PublicURL == "" {
					inst.PublicURL = match
					inst.Status = "online"
					inst.once.Do(func() { close(inst.urlReady) })
				}
				inst.mu.Unlock()
				m.notify()
			}
		}
	}()

	// Wait reaper goroutine
	go func() {
		waitErr := cmd.Wait()
		_ = pw.Close()
		_ = job.TerminateAndClose()

		inst.mu.Lock()
		if inst.Status != "stopped" {
			if waitErr != nil && inst.PublicURL == "" {
				inst.Status = "error"
				inst.Error = waitErr.Error()
			} else {
				inst.Status = "stopped"
			}
		}
		inst.once.Do(func() { close(inst.urlReady) })
		inst.mu.Unlock()

		m.mu.Lock()
		if cur, ok := m.byPort[port]; ok && cur.ID == inst.ID {
			delete(m.byPort, port)
		}
		m.mu.Unlock()
		m.notify()
	}()

	if waitTimeout > 0 {
		select {
		case <-inst.urlReady:
		case <-time.After(waitTimeout):
		}
	}

	return inst.Clone(), nil
}

func (m *QuickTunnelManager) StopByPort(port int) error {
	m.mu.Lock()
	inst, ok := m.byPort[port]
	if ok {
		delete(m.byPort, port)
	}
	m.mu.Unlock()
	if !ok {
		// Also check if an unmanaged quick tunnel process is targeting this port and terminate it.
		return stopExternalQuickTunnelOnPort(port)
	}

	inst.mu.Lock()
	inst.Status = "stopped"
	job := inst.job
	inst.job = nil
	inst.once.Do(func() { close(inst.urlReady) })
	inst.mu.Unlock()

	err := job.TerminateAndClose()
	m.notify()
	return err
}

func stopExternalQuickTunnelOnPort(port int) error {
	snap := winproc.SnapshotAllProcesses()
	for pid, entry := range snap {
		if strings.EqualFold(entry.Name, "cloudflared.exe") || strings.EqualFold(entry.Name, "cloudflared") {
			pInfo := winproc.InspectProcess(pid, snap)
			if m := cmdURLPortRe.FindStringSubmatch(pInfo.CommandLine); len(m) == 2 {
				if fmt.Sprintf("%d", port) == m[1] {
					return winproc.KillProcessTree(pid)
				}
			}
		}
	}
	return fmt.Errorf("không tìm thấy Quick Tunnel nào đang chạy cho port %d", port)
}

func (m *QuickTunnelManager) StopAll() {
	m.mu.Lock()
	ports := make([]int, 0, len(m.byPort))
	for p := range m.byPort {
		ports = append(ports, p)
	}
	m.mu.Unlock()
	for _, p := range ports {
		_ = m.StopByPort(p)
	}
}

func (m *QuickTunnelManager) ManagedPIDMap() map[uint32]ManagedQuickMeta {
	m.mu.Lock()
	defer m.mu.Unlock()
	res := make(map[uint32]ManagedQuickMeta, len(m.byPort))
	for _, inst := range m.byPort {
		inst.mu.Lock()
		res[inst.PID] = ManagedQuickMeta{
			ID:         inst.ID,
			TargetPort: inst.TargetPort,
			PublicURL:  inst.PublicURL,
			Status:     inst.Status,
		}
		inst.mu.Unlock()
	}
	return res
}

func (m *QuickTunnelManager) notify() {
	if m.onChange != nil {
		m.onChange()
	}
}

func (i *QuickTunnelInstance) Clone() *QuickTunnelInstance {
	i.mu.Lock()
	defer i.mu.Unlock()
	return &QuickTunnelInstance{
		ID:         i.ID,
		TargetPort: i.TargetPort,
		PID:        i.PID,
		PublicURL:  i.PublicURL,
		Status:     i.Status,
		Error:      i.Error,
		StartedAt:  i.StartedAt,
	}
}
