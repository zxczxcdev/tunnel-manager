package project

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tunnel-manager/internal/winproc"
)

type Category string

const (
	CategoryDev      Category = "dev"
	CategoryDatabase Category = "database"
	CategoryTunnel   Category = "tunnel"
	CategorySystem   Category = "system"
)

type TunnelBadge struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // "quick" | "zerotrust"
	PublicURL string `json:"publicUrl"`
	Hostname string `json:"hostname"`
	Path     string `json:"path,omitempty"`
	Managed  bool   `json:"managed"`
	Status   string `json:"status"`
}

type ConflictPeer struct {
	PID         uint32   `json:"pid"`
	ProcessName string   `json:"processName"`
	ProjectName string   `json:"projectName"`
	WorkingDir  string   `json:"workingDir"`
	Addresses   []string `json:"addresses"`
}

type PortEntry struct {
	Key            string         `json:"key"` // "<port>:<pid>"
	Port           int            `json:"port"`
	Addresses      []string       `json:"addresses"`
	PID            uint32         `json:"pid"`
	ParentPID      uint32         `json:"parentPid"`
	ProcessName    string         `json:"processName"`
	ExecutablePath string         `json:"executablePath,omitempty"`
	CommandLine    string         `json:"commandLine,omitempty"`
	WorkingDir     string         `json:"workingDir"`
	ProjectRoot    string         `json:"projectRoot"`
	ProjectName    string         `json:"projectName"`
	Stack          string         `json:"stack"`
	Category       Category       `json:"category"`
	MemoryBytes    uint64         `json:"memoryBytes"`
	StartedAt      *time.Time     `json:"startedAt,omitempty"`
	SavedProjectID string         `json:"savedProjectId,omitempty"`
	ManagedByApp   bool           `json:"managedByApp"`
	Tunnels        []TunnelBadge  `json:"tunnels"`
	HasConflict    bool           `json:"hasConflict"`
	ConflictPeers  []ConflictPeer `json:"conflictPeers,omitempty"`
}

var (
	osSystemProcs = map[string]bool{
		"idle": true, "system": true, "svchost": true, "spoolsv": true,
		"lsass": true, "services": true, "wininit": true, "winlogon": true,
		"smss": true, "csrss": true, "searchindexer": true, "dashost": true,
		"wlanext": true, "sihost": true, "taskhostw": true, "explorer": true,
		"System": true,
	}

	desktopToolProcs = map[string]bool{
		"lghub_updater": true, "lghub_agent": true, "lghub": true,
		"mumunxmain": true, "mumuvmmheadless": true, "mumunxdevice": true,
		"hyperframes": true, "agy": true, "code": true, "cursor": true,
		"windsurf": true, "qoder": true, "ego": true, "ollama": true,
		"steam": true, "steamwebhelper": true, "discord": true, "spotify": true,
		"nvcontainer": true, "nvidia share": true, "onedrive": true,
	}

	databaseProcs = map[string]bool{
		"mongod": true, "mongos": true, "postgres": true,
		"mysqld": true, "mariadbd": true, "redis-server": true,
		"sqlservr": true, "clickhouse-server": true,
	}

	devRuntimeProcs = map[string]bool{
		"node": true, "bun": true, "deno": true,
		"python": true, "pythonw": true, "python3": true,
		"go": true, "java": true, "javaw": true,
		"php": true, "php-cgi": true, "ruby": true,
		"dotnet": true, "dart": true, "flutter": true,
		"cargo": true, "uvicorn": true, "gunicorn": true,
		"caddy": true, "nginx": true,
	}
)

type BuildPortEntriesInput struct {
	Listeners      []winproc.TCPListener
	DaemonPort     int
	TunnelsByPort  map[int][]TunnelBadge
	SavedPortMatch func(port int, workingDir string, projectRoot string) (savedID string, managed bool)
}

