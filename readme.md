# WinCMP

![Go Version](https://img.shields.io/badge/Go-1.27.5+-00ADD8?style=for-the-badge&logo=go)
![Wails Version](https://img.shields.io/badge/Wails-v3.1.0-red?style=for-the-badge&logo=wails)
![React Version](https://img.shields.io/badge/React-v18-blue?style=for-the-badge&logo=react)
![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11-0078D6?style=for-the-badge&logo=windows)
![License](https://img.shields.io/badge/License-MIT-green.svg?style=for-the-badge)

**WinCMP** is a portable local development control panel for Windows.
The name stands for **Win**dows + **C**addy + **M**ariaDB + **P**HP.

Inspired by XAMPP and Laragon, but lighter: no installer, no system PATH pollution, and core services run without admin rights (Hosts sync is optional and needs UAC). Built with Go + Wails v3 and a React 18 UI.

**Download:** [GitHub Releases](https://github.com/wukh1124/wincmp/releases/latest)

---

## Preview

![WinCMP Dashboard](screenshot/sketch/dashboard.png)

---

## Features

- **Lightweight single EXE** — Go + Wails, uses native WebView2 (not Electron). Idle UI memory is roughly 150–250MB.
- **Portable** — migrate with `conf/wincmp.json` + `/bin` only.
- **No admin for core services** — Caddy, PHP-CGI, MariaDB, Mailpit, Redis run in user space. *(Hosts sync and some dependency downloads may prompt UAC.)*
- **Modern UI** — dark / light themes, live service status, project terminal drawer.
- **PHP multi-process** — Caddy upstream load balancing; default 3 FastCGI processes per version (adjustable in Dashboard). Ports follow `3<major><minor><index>`.
- **Project presets** — auto-detect Laravel, Next.js, Nuxt, Astro, Vite, Django/FastAPI/Flask, PocketBase, Go API, etc.
- **Runtimes** — Node.js, Bun, Python, Go, Custom; Background or Terminal launch modes.
- **Built-in terminal** — ConPTY + xterm.js drawer (PowerShell / CMD / Git Bash / WSL) with TAB completion.
- **Dependency downloader** — fetch Caddy, PHP, MariaDB, Mailpit, Redis, Node.js, Bun, Composer, HeidiSQL into `/bin`.
- **DB tools** — built-in DB Explorer; open the same connection in HeidiSQL.
- **Env isolation** — injects `PATH` per subprocess instead of rewriting system variables.
- **Hot reload** — project settings write to `conf/sites/` and reload Caddy without restarting the panel.

---

## Layout

```text
wincmp/
├── main.go / app.go / bridge.go
├── downloader_bridge.go
├── conf/
│   ├── wincmp.json          # main config (projects + global)
│   ├── Caddyfile
│   ├── my.ini
│   ├── dependencies.json    # downloader catalog
│   ├── snippets/  sites/  ssl/
├── bin/                     # service binaries (yours or downloaded)
│   ├── caddy/  mariadb/  php/
│   ├── mailpit/  redis/
│   ├── node/  bun/  composer/  heidisql/
├── data/mariadb/
├── logs/
├── www/
├── internal/                # config, scanner, process, detect, preset, hosts, ...
└── frontend/                # React + TypeScript
```

Config path used by the app: **`conf/wincmp.json`**.

---

## Architecture notes

**PHP ports** — `3<major><minor><sequence>`:
PHP 7.3 → `37300+`; PHP 8.2 → `38200+`; PHP 8.5 → `38500+`. Default process count is 3 per version.

**Config apply** — UI updates `conf/wincmp.json` → rewrite `conf/sites/{project}.caddy` → `caddy reload`.

**PATH isolation** — binary dirs are prepended to the child process env only; system PATH is left untouched.

---

## Development

### Prerequisites

- Go 1.27.5+ (the minimum declared in `go.mod`; older releases ship unpatched stdlib CVEs)
- [Wails v3.1.0](https://v3.wails.io/) (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`; run `task doctor` to check; Windows builds require no CGO/MinGW)
- Node.js 22+

### Commands

#### 0. Task shortcuts (Taskfile)

Install [go-task](https://taskfile.dev/) once, then use the unified entry points (build tasks also repair the exe integrity level):

```bash
go install github.com/go-task/task/v3/cmd/task@latest
task --list      # list every task
task doctor      # check Go / Wails / WebView2 versions
task run-build   # release build: bindings + frontend + .syso + Go (CGO_ENABLED=0), reads VERSION
task build-frontend  # frontend only: tsc + vite build -> frontend/dist
task build-backend   # Go only, reuses existing frontend/dist
task build-server    # headless Wails v3 server build (for automated screenshots)
task run-dev     # development mode (wails3 dev)
task capture     # automated screenshots (16 shots across dark/sketch themes)
task check       # frontend type check + Go vet/tests + release script tests
task test        # Go unit tests only (go test ./...)
task clean       # remove build artifacts
task run-zip     # package source-only 7z archive
task release     # automated release build & packaging (zip, exe, checksums)
```

#### 1. Build & Run

```bash
# Start local development with hot reload
task run-dev
# Or directly:
wails3 dev -config build/config.yml

# Build release executable (reads VERSION, embeds icon/manifest/version, CGO_ENABLED=0)
go mod tidy
cd frontend && npm install && cd ..
task run-build
# Or directly with Node.js:
node scripts/build-wails.js

# Automated release packaging (creates zip, standalone exe & checksums.txt in ../wincmp-release-only/)
task release
# Or run directly with Node.js:
node scripts/release.js
```

#### 2. Screenshots (Headless Playwright)

```bash
# Capture screenshots with auto backup of previous version (auto-starts Wails v3 read-only server)
task capture
# Or directly:
node scripts/capture.js

# Capture screenshots and automatically sync to website folder
node scripts/capture.js --sync-website
```

#### 3. Website Local Preview & Sync

```bash
# Sync icon, screenshots, and generate website/release.json for local website testing
node scripts/sync-website.js

# Or generate website/release.json only (automatically run in CI)
node scripts/generate-release-json.js
```

End-user install docs live in [`packaging/wincmp/readme.md`](packaging/wincmp/readme.md).

---

## Roadmap

### Done

- Wails + React UI, multi-tab logs, system tray, resume last services
- MariaDB scan, DB Explorer + HeidiSQL, hosts sync with backup
- PHP multi-process balancing, runtime multi-env, framework presets
- Project terminal (ConPTY + xterm.js), Mailpit, Redis + PHP Redis ext
- Dependency downloader (Caddy/PHP/MariaDB/Node/Bun/Composer/HeidiSQL/Mailpit/Redis)
- PHP OPcache auto-tuning, project drag-and-drop order

### Planned

- PHP process watchdog / auto-recovery

---

## Credits

- [Go](https://go.dev/), [Wails v3](https://v3.wails.io/), [React 18](https://react.dev/)
- [Windows ConPTY](https://learn.microsoft.com/windows/console/pseudoconsole), [xterm.js](https://xtermjs.org/)
- Managed stacks: Caddy, MariaDB, PHP, Mailpit, Redis
- Theme inspiration: [Open Design](https://github.com/nexu-io/open-design)

## License & Trademark Disclaimer

- **Core Application**: [MIT License](LICENSE)
- **Third-Party Notices**: See [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) for licenses and notices of integrated and managed components.
- **Trademarks**: WinCMP is an independent open-source project. All product names, logos, and brands (such as Caddy, MariaDB, Redis, PHP, Node.js, Composer, HeidiSQL, Mailpit) are property of their respective owners. WinCMP is not affiliated with, endorsed by, or sponsored by them.

