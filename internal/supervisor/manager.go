//go:build windows

package supervisor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"tunnel-manager/internal/cloudflare"
	"tunnel-manager/internal/project"
	"tunnel-manager/internal/store"
	"tunnel-manager/internal/winproc"
)

type ManagedRun struct {
	ProjectID string
	PID       uint32
	StartedAt time.Time
	Status    string // "running" | "stopped" | "error"
	LastError string
	job       *winproc.JobObject
}

type SavedProjectStatus struct {
	store.SavedProject
	RunState    string                `json:"runState"` // "stopped" | "running_managed" | "running_external" | "error"
	ActivePID   uint32                `json:"activePid,omitempty"`
	ActivePort  int                   `json:"activePort,omitempty"`
	StartedAt   *time.Time            `json:"startedAt,omitempty"`
	LastError   string                `json:"lastError,omitempty"`
	Tunnels     []project.TunnelBadge `json:"tunnels"`
	LogStreamID string                `json:"logStreamId"`
}

type WorkspaceCandidate struct {
	Name       string `json:"name"`
	WorkingDir string `json:"workingDir"`
	Command    string `json:"command"`
	Stack      string `json:"stack"`
}

type Supervisor struct {
	mu       sync.Mutex
	store    *store.Store
	logs     *LogHub
	quick    *cloudflare.QuickTunnelManager
	zt       *cloudflare.ZeroTrustClient
	runs     map[string]*ManagedRun
	onChange func()
}

func NewSupervisor(
	st *store.Store,
	logs *LogHub,
	quick *cloudflare.QuickTunnelManager,
	zt *cloudflare.ZeroTrustClient,
	onChange func(),
) *Supervisor {
	return &Supervisor{
		store:    st,
		logs:     logs,
		quick:    quick,
		zt:       zt,
		runs:     make(map[string]*ManagedRun),
		onChange: onChange,
	}
}

func (s *Supervisor) StartProject(ctx context.Context, idOrName string) error {
	proj, ok := s.store.GetProject(idOrName)
	if !ok {
		return fmt.Errorf("không tìm thấy dự án %q", idOrName)
	}
	if strings.TrimSpace(proj.Command) == "" {
		return fmt.Errorf("dự án %q chưa cấu hình lệnh chạy (Command)", proj.Name)
	}
	if info, err := os.Stat(proj.WorkingDir); err != nil || !info.IsDir() {
		return fmt.Errorf("thư mục dự án không tồn tại: %s", proj.WorkingDir)
	}

	s.mu.Lock()
	if existing, exists := s.runs[proj.ID]; exists && existing.Status == "running" {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	job, err := winproc.NewKillOnCloseJob()
	if err != nil {
		return err
	}

	cmd := exec.Command("cmd.exe", "/c", proj.Command)
	cmd.Dir = proj.WorkingDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	env := os.Environ()
	for k, v := range proj.Env {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}
	if proj.Port > 0 {
		env = append(env, fmt.Sprintf("PORT=%d", proj.Port))
	}
	cmd.Env = env

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		_ = job.TerminateAndClose()
		return fmt.Errorf("khởi chạy lệnh thất bại: %w", err)
	}

	pid := uint32(cmd.Process.Pid)
	_ = job.AssignPID(pid)
	streamID := "project:" + proj.ID
	s.logs.Append(streamID, fmt.Sprintf("=== Started %s (PID %d) in %s: %s ===", proj.Name, pid, proj.WorkingDir, proj.Command))

	run := &ManagedRun{
		ProjectID: proj.ID,
		PID:       pid,
		StartedAt: time.Now(),
		Status:    "running",
		job:       job,
	}

	s.mu.Lock()
	s.runs[proj.ID] = run
	s.mu.Unlock()
	s.notify()

	go func() {
		defer pr.Close()
		sc := bufio.NewScanner(pr)
		buf := make([]byte, 0, 64*1024)
		sc.Buffer(buf, 512*1024)
		for sc.Scan() {
			s.logs.Append(streamID, sc.Text())
		}
	}()

	go func() {
		waitErr := cmd.Wait()
		_ = pw.Close()
		_ = job.TerminateAndClose()

		s.mu.Lock()
		if cur, ok := s.runs[proj.ID]; ok && cur.PID == pid {
			if waitErr != nil && cur.Status == "running" {
				cur.Status = "error"
				cur.LastError = waitErr.Error()
				s.logs.Append(streamID, fmt.Sprintf("=== Exited with error: %v ===", waitErr))
			} else {
				cur.Status = "stopped"
				s.logs.Append(streamID, "=== Stopped ===")
			}
			cur.job = nil
		}
		s.mu.Unlock()
		s.notify()
	}()

	// Trigger configured Auto-Tunnel
	if proj.Port > 0 {
		switch proj.AutoTunnel {
		case "quick":
			go func() {
				_, _ = s.quick.Start(proj.Port, 5*time.Second)
			}()
		case "zerotrust":
			if proj.TunnelHostname != "" {
				go func() {
					cfg := s.store.GetConfig()
					tok, _ := s.store.GetAPIToken()
					if tok != "" && cfg.Cloudflare.AccountID != "" && cfg.Cloudflare.TunnelID != "" {
						_, _ = s.zt.UpsertRoute(context.Background(), tok, cloudflare.UpsertRouteRequest{
							AccountID: cfg.Cloudflare.AccountID,
							TunnelID:  cfg.Cloudflare.TunnelID,
							Hostname:  proj.TunnelHostname,
							Path:      proj.TunnelPath,
							Port:      proj.Port,
						})
					}
				}()
			}
		}
	}

	return nil
}