func BuildPortEntries(in BuildPortEntriesInput) []PortEntry {
	snap := winproc.SnapshotAllProcesses()
	procCache := make(map[uint32]winproc.ProcessInfo, 64)
	getProc := func(pid uint32) winproc.ProcessInfo {
		if p, ok := procCache[pid]; ok {
			return p
		}
		p := winproc.InspectProcess(pid, snap)
		procCache[pid] = p
		return p
	}

	type groupKey struct {
		port int
		pid  uint32
	}
	groupedAddrs := make(map[groupKey][]string)
	var keys []groupKey
	for _, l := range in.Listeners {
		gk := groupKey{port: l.Port, pid: l.PID}
		if _, exists := groupedAddrs[gk]; !exists {
			keys = append(keys, gk)
		}
		groupedAddrs[gk] = appendUniqueStr(groupedAddrs[gk], l.LocalAddr)
	}

	entries := make([]PortEntry, 0, len(keys))
	byPortIdx := make(map[int][]int)

	for _, gk := range keys {
		pInfo := getProc(gk.pid)
		resolved := ResolveFromProcess(pInfo, getProc)
		tunnels := in.TunnelsByPort[gk.port]

		var savedID string
		var managed bool
		if in.SavedPortMatch != nil {
			savedID, managed = in.SavedPortMatch(gk.port, resolved.WorkingDir, resolved.ProjectRoot)
		}

		cat := ClassifyProcess(gk.port, in.DaemonPort, pInfo, resolved, len(tunnels) > 0, savedID != "")
		var startedPtr *time.Time
		if !pInfo.StartedAt.IsZero() {
			t := pInfo.StartedAt
			startedPtr = &t
		}
		if tunnels == nil {
			tunnels = []TunnelBadge{}
		}

		entry := PortEntry{
			Key:            fmt.Sprintf("%d:%d", gk.port, gk.pid),
			Port:           gk.port,
			Addresses:      groupedAddrs[gk],
			PID:            gk.pid,
			ParentPID:      pInfo.ParentPID,
			ProcessName:    pInfo.Name,
			ExecutablePath: pInfo.ExecutablePath,
			CommandLine:    pInfo.CommandLine,
			WorkingDir:     resolved.WorkingDir,
			ProjectRoot:    resolved.ProjectRoot,
			ProjectName:    resolved.ProjectName,
			Stack:          resolved.Stack,
			Category:       cat,
			MemoryBytes:    pInfo.MemoryBytes,
			StartedAt:      startedPtr,
			SavedProjectID: savedID,
			ManagedByApp:   managed,
			Tunnels:        tunnels,
		}
		idx := len(entries)
		entries = append(entries, entry)
		byPortIdx[gk.port] = append(byPortIdx[gk.port], idx)
	}

	// Detect multi-PID port conflicts (e.g. 127.0.0.1:8000 vs 0.0.0.0:8000 owned by two different PIDs).
	for _, indices := range byPortIdx {
		if len(indices) <= 1 {
			continue
		}
		for _, idx := range indices {
			entries[idx].HasConflict = true
			peers := make([]ConflictPeer, 0, len(indices)-1)
			for _, otherIdx := range indices {
				if otherIdx == idx {
					continue
				}
				o := entries[otherIdx]
				peers = append(peers, ConflictPeer{
					PID:         o.PID,
					ProcessName: o.ProcessName,
					ProjectName: o.ProjectName,
					WorkingDir:  o.WorkingDir,
					Addresses:   o.Addresses,
				})
			}
			entries[idx].ConflictPeers = peers
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Port != entries[j].Port {
			return entries[i].Port < entries[j].Port
		}
		return entries[i].PID < entries[j].PID
	})

	return entries
}

func ClassifyProcess(port int, daemonPort int, proc winproc.ProcessInfo, res ResolvedProject, hasTunnel bool, isSaved bool) Category {
	pLower := strings.ToLower(strings.TrimSuffix(filepath.Base(proc.Name), ".exe"))
	if pLower == "cloudflared" || (daemonPort > 0 && port == daemonPort) {
		return CategoryTunnel
	}
	if hasTunnel || isSaved {
		return CategoryDev
	}
	if proc.PID <= 4 || osSystemProcs[pLower] {
		return CategorySystem
	}
	if databaseProcs[pLower] {
		return CategoryDatabase
	}
	if desktopToolProcs[pLower] {
		return CategorySystem
	}
	if port >= 49152 && !devRuntimeProcs[pLower] && res.MarkerFile == "" {
		return CategorySystem
	}
	if devRuntimeProcs[pLower] || res.MarkerFile != "" {
		return CategoryDev
	}
	exeLower := strings.ToLower(proc.ExecutablePath)
	if strings.HasPrefix(exeLower, `c:\windows\`) || strings.HasPrefix(exeLower, `c:\program files`) {
		return CategorySystem
	}
	return CategoryDev
}

func appendUniqueStr(list []string, val string) []string {
	for _, s := range list {
		if s == val {
			return list
		}
	}
	return append(list, val)
}
