//go:build windows

package eradicate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"tunnel-manager/internal/winproc"
)

type MechanismKind string

const (
	KindWatchdogProcess MechanismKind = "watchdog_process"
	KindTargetProcess   MechanismKind = "target_process"
	KindStartupFile     MechanismKind = "startup_file"
	KindScheduledTask   MechanismKind = "scheduled_task"
	KindRegistryRun     MechanismKind = "registry_run"
)

type PersistenceItem struct {
	ID          string        `json:"id"`
	Kind        MechanismKind `json:"kind"`
	Name        string        `json:"name"`
	Location    string        `json:"location"`
	Command     string        `json:"command"`
	Detail      string        `json:"detail,omitempty"`
	PID         uint32        `json:"pid,omitempty"`
	TaskFull    string        `json:"taskFull,omitempty"`
	FilePath    string        `json:"filePath,omitempty"`
	RegHive     string        `json:"regHive,omitempty"` // "HKCU" | "HKLM"
	RegValue    string        `json:"regValue,omitempty"`
	MatchReason string        `json:"matchReason,omitempty"`
	ActionLabel string        `json:"actionLabel"`
}

type TargetQuery struct {
	Port        int      `json:"port"`
	PID         uint32   `json:"pid"`
	WorkingDir  string   `json:"workingDir"`
	ProjectRoot string   `json:"projectRoot"`
	ProjectName string   `json:"projectName"`
	Hostnames   []string `json:"hostnames,omitempty"`
}

type ActionResult struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Success    bool   `json:"success"`
	NeedsAdmin bool   `json:"needsAdmin,omitempty"`
	Message    string `json:"message"`
}

var (
	// Shell/IDE/OS roots that must NEVER be killed as a project watchdog!
	safeAncestorRoots = map[string]bool{
		"explorer": true, "services": true, "wininit": true, "svchost": true,
		"winlogon": true, "lsass": true, "csrss": true, "smss": true,
		"system": true, "idle": true,
		"code": true, "cursor": true, "windsurf": true, "qoder": true, "agy": true,
		"windowsterminal": true, "openconsole": true, "conhost": true,
		"steam": true, "steamwebhelper": true,
		"devenv": true, "idea64": true, "pycharm64": true, "webstorm64": true,
	}

	scriptPathInTextRe = regexp.MustCompile(`(?i)[a-z]:\\[^\r\n"'<>|]+?\.(?:vbs|bat|cmd|ps1|py|js|mjs|sh)`)
)

// ScanAllMachinePersistence returns every non-Microsoft Startup file, HKCU/HKLM Run entry,
// custom Scheduled Task, and active background watchdog script process on the system.
func ScanAllMachinePersistence(ctx context.Context) ([]PersistenceItem, error) {
	var items []PersistenceItem

	// 1. Startup Folders
	items = append(items, scanStartupFolders()...)

	// 2. Registry Run keys
	items = append(items, scanRegistryRun()...)

	// 3. Scheduled Tasks (non-Microsoft)
	items = append(items, scanScheduledTasks(ctx)...)

	// 4. Active background watchdog processes (powershell/cmd/pythonw/wscript running *watchdog*, *supervisor*, start_*.cmd, __omp_worker_shell_process)
	items = append(items, scanActiveWatchdogProcesses()...)

	return items, nil
}