func (s *Supervisor) StopProject(idOrName string, externalPID uint32) error {
	proj, ok := s.store.GetProject(idOrName)
	if !ok {
		return fmt.Errorf("không tìm thấy dự án %q", idOrName)
	}

	s.mu.Lock()
	run, hasManaged := s.runs[proj.ID]
	var job *winproc.JobObject
	if hasManaged && run != nil {
		run.Status = "stopped"
		job = run.job
		run.job = nil
		delete(s.runs, proj.ID)
	}
	s.mu.Unlock()

	if job != nil {
		_ = job.TerminateAndClose()
	} else if externalPID > 4 {
		if err := winproc.KillProcessTree(externalPID); err != nil {
			return err
		}
	}

	if proj.Port > 0 && proj.AutoTunnel == "quick" {
		_ = s.quick.StopByPort(proj.Port)
	}
	s.notify()
	return nil
}

func (s *Supervisor) StopAll() {
	s.mu.Lock()
	jobs := make([]*winproc.JobObject, 0, len(s.runs))
	for _, r := range s.runs {
		if r.job != nil {
			jobs = append(jobs, r.job)
			r.job = nil
		}
	}
	s.runs = make(map[string]*ManagedRun)
	s.mu.Unlock()
	for _, j := range jobs {
		_ = j.TerminateAndClose()
	}
}

func (s *Supervisor) MatchPort(port int, workingDir string, projectRoot string) (string, bool) {
	cfg := s.store.GetConfig()
	s.mu.Lock()
	defer s.mu.Unlock()

	wClean := filepath.Clean(workingDir)
	rClean := filepath.Clean(projectRoot)

	for _, p := range cfg.Projects {
		pDir := filepath.Clean(p.WorkingDir)
		dirMatches := (workingDir != "" && strings.EqualFold(wClean, pDir)) ||
			(projectRoot != "" && strings.EqualFold(rClean, pDir))

		if p.Port > 0 && p.Port == port && (dirMatches || workingDir == "") {
			run, ok := s.runs[p.ID]
			return p.ID, ok && run.Status == "running"
		}
		if dirMatches && (p.Port == 0 || p.Port == port) {
			run, ok := s.runs[p.ID]
			return p.ID, ok && run.Status == "running"
		}
	}
	return "", false
}

