# WinCMP v2.2.0

Release date: 2026-12-22

This major architecture release upgrades WinCMP's desktop foundation to Wails v3, streamlining core components while preserving the same lightweight portable single-executable experience and workflow.

## What's Changed

### Changed
- **Upgraded desktop application foundation to Wails v3**: Migrated the WinCMP control panel to the new Wails v3 desktop runtime while keeping the familiar portable `WinCMP.exe` single-file experience, ensuring long-term maintainability and smoother future updates.
- **Streamlined internal components and refined high-DPI support**: Removed legacy runtime dependencies and refreshed Windows application metadata and Per-Monitor DPI settings for crisp rendering across high-resolution displays.

### Security
- **Updated underlying packages for clean vulnerability checks**: Upgraded backend framework and cryptographic dependencies so official releases pass up-to-date security vulnerability scans with zero known issues.

## Getting Started
1. Download `wincmp-v2.2.0-win-x64.zip`.
2. Extract the archive into any folder on your system.
3. Double-click `WinCMP.exe` to launch the control panel.
4. Upgrading from v2.1.15: use the in-app updater, which verifies the downloaded executable against `checksums.txt` with SHA-256 before replacing `WinCMP.exe`.
