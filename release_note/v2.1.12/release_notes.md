# WinCMP v2.1.12

Release date: 2026-12-02

This release introduces composite Laravel WebSocket and Laravel Vite project types, improves page-switching responsiveness for Version Update and Resource Monitor, and adds quick links to the documentation.

## What's Changed

### Added
- **Laravel WebSocket Project Type**: Added a `Laravel WebSocket` preset that serves regular Laravel web requests alongside real-time WebSocket connections in a single project, with support for running the WebSocket server using bundled or system PHP.
- **Laravel Vite (React/Vue) Project Type**: Added a `Laravel Vite (React/Vue)` preset that combines Laravel PHP serving with the Vite dev server, automatically enabling frontend hot module replacement alongside backend routing.
- **Quick Documentation Links**: Added a "Docs" button in the top navigation bar and a "Quick Start Guide" link in the Projects empty state for faster access to documentation.

### Changed
- **Redesigned Version Update Page & Persistent Progress**: Consolidated the update status banner into the main card with a new "View on GitHub" button, sped up update checks, and preserved download progress and check results when switching tabs.
- **Instant Resource Monitor Switching**: Switching to the Resource Monitor tab now displays the latest cached snapshot immediately without a full-page loading spinner, while background refreshes stay silent unless "Refresh" is clicked manually.
- **Domain Alias Button Polish**: Refined the appearance and alignment of the "Add Domain Alias" and "Remove" buttons when editing a project.

## Getting Started
1. Download `wincmp-v2.1.12-win-x64.zip`.
2. Extract the archive into any folder on your system.
3. Double-click `WinCMP.exe` to launch the control panel.
4. Upgrading from v2.1.11 (or earlier): use the built-in updater for a smooth restart while keeping your previously active services.