func (s *Supervisor) BuildProjectStatuses(ports []project.PortEntry, badgesByPort map[int][]project.TunnelBadge) []SavedProjectStatus {
	cfg := s.store.GetConfig()
	s.mu.Lock()
	runsCopy := make(map[string]ManagedRun, len(s.runs))
	for k, v := range s.runs {
		runsCopy[k] = *v
	}
	s.mu.Unlock()

	portBySavedID := make(map[string]project.PortEntry)
	for _, pe := range ports {
		if pe.SavedProjectID != "" {
			portBySavedID[pe.SavedProjectID] = pe
		}
	}

	out := make([]SavedProjectStatus, 0, len(cfg.Projects))
	for _, p := range cfg.Projects {
		st := SavedProjectStatus{
			SavedProject: p,
			RunState:     "stopped",
			Tunnels:      []project.TunnelBadge{},
			LogStreamID:  "project:" + p.ID,
		}
		if p.Port > 0 {
			if b := badgesByPort[p.Port]; len(b) > 0 {
				st.Tunnels = b
			}
		}

		if run, ok := runsCopy[p.ID]; ok {
			if run.Status == "running" {
				st.RunState = "running_managed"
				st.ActivePID = run.PID
				st.ActivePort = p.Port
				t := run.StartedAt
				st.StartedAt = &t
			} else if run.Status == "error" {
				st.RunState = "error"
				st.LastError = run.LastError
			}
		}

		if pe, ok := portBySavedID[p.ID]; ok {
			st.ActivePort = pe.Port
			st.ActivePID = pe.PID
			if len(pe.Tunnels) > 0 {
				st.Tunnels = pe.Tunnels
			}
			if pe.StartedAt != nil && st.StartedAt == nil {
				st.StartedAt = pe.StartedAt
			}
			if st.RunState != "running_managed" {
				st.RunState = "running_external"
			}
		}

		out = append(out, st)
	}
	return out
}

func ScanWorkspaceFolder(rootDir string) ([]WorkspaceCandidate, error) {
	rootDir = filepath.Clean(strings.TrimSpace(rootDir))
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil, err
	}

	var out []WorkspaceCandidate
	inspectDir := func(dir string) {
		pkgPath := filepath.Join(dir, "package.json")
		if raw, err := os.ReadFile(pkgPath); err == nil {
			var doc struct {
				Name    string            `json:"name"`
				Scripts map[string]string `json:"scripts"`
			}
			if json.Unmarshal(raw, &doc) == nil {
				cmd := ""
				for _, key := range []string{"dev", "start"} {
					if _, ok := doc.Scripts[key]; ok {
						cmd = "npm run " + key
						break
					}
				}
				name := filepath.Base(dir)
				if name == "frontend" || name == "backend" || name == "web" || name == "server" {
					name = filepath.Base(filepath.Dir(dir)) + " / " + name
				}
				out = append(out, WorkspaceCandidate{
					Name:       name,
					WorkingDir: dir,
					Command:    cmd,
					Stack:      "Node.js",
				})
				return
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "pyproject.toml")); err == nil {
			out = append(out, WorkspaceCandidate{
				Name:       filepath.Base(dir),
				WorkingDir: dir,
				Command:    "python -m uvicorn app.main:app --reload",
				Stack:      "Python",
			})
			return
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			out = append(out, WorkspaceCandidate{
				Name:       filepath.Base(dir),
				WorkingDir: dir,
				Command:    "go run .",
				Stack:      "Go",
			})
		}
	}

	inspectDir(rootDir)
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "node_modules" {
			continue
		}
		sub := filepath.Join(rootDir, e.Name())
		inspectDir(sub)
		// Also check 1 level deeper for frontend/backend monorepo folders
		for _, subName := range []string{"frontend", "backend", "web", "server", "api"} {
			deep := filepath.Join(sub, subName)
			if info, err := os.Stat(deep); err == nil && info.IsDir() {
				inspectDir(deep)
			}
		}
	}
	return out, nil
}

func (s *Supervisor) notify() {
	if s.onChange != nil {
		s.onChange()
	}
}
