# Microsoft Rewards Local Panel

A lightweight, zero-dependency Windows local dashboard, floating desktop widget, and system tray launcher for managing a local `msrewards_ql.js` Microsoft Rewards runner.

> **Release notice**: This repository hosts **compiled release binaries only** (no source code is stored on GitHub).

## Features

- **Minimal Editorial Local Console** (`http://127.0.0.1:18920`, loopback-only, zero external CDNs)
- **Live Overview**: Balance, daily/yesterday delta, streak days, SVG trend line, and 9 interactive task cards
- **Task Detail Drawer**: Real log root-cause diagnostics, timeline links, and one-click task toggles
- **Logs & Archive**: Run history table with date/level/keyword filters and real-time SSE log streaming
- **Configuration & Scheduling**: Toggle `MSR_TASK_*`, rhythm/safety flags, and Windows Scheduled Task intervals (`15 / 30 / 45 / 60 / 120` min)
- **Credentials & CDP Browser**: Masked secret health check, write-only credential updates, in-memory `.har` drag-and-drop `MSR_COOKIE` importer (supports HTTP/2 multi-header cookie merging), and custom Chromium/Edge CDP path/port settings
- **Network Diagnostics**: 5-way exit region check and IPv4 vs IPv6 latency comparison
- **Desktop Floating Widget & Tray Icon**: Always-on-top draggable mini badge showing live points; click to open the console in your default browser

## Download & Usage

1. Download `msrewards-panel.exe` (and optional `SHA256SUMS.txt`) from the [Releases](../../releases) page.
2. Place `msrewards-panel.exe` in `<your-msrewards-dir>\panel\` (where `<your-msrewards-dir>` contains `msrewards_ql.js` and `.env.local`).
3. Verify the checksum:
   ```powershell
   Get-FileHash .\msrewards-panel.exe -Algorithm SHA256
   ```
4. Launch:
   ```powershell
   .\msrewards-panel.exe --open
   ```

### CLI Flags

| Flag | Default | Description |
| --- | --- | --- |
| `--addr` | `127.0.0.1:18920` | Listen address (loopback only) |
| `--dir` | Parent of `panel\` (`D:\msrewards` fallback) | Directory containing `msrewards_ql.js` and `.env.local` |
| `--open` | `false` | Open the console in your default browser on start |
| `--no-widget` | `false` | Run headless without the Win32 floating widget or tray icon |

## Security Notes

- Binds strictly to `127.0.0.1` / `localhost` with `Host` / `Origin` checks and per-session `X-Panel-Token` CSRF protection.
- Never displays raw `MSR_REFRESH_TOKEN` or `MSR_COOKIE` values in the UI, API responses, or SSE log streams.
- Compiled with `-trimpath -ldflags="-H=windowsgui -s -w"`.

## Disclaimer

Automating Microsoft Rewards may violate Microsoft Rewards Terms of Service and can result in account restrictions or point forfeiture. Use at your own risk.
