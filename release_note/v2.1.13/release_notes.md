# WinCMP v2.1.13

Release date: 2026-12-12

This release rebuilds WinCMP with Go 1.27.5 to include upstream security fixes and updates the bundled runtime and tool catalog.

## What's Changed

### Security
- **Rebuilt with Go 1.27.5**: Compiles WinCMP with Go 1.27.5 to resolve six standard library vulnerabilities, including an HTTPS proxy connection-pooling leak (`CVE-2026-97053`) and multiple Denial-of-Service issues in HTTP request, hostname, and JSON parsing (`CVE-2026-97044`, `CVE-2026-97047`, `CVE-2026-97048`, `CVE-2026-97049`, `CVE-2026-97050`). This keeps the built-in updater, dependency downloads, and configuration parsing protected.

### Dependencies
- **Updated bundled dependency catalog**: Refreshed versions and SHA-256 checksums for the built-in dependency manager:
  - Node.js: `24.22.3` -> `24.24.0` (Security release)
  - Composer: `2.11.2` -> `2.11.4`
  - Mailpit: `1.34.0` -> `1.35.0`
  - HeidiSQL: `12.22` -> `12.23`
  - CA Certificates (`cacert`): `2026-11-05` -> `2026-12-03`

## Getting Started
1. Download `wincmp-v2.1.13-win-x64.zip`.
2. Extract the archive into any folder on your system.
3. Double-click `WinCMP.exe` to launch the control panel.
4. Upgrading from v2.1.12: use the in-app updater, which verifies the downloaded executable against `checksums.txt` with SHA-256 before replacing `WinCMP.exe`.
