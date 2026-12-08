# Tunnel Manager (`tm`)

**Single-binary CLI + Local Web Dashboard for Windows developers to track every listening port, resolve its exact project directory, and manage Cloudflare Tunnels (Quick Tunnels & Zero Trust Named Tunnels) in one place.**

*Công cụ quản lý tập trung Port, Thư mục dự án đang chạy ngầm và Cloudflare Tunnels (Quick Tunnel & Zero Trust Domain) dành cho lập trình viên trên Windows.*

---

## Why Tunnel Manager? / Lý do ra đời

When running a dozen microservices, frontend/backend dev servers, and `cloudflared` tunnels across multiple terminals and IDEs on Windows, it is easy to lose control:
- **Standard Windows tools fail to show project directories**: Most dev commands (`node node_modules\next\dist\bin\next start -p 3000`, `python -m uvicorn app.main:app --port 8000`) use **relative paths**, so `netstat` + `Win32_Process.CommandLine` cannot tell you *which project folder* owns a port.
- **Silent Windows port collisions**: Windows allows one process to bind `127.0.0.1:8000` while another binds `0.0.0.0:8000`, causing baffling routing bugs with `cloudflared`.
- **Scattered tunnels**: Remotely-managed `Cloudflared` Zero Trust Windows services and ad-hoc `cloudflared tunnel --url` Quick Tunnels live completely separately.

**Tunnel Manager (`tm.exe`)** solves all of these in a single zero-dependency executable (~10 MB RAM):
1. **Direct Win32 PEB Memory Inspection (`NtQueryInformationProcess` + `ReadProcessMemory`)**: Resolves the exact **Current Working Directory (CWD)** and command line of both 64-bit and 32-bit WOW64 processes in `< 5ms` **without requiring Administrator privileges**.
2. **Zero-Config `cloudflared` Auto-Discovery**: Automatically probes local `cloudflared` metrics endpoints (`/config`, `/quicktunnel`, `/ready`, `/metrics`) to cross-link every live Zero Trust hostname and Quick Tunnel directly to its local port and project folder — and flags **`Offline Origin (502)`** when a domain points to a stopped local port.
3. **Multi-PID Port Conflict Detection**: Highlights ports where two different projects listen on `127.0.0.1` vs `0.0.0.0` simultaneously.
4. **1-Click Quick Tunnels & Zero Trust Subdomain Provisioning**: Spin up `*.trycloudflare.com` links (with instant QR codes for mobile testing) or connect a Cloudflare API Token (encrypted at rest via **Windows DPAPI**) to add/remove Zero Trust subdomains + `CNAME` DNS records right from the UI or CLI.
5. **Saved Projects & Clean Process Tree Termination**: Pin any running port as a Saved Project, scan entire workspace directories, stream realtime console logs over SSE, and terminate entire process trees cleanly via **Windows Job Objects** (zero orphaned `node.exe` / `python.exe` processes).
6. **24/7 Telegram Bot Alerting**: Automatic edge-triggered notifications (with anti-flap & recovery messages) sent to your Telegram Bot whenever a **Multi-PID Port Conflict** or **502 Offline Origin** is detected — Bot Token encrypted via Windows DPAPI.
7. **Deep Auto-Start Scanner & Permanent Eradicator (`tm nuke` & `tm startup`)**: Traces and disables every hidden resurrection mechanism keeping abandoned projects alive — **Parent Watchdog loops** (`.cmd`, `.ps1`, `pythonw supervisor.py`), **Windows Startup Folder** (`.vbs`, `.lnk`, `.bat` — safely quarantined to `~/.tunnel-manager/quarantine/`), **Windows Task Scheduler**, and **Registry `Run`** keys — executed in strict anti-respawn order.

---

## Quick Start / Cài đặt & Sử dụng nhanh

### Prerequisites / Yêu cầu
- **Windows 10 / 11 (x64)**
- **[cloudflared](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/)** installed in `PATH` or `C:\Program Files (x86)\cloudflared\`
- To build from source: **Go 1.23+** and **Node.js 20+**

### Build & Install / Đóng gói từ mã nguồn

```powershell
git clone https://github.com/zxczxcdev/tunnel-manager.git
cd tunnel-manager
powershell -ExecutionPolicy Bypass -File .\build.ps1
```

`build.ps1` compiles the React + Tailwind v4 Web Dashboard, embeds it into a single `tm.exe` binary via `go:embed`, and copies it to `$HOME\bin\tm.exe` if `$HOME\bin` exists.

---

## CLI Usage / Các lệnh CLI (`tm`)

```powershell
# Start background daemon (if not running) and open Web Dashboard (http://127.0.0.1:7788)
tm