// ScanForTarget finds all persistence mechanisms & ancestor watchdogs linked to a specific running project/port.
func ScanForTarget(ctx context.Context, q TargetQuery) ([]PersistenceItem, error) {
	snap := winproc.SnapshotAllProcesses()
	procCache := make(map[uint32]winproc.ProcessInfo)
	getProc := func(pid uint32) winproc.ProcessInfo {
		if p, ok := procCache[pid]; ok {
			return p
		}
		p := winproc.InspectProcess(pid, snap)
		procCache[pid] = p
		return p
	}

	var matched []PersistenceItem
	seenID := make(map[string]bool)
	addItem := func(it PersistenceItem) {
		if seenID[it.ID] {
			return
		}
		seenID[it.ID] = true
		matched = append(matched, it)
	}

	// Collect search tokens from WorkingDir, ProjectRoot, ProjectName, Port, Hostnames, and Ancestor scripts!
	keywords := buildSearchTokens(q)

	// 1. Walk UP the ParentPID chain of q.PID to catch live parent loops/watchdogs!
	if q.PID > 4 {
		targetProc := getProc(q.PID)
		var ancestors []PersistenceItem
		curr := targetProc.ParentPID
		for depth := 0; depth < 6 && curr > 4; depth++ {
			anc := getProc(curr)
			if anc.PID == 0 || anc.Name == "" {
				break
			}
			baseLower := strings.ToLower(strings.TrimSuffix(anc.Name, ".exe"))
			if safeAncestorRoots[baseLower] {
				break
			}
			cmdLower := strings.ToLower(anc.CommandLine)
			// Do not kill the global shared OMP master daemon that hosts OTHER projects;
			// stop at __omp_worker_shell_process (which supervises ONLY this single service!).
			if strings.Contains(cmdLower, "__omp_worker_daemon") || strings.Contains(cmdLower, "__omp_supervised") {
				break
			}

			// Extract any script path referenced by the ancestor so Startup/Tasks pointing to that script match too!
			for _, sp := range extractScriptPaths(anc.CommandLine) {
				keywords = appendToken(keywords, strings.ToLower(sp))
				keywords = appendToken(keywords, strings.ToLower(filepath.Dir(sp)))
				baseScript := strings.ToLower(filepath.Base(sp))
				if len(baseScript) >= 5 {
					keywords = appendToken(keywords, baseScript)
				}
			}

			ancestors = append(ancestors, PersistenceItem{
				ID:          fmt.Sprintf("proc:%d", anc.PID),
				Kind:        KindWatchdogProcess,
				Name:        fmt.Sprintf("%s (PID %d)", anc.Name, anc.PID),
				Location:    anc.WorkingDir,
				Command:     firstNonEmpty(anc.CommandLine, anc.ExecutablePath),
				Detail:      fmt.Sprintf("Tiến trình cha cấp %d đang giám sát / giữ vòng lặp cho PID %d", depth+1, q.PID),
				PID:         anc.PID,
				MatchReason: "Tiến trình cha trực tiếp (Parent Watchdog)",
				ActionLabel: "Diệt cây tiến trình cha (Kill Watchdog)",
			})

			curr = anc.ParentPID
		}

		// Add outermost supervisor first so it is terminated before inner children!
		for i := len(ancestors) - 1; i >= 0; i-- {
			addItem(ancestors[i])
		}

		// Also add the target process itself (killed last!)
		addItem(PersistenceItem{
			ID:          fmt.Sprintf("target:%d", targetProc.PID),
			Kind:        KindTargetProcess,
			Name:        fmt.Sprintf("%s (PID %d — Port :%d)", targetProc.Name, targetProc.PID, q.Port),
			Location:    firstNonEmpty(q.WorkingDir, targetProc.WorkingDir),
			Command:     firstNonEmpty(targetProc.CommandLine, targetProc.ExecutablePath),
			Detail:      "Tiến trình chính đang mở port của dự án",
			PID:         targetProc.PID,
			MatchReason: fmt.Sprintf("Đang giữ Port :%d", q.Port),
			ActionLabel: "Dừng tiến trình dự án",
		})
	}

	// 2. Scan all machine persistence items and match against keywords & port!
	allItems, _ := ScanAllMachinePersistence(ctx)
	for _, item := range allItems {
		if item.PID > 0 && seenID[fmt.Sprintf("proc:%d", item.PID)] {
			continue
		}
		if item.PID > 0 && item.PID == q.PID {
			continue
		}
		if reason := matchPersistenceItem(item, q.Port, keywords); reason != "" {
			item.MatchReason = reason
			addItem(item)
		}
	}

	return matched, nil
}

