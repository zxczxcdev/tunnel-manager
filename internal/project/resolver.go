package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"tunnel-manager/internal/winproc"
)

type ResolvedProject struct {
	ProjectName string `json:"projectName"`
	ProjectRoot string `json:"projectRoot"`
	WorkingDir  string `json:"workingDir"`
	Stack       string `json:"stack"`
	MarkerFile  string `json:"markerFile,omitempty"`
}

type cachedMeta struct {
	resolved  ResolvedProject
	expiresAt time.Time
}

var (
	metaCacheMu sync.Mutex
	metaCache   = make(map[string]cachedMeta)

	genericFolderNames = map[string]bool{
		"frontend": true, "backend": true, "server": true, "client": true,
		"web": true, "api": true, "app": true, "apps": true,
		"worker": true, "bot": true, "src": true, "cmd": true,
		"service": true, "gateway": true, "admin": true,
	}

	markerFiles = []string{
		"package.json",
		"pyproject.toml",
		"requirements.txt",
		"go.mod",
		"Cargo.toml",
		"pubspec.yaml",
		"composer.json",
		"pom.xml",
		"build.gradle",
		"docker-compose.yml",
		"compose.yaml",
		".git",
	}

	winAbsPathRe = regexp.MustCompile(`(?i)[a-z]:\\[^\s"'<>|]+`)
)

func ResolveFromProcess(proc winproc.ProcessInfo, lookupProc func(uint32) winproc.ProcessInfo) ResolvedProject {
	workingDir := pickEffectiveDir(proc, lookupProc)
	stack := detectStack(proc.Name, proc.CommandLine, workingDir)
	if workingDir == "" {
		return ResolvedProject{
			ProjectName: fallbackProcessLabel(proc.Name),
			Stack:       stack,
		}
	}

	cacheKey := strings.ToLower(workingDir) + "|" + stack
	metaCacheMu.Lock()
	if hit, ok := metaCache[cacheKey]; ok && time.Now().Before(hit.expiresAt) {
		metaCacheMu.Unlock()
		return hit.resolved
	}
	metaCacheMu.Unlock()

	projectRoot, marker := findProjectRoot(workingDir)
	if projectRoot == "" {
		projectRoot = workingDir
	}
	if stack == "" || stack == "Process" {
		stack = inferStackFromMarker(marker, stack)
	}
	name := deriveProjectName(projectRoot, workingDir, marker)
	if name == "" {
		name = fallbackProcessLabel(proc.Name)
	}

	res := ResolvedProject{
		ProjectName: name,
		ProjectRoot: projectRoot,
		WorkingDir:  workingDir,
		Stack:       stack,
		MarkerFile:  marker,
	}

	metaCacheMu.Lock()
	metaCache[cacheKey] = cachedMeta{
		resolved:  res,
		expiresAt: time.Now().Add(15 * time.Second),
	}
	metaCacheMu.Unlock()

	return res
}

func pickEffectiveDir(proc winproc.ProcessInfo, lookupProc func(uint32) winproc.ProcessInfo) string {
	cwd := strings.TrimSpace(proc.WorkingDir)
	cmdCandidate := extractProjectPathFromCmdLine(proc.CommandLine, proc.ExecutablePath)

	if cwd != "" && !isGenericSystemOrHomeRoot(cwd) {
		// If CWD is inside node_modules or build artifacts, cmdCandidate or normalized cwd handles it.
		return cwd
	}
	if cmdCandidate != "" && !isGenericSystemOrHomeRoot(cmdCandidate) {
		return cmdCandidate
	}

	// Walk up to 2 parent hops if CWD was missing or Windows\System32.
	currParent := proc.ParentPID
	for hop := 0; hop < 2 && currParent > 4 && lookupProc != nil; hop++ {
		pInfo := lookupProc(currParent)
		if pInfo.WorkingDir != "" && !isGenericSystemOrHomeRoot(pInfo.WorkingDir) {
			return pInfo.WorkingDir
		}
		currParent = pInfo.ParentPID
	}

	if cmdCandidate != "" {
		return cmdCandidate
	}
	return cwd
}

