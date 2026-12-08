$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $MyInvocation.MyCommand.Path

Write-Host "[1/3] Building React Web Dashboard..." -ForegroundColor Cyan
Push-Location "$Root\web"
try {
    # Ensure esbuild platform binary is initialized if npm allowScripts skipped postinstall
    if (Test-Path "node_modules\esbuild\install.js") {
        node "node_modules\esbuild\install.js" | Out-Null
    }
    npm run typecheck
    if ($LASTEXITCODE -ne 0) { throw "TypeScript check failed" }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
} finally {
    Pop-Location
}

Write-Host "[2/3] Compiling single-binary tm.exe..." -ForegroundColor Cyan
Push-Location $Root
try {
    go build -ldflags="-s -w" -o "$Root\tm.exe" .\cmd\tm
    if ($LASTEXITCODE -ne 0) { throw "Go build failed" }
} finally {
    Pop-Location
}

$BinDir = "$HOME\bin"
if (Test-Path $BinDir) {
    Write-Host "[3/3] Installing tm.exe to $BinDir\tm.exe..." -ForegroundColor Cyan
    # Stop existing daemon if running so binary file lock on Windows is released cleanly
    if (Test-Path "$BinDir\tm.exe") {
        & "$BinDir\tm.exe" daemon stop | Out-Null
        Start-Sleep -Milliseconds 300
    }
    Copy-Item -Force "$Root\tm.exe" "$BinDir\tm.exe"
    Write-Host "Done! Installed to $BinDir\tm.exe" -ForegroundColor Green
} else {
    Write-Host "Done! Built $Root\tm.exe" -ForegroundColor Green
}
