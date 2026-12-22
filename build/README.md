# Build Directory

The build directory houses Wails v3 build configuration, Windows resources, and local development output.

Structure:

* `config.yml` - Wails v3 development mode configuration (`wails3 dev -config build/config.yml`).
* `bin/` - Compiled executables (`WinCMP.exe`, `WinCMP-dev.exe`; gitignored).
* `dev/` - Isolated runtime data directory during local development (gitignored).
* `windows/` - Windows icon, version info template, and PerMonitorV2 manifest template.
* `darwin/` - Reserved macOS plist assets.

## Windows Assets (`build/windows/`)

`scripts/build-wails.js` dynamically expands `{{VERSION}}` from root `VERSION` into temporary copies of these templates and invokes `wails3 generate syso` before `go build`:

- `icon.ico` - Application icon embedded into `WinCMP.exe`.
- `info.json` - Windows `FileVersionInfo` template (locale `0409`).
- `wails.exe.manifest` - Application manifest declaring Common-Controls v6 and `permonitorv2` DPI awareness.