func extractProjectPathFromCmdLine(cmdLine string, exePath string) string {
	if cmdLine == "" {
		return ""
	}
	exeLower := strings.ToLower(filepath.Clean(exePath))
	tokens := splitWindowsCmdLine(cmdLine)
	for idx, tok := range tokens {
		// First token is almost always the runtime binary itself (node.exe, python.exe, etc.).
		if idx == 0 && (strings.HasSuffix(strings.ToLower(tok), ".exe") || (exeLower != "" && strings.ToLower(filepath.Clean(tok)) == exeLower)) {
			continue
		}
		candidate := strings.Trim(tok, `"'.,;)`)
		// Handle flags like --prefix=F:\path or --cwd=F:\path
		if eqIdx := strings.IndexByte(candidate, '='); eqIdx > 0 && len(candidate) > eqIdx+3 && candidate[eqIdx+2] == ':' {
			candidate = strings.Trim(candidate[eqIdx+1:], `"'`)
		}
		if len(candidate) < 4 || candidate[1] != ':' || (candidate[2] != '\\' && candidate[2] != '/') {
			continue
		}
		cleaned := filepath.Clean(candidate)
		lower := strings.ToLower(cleaned)
		if exeLower != "" && lower == exeLower {
			continue
		}
		if isDriveRoot(cleaned) || isSystemBinaryDir(cleaned) {
			continue
		}
		cleaned = stripInternalDirs(cleaned)
		if isDriveRoot(cleaned) || isSystemBinaryDir(cleaned) {
			continue
		}
		if info, err := os.Stat(cleaned); err == nil {
			if info.IsDir() {
				return cleaned
			}
			dir := filepath.Dir(cleaned)
			if !isDriveRoot(dir) {
				return dir
			}
		}
		dir := stripInternalDirs(filepath.Dir(cleaned))
		if !isDriveRoot(dir) && !isSystemBinaryDir(dir) {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				return dir
			}
		}
	}
	return ""
}

