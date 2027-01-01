# WinCMP v2.2.1

Release date: 2027-01-02

This release introduces the new built-in **PHP CLI Manager** with one-click IDE and terminal integration, refines modal styling across themes, updates bundled dependencies, and fixes PHP 8.5 OPcache warnings, Windows port checks, and Python UTF-8 log output.

## What's Changed

### Added
- **PHP CLI Manager with One-Click IDE & Terminal Integration**: Added a dedicated PHP CLI manager to pick your default terminal PHP version, create custom branch aliases, and integrate with VS Code, Cursor, Windsurf, Antigravity, custom portable editors, PowerShell, Windows Terminal (CMD), Git Bash, and User PATH. Existing configs are automatically backed up before changes, with easy unlinking and automatic background sync.
- **Quick Default PHP CLI Switching from Dashboard**: Added active PHP CLI status indicators and quick version switching directly on Dashboard PHP cards and Settings, along with a one-click option to disable managed CLI overrides anytime.

### Changed
- **Refined Multi-Theme Modals and Settings Layout**: Improved modal contrast and border clarity with opaque surfaces across dark and sketch themes, and reorganized the CLI manager and Settings layouts with category filters, compact paths, and clearer tooltips.

### Fixed
- **Fixed OPcache Startup Warnings on PHP 8.5+**: Automatically skips redundant OPcache loading when OPcache is built into the selected PHP version, eliminating startup and Composer warning messages.
- **Improved Windows Port Conflict Detection & Python UTF-8 Logging**: Enhanced port availability checks to accurately detect Windows reserved ports and access restrictions, and enforced UTF-8 output for Python runtimes to prevent garbled non-ASCII logs.

### Dependencies
- **Updated Bundled Dependencies**: Upgraded Mailpit to 1.35.1 and PHP 8.2–8.5 Redis extensions (`php_redis`) to 6.4.0.

## Getting Started
1. Download `wincmp-v2.2.1-win-x64.zip`.
2. Extract the archive into any folder on your system.
3. Double-click `WinCMP.exe` to launch the control panel.
4. Upgrading from v2.2.0: use the in-app updater, which verifies the downloaded executable against `checksums.txt` with SHA-256 before replacing `WinCMP.exe`.
