package project

import (
	"os"
	"path/filepath"
	"testing"

	"tunnel-manager/internal/winproc"
)

func TestResolveProjectAndConflicts(t *testing.T) {
	root := t.TempDir()
	appA := filepath.Join(root, "AcmePlatform", "backend")
	appB := filepath.Join(root, "TranslateApp", "backend")
	if err := os.MkdirAll(appA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(appB, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(appA, "requirements.txt"), []byte("fastapi\nuvicorn\n"), 0o644)
	_ = os.WriteFile(filepath.Join(appB, "pyproject.toml"), []byte("[project]\nname='translate-app'\n"), 0o644)

	resA := ResolveFromProcess(winproc.ProcessInfo{
		PID:         1001,
		Name:        "python.exe",
		WorkingDir:  appA,
		CommandLine: `"python.exe" -m uvicorn app.main:app --port 8000`,
	}, nil)

	if resA.ProjectName != "AcmePlatform / backend" {
		t.Fatalf("expected 'AcmePlatform / backend', got %q", resA.ProjectName)
	}
	if resA.Stack != "FastAPI / Uvicorn" {
		t.Fatalf("expected 'FastAPI / Uvicorn', got %q", resA.Stack)
	}

	// Verify stripInternalDirs for node_modules path in CommandLine when WorkingDir is generic.
	shopDir := filepath.Join(root, "StorefrontApp")
	nextBin := filepath.Join(shopDir, "node_modules", "next", "dist", "bin")
	_ = os.MkdirAll(nextBin, 0o755)
	_ = os.WriteFile(filepath.Join(shopDir, "package.json"), []byte(`{"name":"storefront-app"}`), 0o644)
	scriptPath := filepath.Join(nextBin, "next")
	_ = os.WriteFile(scriptPath, []byte(""), 0o644)

	resShop := ResolveFromProcess(winproc.ProcessInfo{
		PID:            1002,
		Name:           "node.exe",
		ExecutablePath: `C:\Program Files\nodejs\node.exe`,
		WorkingDir:     `C:\Windows\System32`,
		CommandLine:    `"C:\Program Files\nodejs\node.exe" ` + scriptPath + ` start -p 3100`,
	}, nil)

	if ! equalPath(resShop.ProjectRoot, shopDir) {
		t.Fatalf("expected ProjectRoot %q, got %q", shopDir, resShop.ProjectRoot)
	}
	if resShop.Stack != "Next.js" {
		t.Fatalf("expected stack Next.js, got %q", resShop.Stack)
	}
}

func equalPath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}
