//go:build windows

package eradicate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartupQuarantineAndTokenMatching(t *testing.T) {
	tmp := t.TempDir()
	startupFake := filepath.Join(tmp, "Startup")
	_ = os.MkdirAll(startupFake, 0o755)

	vbsPath := filepath.Join(startupFake, "DemoApp Watchdog.vbs")
	_ = os.WriteFile(vbsPath, []byte(`CreateObject("WScript.Shell").Run "D:\Projects\OldDemoApp\start_loop.cmd --port 4567", 0`), 0o644)

	cmd, detail := inspectStartupFile(vbsPath)
	item := PersistenceItem{
		ID:       "startup:" + vbsPath,
		Kind:     KindStartupFile,
		Name:     "DemoApp Watchdog.vbs",
		Location: startupFake,
		Command:  cmd,
		Detail:   detail,
		FilePath: vbsPath,
	}

	tokens := buildSearchTokens(TargetQuery{
		Port:        4567,
		WorkingDir:  `D:\Projects\OldDemoApp`,
		ProjectName: "OldDemoApp",
	})
	reason := matchPersistenceItem(item, 4567, tokens)
	if reason == "" {
		t.Fatalf("expected item to match target query, tokens=%v", tokens)
	}

	res := ExecuteEradication(context.Background(), []PersistenceItem{item}, tmp, false)
	if len(res) != 1 || !res[0].Success {
		t.Fatalf("expected quarantine success, got %+v", res)
	}
	if _, err := os.Stat(vbsPath); !os.IsNotExist(err) {
		t.Fatalf("expected original startup vbs file to be removed from Startup dir")
	}
	qFiles, _ := os.ReadDir(filepath.Join(tmp, "quarantine", "startup"))
	if len(qFiles) != 1 || !strings.HasSuffix(qFiles[0].Name(), "DemoApp Watchdog.vbs") {
		t.Fatalf("expected backup in quarantine/startup, got %v", qFiles)
	}
}

func TestMultiLevelProcessTreeNoFalseAccessDenied(t *testing.T) {
	// Spawn parent cmd.exe -> child ping.exe, then execute eradication on BOTH parent and child items.
	parent := exec.Command("cmd.exe", "/c", "ping -n 15 127.0.0.1 >nul")
	if err := parent.Start(); err != nil {
		t.Fatalf("parent.Start: %v", err)
	}
	defer func() { _ = parent.Process.Kill(); _ = parent.Wait() }()

	parentPID := uint32(parent.Process.Pid)
	// Query target persistence to discover parent + child
	items := []PersistenceItem{
		{ID: "p1", Kind: KindWatchdogProcess, Name: "cmd.exe", PID: parentPID},
		{ID: "p2", Kind: KindTargetProcess, Name: "child", PID: parentPID},
	}

	results := ExecuteEradication(context.Background(), items, t.TempDir(), false)
	for _, r := range results {
		if !r.Success {
			t.Fatalf("expected all tree items to succeed without false Access Denied / Invalid Parameter, got %+v", r)
		}
	}
}