// ExecuteEradication disables/quarantines/kills the selected persistence items in safe anti-respawn order:
// 1. Scheduled Tasks -> 2. Startup Files -> 3. Registry Run -> 4. Watchdog Processes -> 5. Target Port Process.
func ExecuteEradication(ctx context.Context, items []PersistenceItem, quarantineBaseDir string, elevate bool) []ActionResult {
	ordered := make([]PersistenceItem, 0, len(items))
	priority := func(k MechanismKind) int {
		switch k {
		case KindScheduledTask:
			return 1
		case KindStartupFile:
			return 2
		case KindRegistryRun:
			return 3
		case KindWatchdogProcess:
			return 4
		case KindTargetProcess:
			return 5
		default:
			return 6
		}
	}
	ordered = append(ordered, items...)
	for i := 1; i < len(ordered); i++ {
		for j := i; j > 0 && priority(ordered[j].Kind) < priority(ordered[j-1].Kind); j-- {
			ordered[j], ordered[j-1] = ordered[j-1], ordered[j]
		}
	}

	if elevate {
		return executeElevatedUAC(ctx, ordered, quarantineBaseDir)
	}

	results := make([]ActionResult, 0, len(ordered))
	for _, it := range ordered {
		var err error
		var msg string
		needsAdmin := false

		switch it.Kind {
		case KindScheduledTask:
			msg, err = disableScheduledTask(ctx, it.TaskFull)
			if err != nil && isAccessDeniedErr(err) {
				needsAdmin = true
			}
		case KindStartupFile:
			msg, err = quarantineStartupFile(it.FilePath, quarantineBaseDir)
			if err != nil && isAccessDeniedErr(err) {
				needsAdmin = true
			}
		case KindRegistryRun:
			msg, err = removeRegistryRunValue(it.RegHive, it.RegValue, it.Command, quarantineBaseDir)
			if err != nil && (strings.EqualFold(it.RegHive, "HKLM") || isAccessDeniedErr(err)) {
				needsAdmin = true
			}
		case KindWatchdogProcess, KindTargetProcess:
			if it.PID > 4 {
				if !winproc.IsProcessAlive(it.PID) {
					msg = fmt.Sprintf("Đã dừng sạch cùng cây tiến trình cha (PID %d)", it.PID)
				} else {
					err = winproc.KillSupervisorFirstTree(it.PID)
					if err != nil {
						// Double-check after short grace window if process actually died
						time.Sleep(60 * time.Millisecond)
						if !winproc.IsProcessAlive(it.PID) {
							err = nil
							msg = fmt.Sprintf("Đã dừng sạch tiến trình PID %d", it.PID)
						} else if isAccessDeniedErr(err) {
							needsAdmin = true
							err = fmt.Errorf("Tiến trình PID %d đang chạy với quyền Administrator (bấm nút Cấp quyền Admin UAC bên dưới để dừng)", it.PID)
						}
					} else {
						msg = fmt.Sprintf("Đã dừng sạch tiến trình PID %d và cây con", it.PID)
					}
				}
			}
		default:
			err = fmt.Errorf("loại cơ chế không hỗ trợ: %s", it.Kind)
		}

		if err != nil {
			results = append(results, ActionResult{
				ID:         it.ID,
				Name:       it.Name,
				Success:    false,
				NeedsAdmin: needsAdmin,
				Message:    err.Error(),
			})
		} else {
			results = append(results, ActionResult{
				ID:      it.ID,
				Name:    it.Name,
				Success: true,
				Message: msg,
			})
		}
	}
	return results
}

func isAccessDeniedErr(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "access is denied") ||
		strings.Contains(s, "quyền admin") ||
		strings.Contains(s, "0x80070005")
}

