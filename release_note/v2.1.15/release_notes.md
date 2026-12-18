# WinCMP v2.1.15

Release date: 2026-12-18

This release strengthens dependency upgrades with automatic service restarts and lingering process recovery, expands stale version cleanup reminders across all core dependencies, and adds a recent releases selector to the Version Update page.

## What's Changed

### Added
- **Automatic service restart during dependency updates**: Updating a running core service (MariaDB, Caddy, Mailpit, Redis, or PHP) from the Dependency Manager now waits until the new package is downloaded and verified, then gracefully stops the old version, installs the update, and restarts the service automatically without interrupting your environment if a download fails.
- **Stale version cleanup across all dependencies**: Expanded old version detection and one-click cleanup beyond PHP to cover MariaDB, Caddy, Mailpit, Redis, Composer, HeidiSQL, and Node.js. Separate major lines remain side by side (such as Composer 1.x and 2.x or multiple Node.js LTS versions), and interactive tools are checked before removal to avoid interrupting active windows.
- **Recent release notes selector**: Added a version selector on the Version Update page so you can browse release notes from the 5 most recent stable versions and jump directly to each version's GitHub Release page.

### Changed
- **Unified page header spacing and cleaner release notes display**: Aligned header-to-content spacing across Resource Monitor, Settings, and Version Update for a more consistent layout, and removed the duplicated title line at the top of GitHub Release notes.

### Fixed
- **Prevented startup failures caused by lingering old service processes**: Improved shutdown waiting for MariaDB and added automatic detection and cleanup of leftover background processes from older versions before starting core services, resolving file-lock and port-conflict errors after upgrading services like MariaDB.

## Getting Started
1. Download `wincmp-v2.1.15-win-x64.zip`.
2. Extract the archive into any folder on your system.
3. Double-click `WinCMP.exe` to launch the control panel.
4. Upgrading from v2.1.14: use the in-app updater, which verifies the downloaded executable against `checksums.txt` with SHA-256 before replacing `WinCMP.exe`.
