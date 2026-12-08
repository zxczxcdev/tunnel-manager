//go:build windows

package winproc

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDPAPIRoundTrip(t *testing.T) {
	secret := "cf_test_token_12345_!@#$"
	enc, err := ProtectSecret(secret)
	if err != nil {
		t.Fatalf("ProtectSecret failed: %v", err)
	}
	if !strings.HasPrefix(enc, "dpapi:") || strings.Contains(enc, secret) {
		t.Fatalf("expected encrypted dpapi payload, got %q", enc)
	}
	dec, err := UnprotectSecret(enc)
	if err != nil {
		t.Fatalf("UnprotectSecret failed: %v", err)
	}
	if dec != secret {
		t.Fatalf("expected %q, got %q", secret, dec)
	}
}

func TestTCPListenerAndPEBInspection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	selfPID := uint32(os.Getpid())

	listeners, err := ListTCPListeners()
	if err != nil {
		t.Fatalf("ListTCPListeners: %v", err)
	}
	found := false
	for _, l := range listeners {
		if l.Port == port && l.PID == selfPID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected to find self listener on port %d (pid %d)", port, selfPID)
	}

	// Spawn a child process in a temporary project directory using a relative command and read its PEB CWD.
	tmpDir := t.TempDir()
	job, err := NewKillOnCloseJob()
	if err != nil {
		t.Fatalf("NewKillOnCloseJob: %v", err)
	}
	defer job.TerminateAndClose()

	cmd := exec.Command("cmd.exe", "/c", "ping -n 10 127.0.0.1 >nul")
	cmd.Dir = tmpDir
	if err := cmd.Start(); err != nil {
		t.Fatalf("cmd.Start: %v", err)
	}
	childPID := uint32(cmd.Process.Pid)
	if err := job.AssignPID(childPID); err != nil {
		t.Fatalf("AssignPID: %v", err)
	}

	snap := SnapshotAllProcesses()
	info := InspectProcess(childPID, snap)
	if !strings.EqualFold(filepath.Clean(info.WorkingDir), filepath.Clean(tmpDir)) {
		t.Fatalf("expected PEB WorkingDir %q, got %q", tmpDir, info.WorkingDir)
	}
	if !strings.Contains(strings.ToLower(info.CommandLine), "127.0.0.1") {
		t.Fatalf("expected PEB CommandLine to contain ping command, got %q", info.CommandLine)
	}

	if err := job.TerminateAndClose(); err != nil {
		t.Fatalf("TerminateAndClose: %v", err)
	}
	_ = cmd.Wait()
}