// executeElevatedUAC builds a small temporary PowerShell script for items requiring Administrator
// and invokes Windows UAC consent via `Start-Process powershell.exe -Verb RunAs -Wait`.
func executeElevatedUAC(ctx context.Context, ordered []PersistenceItem, quarantineBase string) []ActionResult {
	qDir := filepath.Join(quarantineBase, "quarantine", "startup")
	_ = os.MkdirAll(qDir, 0o700)

	var psLines []string
	psLines = append(psLines, "$ErrorActionPreference = 'SilentlyContinue'")

	for _, it := range ordered {
		switch it.Kind {
		case KindScheduledTask:
			if it.TaskFull != "" {
				psLines = append(psLines, fmt.Sprintf("schtasks.exe /End /TN %q | Out-Null", it.TaskFull))
				psLines = append(psLines, fmt.Sprintf("schtasks.exe /Change /TN %q /Disable | Out-Null", it.TaskFull))
			}
		case KindStartupFile:
			if it.FilePath != "" {
				dest := filepath.Join(qDir, fmt.Sprintf("%s_%s", time.Now().Format("20060102-150405"), filepath.Base(it.FilePath)))
				psLines = append(psLines, fmt.Sprintf("Move-Item -Force -LiteralPath %q -Destination %q", it.FilePath, dest))
			}
		case KindRegistryRun:
			if it.RegValue != "" {
				regPath := `HKCU:\Software\Microsoft\Windows\CurrentVersion\Run`
				if strings.EqualFold(it.RegHive, "HKLM") {
					regPath = `HKLM:\Software\Microsoft\Windows\CurrentVersion\Run`
				}
				psLines = append(psLines, fmt.Sprintf("Remove-ItemProperty -Path %q -Name %q -Force", regPath, it.RegValue))
			}
		case KindWatchdogProcess, KindTargetProcess:
			if it.PID > 4 {
				psLines = append(psLines, fmt.Sprintf("taskkill.exe /PID %d /T /F | Out-Null", it.PID))
			}
		}
	}

	tmpScript := filepath.Join(quarantineBase, "quarantine", fmt.Sprintf("uac_eradicate_%d.ps1", time.Now().UnixNano()))
	if err := os.WriteFile(tmpScript, []byte(strings.Join(psLines, "\r\n")), 0o600); err != nil {
		return []ActionResult{{ID: "uac", Name: "UAC Elevation", Success: false, Message: err.Error()}}
	}
	defer os.Remove(tmpScript)

	launcher := fmt.Sprintf(
		`$p = Start-Process -FilePath 'powershell.exe' -ArgumentList @('-NoProfile','-ExecutionPolicy','Bypass','-WindowStyle','Hidden','-File',%q) -Verb RunAs -Wait -PassThru; exit $p.ExitCode`,
		tmpScript,
	)
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", launcher)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return []ActionResult{{
			ID:      "uac",
			Name:    "Windows UAC Prompt",
			Success: false,
			Message: "Người dùng đã hủy hộp thoại UAC hoặc không thể nâng quyền: " + strings.TrimSpace(string(out)),
		}}
	}

	time.Sleep(150 * time.Millisecond)
	results := make([]ActionResult, 0, len(ordered))
	for _, it := range ordered {
		ok := true
		msg := "Đã thực thi thành công với quyền Administrator (UAC)"
		if (it.Kind == KindWatchdogProcess || it.Kind == KindTargetProcess) && it.PID > 4 && winproc.IsProcessAlive(it.PID) {
			ok = false
			msg = fmt.Sprintf("PID %d vẫn còn chạy sau khi thực thi UAC", it.PID)
		}
		if it.Kind == KindStartupFile && it.FilePath != "" {
			if _, err := os.Stat(it.FilePath); err == nil {
				ok = false
				msg = "File Startup vẫn còn tồn tại"
			}
		}
		results = append(results, ActionResult{
			ID:      it.ID,
			Name:    it.Name,
			Success: ok,
			Message: msg,
		})
	}
	return results
}