func splitWindowsCmdLine(cmd string) []string {
	var args []string
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && (ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n') {
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func stripInternalDirs(p string) string {
	cleaned := filepath.Clean(p)
	lower := strings.ToLower(cleaned)

	// Keep package root for globally installed npm packages: ...\npm\node_modules\<pkg>(\...)
	if gIdx := strings.Index(lower, `\npm\node_modules\`); gIdx > 2 {
		rest := cleaned[gIdx+len(`\npm\node_modules\`):]
		parts := strings.Split(rest, `\`)
		if len(parts) > 0 && parts[0] != "" {
			if strings.HasPrefix(parts[0], "@") && len(parts) > 1 {
				return cleaned[:gIdx+len(`\npm\node_modules\`)] + parts[0] + `\` + parts[1]
			}
			return cleaned[:gIdx+len(`\npm\node_modules\`)] + parts[0]
		}
	}

	markers := []string{
		`\node_modules\`, `\node_modules`,
		`\.venv\`, `\.venv`,
		`\venv\`, `\venv`,
		`\.next\`, `\.next`,
		`\__pycache__\`,
		`\dist-bot\`, `\dist\`, `\build\`, `\target\`,
	}
	for _, m := range markers {
		if idx := strings.Index(lower, m); idx > 2 {
			cleaned = cleaned[:idx]
			lower = strings.ToLower(cleaned)
		}
	}
	return cleaned
}

func findProjectRoot(startDir string) (string, string) {
	base := stripInternalDirs(startDir)
	curr := base
	homeDir, _ := os.UserHomeDir()
	homeClean := strings.ToLower(filepath.Clean(homeDir))

	for depth := 0; depth < 5; depth++ {
		if curr == "" || isDriveRoot(curr) {
			break
		}
		if strings.ToLower(curr) == homeClean {
			// Avoid treating the user home directory itself as a project root.
			break
		}
		for _, mf := range markerFiles {
			candidate := filepath.Join(curr, mf)
			if _, err := os.Stat(candidate); err == nil {
				return curr, mf
			}
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
	}
	return base, ""
}

func deriveProjectName(projectRoot string, workingDir string, marker string) string {
	if projectRoot == "" {
		return ""
	}
	base := filepath.Base(projectRoot)
	parent := filepath.Base(filepath.Dir(projectRoot))
	parentIsMeaningful := parent != "" && parent != "." && !strings.HasSuffix(parent, `:`) &&
		!strings.EqualFold(parent, "Users") &&
		!strings.EqualFold(parent, "Documents") &&
		!strings.EqualFold(parent, "development") &&
		!strings.EqualFold(parent, "Desktop")

	if genericFolderNames[strings.ToLower(base)] && parentIsMeaningful {
		return parent + " / " + base
	}

	// If workingDir is a distinct subpackage inside a monorepo root, show Root / Subdir.
	if workingDir != "" && !strings.EqualFold(workingDir, projectRoot) {
		subBase := filepath.Base(workingDir)
		if genericFolderNames[strings.ToLower(subBase)] {
			return base + " / " + subBase
		}
	}

	if marker == "package.json" {
		if pkgName := readPackageJSONName(filepath.Join(projectRoot, "package.json")); pkgName != "" {
			if genericFolderNames[strings.ToLower(base)] {
				return pkgName
			}
		}
	}
	return base
}

func readPackageJSONName(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 256*1024 {
		return ""
	}
	var doc struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return ""
	}
	return strings.TrimSpace(doc.Name)
}

func detectStack(procName string, cmdLine string, workingDir string) string {
	pLower := strings.ToLower(strings.TrimSuffix(procName, ".exe"))
	cLower := strings.ToLower(cmdLine)

	switch {
	case pLower == "cloudflared":
		return "Cloudflared"
	case pLower == "mongod":
		return "MongoDB"
	case pLower == "postgres":
		return "PostgreSQL"
	case pLower == "redis-server":
		return "Redis"
	case pLower == "mysqld" || pLower == "mariadbd":
		return "MySQL"
	case strings.Contains(pLower, "docker") || pLower == "wslrelay" || pLower == "vpnkit":
		return "Docker / WSL"
	}

	switch {
	case strings.Contains(cLower, `\next`) || strings.Contains(cLower, `/next`) || strings.Contains(cLower, "next-server"):
		return "Next.js"
	case strings.Contains(cLower, "vite"):
		return "Vite"
	case strings.Contains(cLower, "nuxt"):
		return "Nuxt"
	case strings.Contains(cLower, "astro"):
		return "Astro"
	case strings.Contains(cLower, "@nestjs") || strings.Contains(cLower, "nest.js"):
		return "NestJS"
	case strings.Contains(cLower, "uvicorn"):
		return "FastAPI / Uvicorn"
	case strings.Contains(cLower, "gunicorn"):
		return "Gunicorn"
	case strings.Contains(cLower, "manage.py") && strings.Contains(cLower, "runserver"):
		return "Django"
	case strings.Contains(cLower, "flask"):
		return "Flask"
	case strings.Contains(cLower, "streamlit"):
		return "Streamlit"
	case strings.Contains(cLower, "gradio"):
		return "Gradio"
	case strings.Contains(cLower, "hermes_cli"):
		return "Hermes Gateway"
	}

	switch pLower {
	case "node":
		return "Node.js"
	case "bun":
		return "Bun"
	case "deno":
		return "Deno"
	case "python", "pythonw", "python3":
		return "Python"
	case "go":
		return "Go"
	case "java", "javaw":
		return "Java"
	case "php", "php-cgi":
		return "PHP"
	case "ruby":
		return "Ruby"
	case "dotnet":
		return ".NET"
	case "dart", "flutter":
		return "Flutter / Dart"
	}

	if workingDir != "" {
		if _, err := os.Stat(filepath.Join(workingDir, "Cargo.toml")); err == nil {
			return "Rust"
		}
		if _, err := os.Stat(filepath.Join(workingDir, "go.mod")); err == nil {
			return "Go"
		}
	}
	if pLower != "" {
		return pLower
	}
	return "Process"
}

func inferStackFromMarker(marker string, current string) string {
	switch marker {
	case "package.json":
		return "Node.js"
	case "pyproject.toml", "requirements.txt":
		return "Python"
	case "go.mod":
		return "Go"
	case "Cargo.toml":
		return "Rust"
	case "pubspec.yaml":
		return "Flutter / Dart"
	case "composer.json":
		return "PHP"
	}
	return current
}

func fallbackProcessLabel(procName string) string {
	clean := strings.TrimSuffix(procName, ".exe")
	if clean == "" {
		return "Unknown"
	}
	return clean
}

func isDriveRoot(p string) bool {
	cleaned := filepath.Clean(p)
	return len(cleaned) <= 3 && strings.HasSuffix(cleaned, `:\`)
}

func isSystemBinaryDir(p string) bool {
	lower := strings.ToLower(p)
	return strings.HasPrefix(lower, `c:\windows\`) ||
		strings.HasPrefix(lower, `c:\program files\`) ||
		strings.HasPrefix(lower, `c:\program files (x86)\`) ||
		strings.Contains(lower, `\appdata\local\programs\python\`) ||
		strings.Contains(lower, `\appdata\roaming\npm\node_modules\`) ||
		strings.HasPrefix(lower, `c:\python`)
}

func isGenericSystemOrHomeRoot(p string) bool {
	cleaned := filepath.Clean(p)
	if isDriveRoot(cleaned) {
		return true
	}
	lower := strings.ToLower(cleaned)
	if strings.HasPrefix(lower, `c:\windows`) ||
		strings.HasPrefix(lower, `c:\program files`) {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil {
		if lower == strings.ToLower(filepath.Clean(home)) {
			return true
		}
	}
	return false
}
