# WinCMP v2.1.14

Release date: 2026-12-18

This release syncs PHP 8.2–8.6 security updates, adds quick dependency update access and automatic CA certificate maintenance, unifies native typography, and redesigns the Version Update page.

## What's Changed

### Added
- **Topbar quick access for dependencies**: Added a Dependencies shortcut to the topbar that checks installed components in the background. When updates are available, it switches to "Dependency Updates" with a hover summary list and opens the dependency manager in one click.
- **Automatic CA certificate verification and updates**: Launching PHP now checks and verifies the local CA certificate bundle, updating it automatically when a newer release is available while keeping the existing bundle intact if offline or if a download fails.

### Changed
- **Faster update indicator and redesigned Version Update page**: App startup now displays cached update availability immediately and checks periodically on schedule instead of waiting on every launch. The Version Update page now uses a clean single-card layout matching Settings, showing full release notes right away with an "Update & Restart" action in the header.
- **Unified native Windows typography and refined topbar**: Switched all themes to native Windows fonts with zero external network dependencies for sharper, more consistent text rendering across languages. The topbar version item now shows a persistent icon, a hover tooltip with version details, and an "(Update)" label when a new release is available.

### Removed
- **Duplicate dependency buttons and onboarding bubbles**: Removed duplicate "Dependencies" buttons from Dashboard and Settings now that the topbar provides global access, and removed onboarding guide popovers across pages for a cleaner interface.

### Dependencies
- **Updated PHP 8.2–8.6 security releases**: Synced all five active PHP branches in the built-in dependency catalog to the 2026-12-17 official security builds with verified SHA-256 checksums:
  - PHP 8.2: `8.2.36` -> `8.2.37`
  - PHP 8.3: `8.3.37` -> `8.3.38`
  - PHP 8.4: `8.4.28` -> `8.4.29`
  - PHP 8.5: `8.5.13` -> `8.5.14`
  - PHP 8.6: `8.6.0` -> `8.6.1`

## Getting Started
1. Download `wincmp-v2.1.14-win-x64.zip`.
2. Extract the archive into any folder on your system.
3. Double-click `WinCMP.exe` to launch the control panel.
4. Upgrading from v2.1.13: use the in-app updater, which verifies the downloaded executable against `checksums.txt` with SHA-256 before replacing `WinCMP.exe`.