func scanStartupFolders() []PersistenceItem {
	var dirs []string
	if appData := os.Getenv("APPDATA"); appData != "" {
		dirs = append(dirs, filepath.Join(appData, `Microsoft\Windows\Start Menu\Programs\Startup`))
	}
	if progData := os.Getenv("ProgramData"); progData != "" {
		dirs = append(dirs, filepath.Join(progData, `Microsoft\Windows\Start Menu\Programs\Startup`))
	}

	var out []PersistenceItem
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || strings.EqualFold(e.Name(), "desktop.ini") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			cmdText, detail := inspectStartupFile(full)
			out = append(out, PersistenceItem{
				ID:          "startup:" + strings.ToLower(full),
				Kind:        KindStartupFile,
				Name:        e.Name(),
				Location:    dir,
				Command:     cmdText,
				Detail:      detail,
				FilePath:    full,
				ActionLabel: "Cách ly khỏi thư mục Windows Startup",
			})
		}
	}
	return out
}

func inspectStartupFile(fullPath string) (command string, detail string) {
	ext := strings.ToLower(filepath.Ext(fullPath))
	if ext == ".lnk" {
		target, args, wd := resolveShortcutLnk(fullPath)
		combined := strings.TrimSpace(target + " " + args)
		extra := ""
		// Follow target if it points to a .vbs / .cmd / .bat / .ps1 script!
		for _, sp := range append([]string{target}, extractScriptPaths(args)...) {
			if sp != "" {
				if body := readTextSnippet(sp, 4096); body != "" {
					extra = body
					break
				}
			}
		}
		if wd != "" {
			detail = "WorkingDir: " + wd
		}
		if extra != "" {
			if detail != "" {
				detail += " | "
			}
			detail += "Nội dung script: " + compactWhitespace(extra, 260)
		}
		if combined == "" {
			combined = fullPath
		}
		return combined, detail
	}

	body := readTextSnippet(fullPath, 4096)
	return compactWhitespace(body, 300), "File khởi động trực tiếp trong Startup Folder"
}