# Instant terminal table: PORT | PROJECT & STACK | PROJECT DIRECTORY | PID/RAM | PUBLIC TUNNEL
tm ls
tm ls --sort name    # Sort alphabetically by project name
tm ls --all          # Include Databases & Windows System ports

# Create or stop a Quick Tunnel (*.trycloudflare.com) for any port
tm share 3000
tm unshare 3000

# View or manage Cloudflare Zero Trust Named Tunnel routes (+ auto DNS CNAME)
tm route ls
tm route add demo.example.com 5173
tm route add api.example.com 4000 --path ^/v1
tm route rm demo.example.com

# Manage Saved Projects (Dev Server + Auto-Tunnel)
tm project ls
tm project start my-webapp
tm project stop my-webapp
tm project logs my-webapp

# Cleanly kill the entire process tree holding a port (supports --pid for conflicting ports)
tm kill 8000 --pid 6004

# Deep-scan & permanently eradicate auto-restarting projects (Watchdogs + Task Scheduler + Startup + Registry)
tm startup                 # Audit all custom Startup scripts, Scheduled Tasks & background Watchdogs
tm nuke 8001               # Safe dry-run X-ray showing every mechanism resurrecting port 8001
tm nuke 8001 --yes         # Permanently disable tasks, quarantine Startup scripts & kill watchdogs first

# Telegram Bot alerts for Port Conflicts & 502 Offline Origins
tm telegram setup <bot_token> <chat_id>
tm telegram test
tm telegram on
tm telegram off

# Daemon & Windows Startup control
tm daemon status
tm daemon start
tm daemon stop
tm daemon autostart on
```

### Example `tm ls` Output

```text
TUNNEL MANAGER  Dev Ports: 6 · Public Tunnels: 3 · Conflicts: 1 · Offline Routes: 0
──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
PORT    DỰ ÁN & STACK              THƯ MỤC DỰ ÁN                              PID / RAM       PUBLIC TUNNEL
──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
:3000   AcmeWeb / frontend (Next…  D:\Projects\AcmeWeb\frontend               5820 (64M)      https://app.example.com
:4100   Storefront (Node.js)       D:\Projects\Storefront                     16392 (85M)     https://shop.example.com [^/api]
:5173   LandingPage (Vite)         D:\Projects\LandingPage                    11204 (52M)     https://fast-fox-demo.trycloudflare.com
:8000!  AcmeWeb / backend (FastA…  D:\Projects\AcmeWeb\backend                4968 (38M)      —
:8000!  LegacyAPI / backend (Fas…  D:\Projects\LegacyAPI\backend              6004 (29M)      —
──────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
[CẢNH BÁO XUNG ĐỘT] Port 8000 đang có nhiều tiến trình cùng lắng nghe! Hãy kiểm tra và dừng PID thừa bằng `tm kill 8000 --pid <PID>`.
```

---

## Security Design / Thiết kế Bảo mật

- **Loopback-Only Binding**: The Web Dashboard and REST/SSE API bind strictly to `127.0.0.1:7788` (never exposed to LAN or public interfaces) with `Host` and `Origin` header validation against cross-origin CSRF / DNS rebinding.
- **Windows DPAPI Encryption**: Optional Cloudflare API Tokens are encrypted using Win32 `CryptProtectData` tied to the current Windows user profile before being stored in `~/.tunnel-manager/config.json`.
- **Zero Admin Requirement**: Reads user-space process PEBs and `GetExtendedTcpTable` under standard user privileges.

---

## Project Structure

```text
tunnel-manager/
├── cmd/tm/main.go                  # CLI & background daemon entrypoint
├── internal/
│   ├── winproc/                    # Win32 GetExtendedTcpTable, PEB reader (x64/WOW64), Job Objects, DPAPI
│   ├── project/                    # CWD -> Project root resolver, stack detector, port conflict classifier
│   ├── cloudflare/                 # Live cloudflared metrics inspector, Quick Tunnel runner, Zero Trust API v4
│   ├── supervisor/                 # Saved project process supervisor, workspace scanner & SSE log hub
│   ├── store/                      # Atomic config persistence (~/.tunnel-manager/config.json)
│   ├── server/                     # Local HTTP REST + SSE server & go:embed SPA handler
│   └── cli/                        # Terminal commands & ANSI table formatter
├── web/                            # React 19 + TypeScript + Vite + Tailwind CSS v4 dashboard
└── build.ps1                       # One-step typecheck, frontend bundle & Go single-binary build
```

## License

Released under the [MIT License](./LICENSE).