func resolveShortcutLnk(lnkPath string) (target, args, wd string) {
	// Fast PowerShell WScript.Shell COM shortcut resolution without CGO
	ps := fmt.Sprintf(
		`$s=(New-Object -ComObject WScript.Shell).CreateShortcut(%q); [PSCustomObject]@{T=$s.TargetPath;A=$s.Arguments;W=$s.WorkingDirectory} | ConvertTo-Json -Compress`,
		lnkPath,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	raw, err := cmd.Output()
	if err != nil {
		return "", "", ""
	}
	var doc struct {
		T string `json:"T"`
		A string `json:"A"`
		W string `json:"W"`
	}
	if json.Unmarshal(bytes.TrimSpace(raw), &doc) != nil {
		return "", "", ""
	}
	return doc.T, doc.A, doc.W
}

func scanRegistryRun() []PersistenceItem {
	type hiveSpec struct {
		label string
		key   registry.Key
		path  string
	}
	specs := []hiveSpec{
		{"HKCU", registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`},
		{"HKLM", registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Run`},
	}

	var out []PersistenceItem
	for _, sp := range specs {
		k, err := registry.OpenKey(sp.key, sp.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		for _, name := range names {
			if strings.EqualFold(name, "TunnelManager") {
				continue
			}
			val, _, err := k.GetStringValue(name)
			if err != nil || strings.TrimSpace(val) == "" {
				continue
			}
			// Ignore standard Windows entries
			valLower := strings.ToLower(val)
			if strings.Contains(valLower, `\windows defender\`) || strings.Contains(valLower, `\system32\securityhealth`) {
				continue
			}
			out = append(out, PersistenceItem{
				ID:          fmt.Sprintf("reg:%s:%s", sp.label, strings.ToLower(name)),
				Kind:        KindRegistryRun,
				Name:        fmt.Sprintf("%s\\...\\Run → %s", sp.label, name),
				Location:    sp.label + `\` + sp.path,
				Command:     val,
				RegHive:     sp.label,
				RegValue:    name,
				ActionLabel: "Gỡ khóa tự khởi động khỏi Registry",
			})
		}
		k.Close()
	}
	return out
}

func scanScheduledTasks(ctx context.Context) []PersistenceItem {
	tCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	ps := `Get-ScheduledTask | Where-Object { $_.TaskPath -notlike '\Microsoft*' -and $_.State -ne 'Disabled' } | ForEach-Object {
  $acts = @($_.Actions | ForEach-Object { [PSCustomObject]@{ E=$_.Execute; A=$_.Arguments; W=$_.WorkingDirectory } })
  [PSCustomObject]@{ P=$_.TaskPath; N=$_.TaskName; S=[string]$_.State; Acts=$acts }
} | ConvertTo-Json -Depth 4 -Compress`

	cmd := exec.CommandContext(tCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	raw, err := cmd.Output()
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}

	type taskAction struct {
		E string `json:"E"`
		A string `json:"A"`
		W string `json:"W"`
	}
	type taskEntry struct {
		P    string       `json:"P"`
		N    string       `json:"N"`
		S    string       `json:"S"`
		Acts []taskAction `json:"Acts"`
	}

	trimmed := bytes.TrimSpace(raw)
	var list []taskEntry
	if trimmed[0] == '[' {
		_ = json.Unmarshal(trimmed, &list)
	} else if trimmed[0] == '{' {
		var single taskEntry
		if json.Unmarshal(trimmed, &single) == nil {
			list = []taskEntry{single}
		}
	}

	var out []PersistenceItem
	for _, t := range list {
		fullName := t.P + t.N
		var cmdParts []string
		var wd string
		var scriptBodies []string
		for _, a := range t.Acts {
			line := strings.TrimSpace(a.E + " " + a.A)
			if line != "" {
				cmdParts = append(cmdParts, line)
			}
			if a.W != "" && wd == "" {
				wd = a.W
			}
			for _, sp := range extractScriptPaths(line) {
				if snippet := readTextSnippet(sp, 4096); snippet != "" {
					scriptBodies = append(scriptBodies, compactWhitespace(snippet, 260))
				}
			}
		}
		cmdJoined := strings.Join(cmdParts, " ; ")
		// Skip obvious browser/updater vendor tasks unless user wants them
		cmdLower := strings.ToLower(cmdJoined)
		if strings.Contains(cmdLower, `\google\update\`) || strings.Contains(cmdLower, `\microsoft\edgeupdate\`) {
			continue
		}

		detail := "Trạng thái: " + t.S
		if len(scriptBodies) > 0 {
			detail += " | Script: " + strings.Join(scriptBodies, " | ")
		}

		out = append(out, PersistenceItem{
			ID:          "task:" + strings.ToLower(fullName),
			Kind:        KindScheduledTask,
			Name:        fullName,
			Location:    firstNonEmpty(wd, "Windows Task Scheduler"),
			Command:     cmdJoined,
			Detail:      detail,
			TaskFull:    fullName,
			ActionLabel: "Dừng & Vô hiệu hóa Scheduled Task",
		})
	}
	return out
}

func scanActiveWatchdogProcesses() []PersistenceItem {
	snap := winproc.SnapshotAllProcesses()
	candidates := map[string]bool{
		"powershell": true, "pwsh": true, "cmd": true,
		"wscript": true, "cscript": true, "pythonw": true,
		"python": true, "bun": true, "node": true,
	}

	var out []PersistenceItem
	selfPID := uint32(os.Getpid())
	for pid, entry := range snap {
		if pid <= 4 || pid == selfPID {
			continue
		}
		base := strings.ToLower(strings.TrimSuffix(entry.Name, ".exe"))
		if !candidates[base] {
			continue
		}
		info := winproc.InspectProcess(pid, snap)
		cLower := strings.ToLower(info.CommandLine)
		if cLower == "" {
			continue
		}

		isWatchdog := strings.Contains(cLower, "watchdog") ||
			strings.Contains(cLower, "supervisor") ||
			strings.Contains(cLower, "__omp_worker_shell_process") ||
			strings.Contains(cLower, "start_bot.cmd") ||
			strings.Contains(cLower, "start-") ||
			base == "wscript"

		if !isWatchdog {
			continue
		}
		out = append(out, PersistenceItem{
			ID:          fmt.Sprintf("proc:%d", pid),
			Kind:        KindWatchdogProcess,
			Name:        fmt.Sprintf("%s (PID %d)", info.Name, pid),
			Location:    info.WorkingDir,
			Command:     info.CommandLine,
			Detail:      "Tiến trình script giám sát / tự khởi chạy lại đang chạy ngầm",
			PID:         pid,
			ActionLabel: "Diệt tiến trình Watchdog ngầm",
		})
	}
	return out
}

func buildSearchTokens(q TargetQuery) []string {
	var tokens []string
	for _, p := range []string{q.WorkingDir, q.ProjectRoot} {
		clean := strings.TrimSpace(p)
		if clean == "" {
			continue
		}
		tokens = appendToken(tokens, strings.ToLower(filepath.Clean(clean)))
		// Also forward-slash form for bash/omp shell.sh scripts!
		tokens = appendToken(tokens, strings.ToLower(filepath.ToSlash(filepath.Clean(clean))))

		base := strings.ToLower(filepath.Base(clean))
		if len(base) >= 4 && !isGenericToken(base) {
			tokens = appendToken(tokens, base)
		}
		parentBase := strings.ToLower(filepath.Base(filepath.Dir(clean)))
		if len(parentBase) >= 4 && !isGenericToken(parentBase) {
			tokens = appendToken(tokens, parentBase)
		}
	}

	for _, part := range strings.Split(q.ProjectName, "/") {
		slug := strings.ToLower(strings.TrimSpace(part))
		if len(slug) >= 4 && !isGenericToken(slug) {
			tokens = appendToken(tokens, slug)
		}
	}

	for _, h := range q.Hostnames {
		sub := strings.ToLower(strings.Split(h, ".")[0])
		if len(sub) >= 4 && !isGenericToken(sub) {
			tokens = appendToken(tokens, sub)
		}
	}
	return tokens
}

func matchPersistenceItem(item PersistenceItem, port int, tokens []string) string {
	haystack := strings.ToLower(item.Name + "\n" + item.Location + "\n" + item.Command + "\n" + item.Detail)

	// Also inspect referenced script files (e.g. omp shell.sh or watchdog.ps1) if present in Command!
	for _, sp := range extractScriptPaths(item.Command) {
		if body := readTextSnippet(sp, 6144); body != "" {
			haystack += "\n" + strings.ToLower(body)
		}
	}

	if port > 0 {
		portStr := strconv.Itoa(port)
		if strings.Contains(haystack, ":"+portStr) ||
			strings.Contains(haystack, "port "+portStr) ||
			strings.Contains(haystack, "port="+portStr) ||
			strings.Contains(haystack, "-p "+portStr) {
			return fmt.Sprintf("Tham chiếu trực tiếp tới Port %d", port)
		}
	}

	for _, tok := range tokens {
		if tok != "" && strings.Contains(haystack, tok) {
			return fmt.Sprintf("Khớp đường dẫn / định danh %q", tok)
		}
	}
	return ""
}

func disableScheduledTask(ctx context.Context, taskFull string) (string, error) {
	if strings.TrimSpace(taskFull) == "" {
		return "", fmt.Errorf("thiếu tên Scheduled Task")
	}
	tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	// Stop currently running instance (ignore error if not currently running)
	endCmd := exec.CommandContext(tCtx, "schtasks.exe", "/End", "/TN", taskFull)
	endCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	_ = endCmd.Run()

	// Disable task permanently
	disCmd := exec.CommandContext(tCtx, "schtasks.exe", "/Change", "/TN", taskFull, "/Disable")
	disCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := disCmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("không thể disable task %s (có thể cần chạy với quyền Admin): %s", taskFull, strings.TrimSpace(string(out)))
	}
	return fmt.Sprintf("Đã dừng & vô hiệu hóa Scheduled Task %s", taskFull), nil
}

func quarantineStartupFile(filePath string, quarantineBase string) (string, error) {
	if strings.TrimSpace(filePath) == "" {
		return "", fmt.Errorf("thiếu đường dẫn file Startup")
	}
	qDir := filepath.Join(quarantineBase, "quarantine", "startup")
	if err := os.MkdirAll(qDir, 0o700); err != nil {
		return "", err
	}
	dest := filepath.Join(qDir, fmt.Sprintf("%s_%s", time.Now().Format("20060102-150405"), filepath.Base(filePath)))
	if err := os.Rename(filePath, dest); err != nil {
		return "", fmt.Errorf("không thể di chuyển %s: %w", filePath, err)
	}
	return fmt.Sprintf("Đã gỡ khỏi Startup và lưu backup tại %s", dest), nil
}

func removeRegistryRunValue(hive, valueName, oldCmd, quarantineBase string) (string, error) {
	var root registry.Key
	if strings.EqualFold(hive, "HKLM") {
		root = registry.LOCAL_MACHINE
	} else {
		root = registry.CURRENT_USER
	}

	// Save backup record first
	qDir := filepath.Join(quarantineBase, "quarantine")
	_ = os.MkdirAll(qDir, 0o700)
	backupLine := fmt.Sprintf("[%s] %s\\Software\\Microsoft\\Windows\\CurrentVersion\\Run -> %s = %s\n",
		time.Now().Format(time.RFC3339), hive, valueName, oldCmd)
	if f, err := os.OpenFile(filepath.Join(qDir, "registry_removed.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		_, _ = f.WriteString(backupLine)
		_ = f.Close()
	}

	k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return "", fmt.Errorf("không thể mở khóa Registry %s (cần quyền Admin nếu là HKLM): %w", hive, err)
	}
	defer k.Close()

	if err := k.DeleteValue(valueName); err != nil {
		return "", err
	}
	return fmt.Sprintf("Đã xóa khóa khởi động %s (%s)", valueName, hive), nil
}

func extractScriptPaths(text string) []string {
	if text == "" {
		return nil
	}
	// Normalize forward slashes on drive paths like C:/Users/.../shell.sh
	normalized := strings.ReplaceAll(text, "/", `\`)
	matches := scriptPathInTextRe.FindAllString(normalized, -1)
	var out []string
	seen := make(map[string]bool)
	for _, m := range matches {
		clean := filepath.Clean(strings.Trim(m, `"' `))
		low := strings.ToLower(clean)
		if strings.HasPrefix(low, `c:\windows\`) ||
			strings.HasPrefix(low, `c:\program files`) ||
			strings.HasPrefix(low, `c:\python`) ||
			strings.Contains(low, `\appdata\local\programs\python\`) ||
			strings.Contains(low, `\.bun\install\global\`) ||
			strings.Contains(low, `\appdata\roaming\npm\node_modules\`) {
			continue
		}
		if !seen[low] {
			seen[low] = true
			out = append(out, clean)
		}
	}
	return out
}

func readTextSnippet(path string, maxBytes int) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > 512*1024 {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, maxBytes)
	n, _ := f.Read(buf)
	if n <= 0 {
		return ""
	}
	return string(buf[:n])
}

func compactWhitespace(s string, maxLen int) string {
	fields := strings.Fields(s)
	joined := strings.Join(fields, " ")
	r := []rune(joined)
	if len(r) > maxLen {
		return string(r[:maxLen]) + "…"
	}
	return joined
}

func isGenericToken(s string) bool {
	switch s {
	case "frontend", "backend", "server", "client", "web", "api", "app", "apps",
		"worker", "bot", "src", "dist", "main", "node", "python", "users",
		"documents", "development", "local", "roaming", "appdata", "share", "worktree":
		return true
	}
	return false
}

func appendToken(list []string, val string) []string {
	val = strings.TrimSpace(val)
	if val == "" {
		return list
	}
	for _, s := range list {
		if s == val {
			return list
		}
	}
	return append(list, val)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
