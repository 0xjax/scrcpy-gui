# scrcpy-gui

Minimal portable Windows desktop companion launcher for [Genymobile/scrcpy](https://github.com/Genymobile/scrcpy) (`win64` releases), written in pure Go 1.27 using [MyGo](https://github.com/egoist/mygo) **Native UI** (GPU-rendered Direct3D 11 on Windows, zero WebView2, zero Node/Bun, zero CGO).

> **Note:** The launcher UI is currently in Simplified Chinese.

## Features

- Native GPU UI (`mygo/ui` + `mygo/style`): hidden Windows 11 Mica titlebar, fast startup, low resident memory, Windows Light/Dark theme sync with crisp SVG icons and search (`Ctrl+K`)
- Per-app independent resizable virtual display windows (`--new-display` + `-x` flex display, auto-clamped to physical monitor work-area bounds on startup to prevent unscaled clipping)
- Screen-off & wireless workflow options (`--keep-active` default-on to prevent sleep/lock over Wi-Fi, 1-click toolbar `-S` toggle, `--turn-screen-off` / `--power-off-on-close`, plus per-app/mirror screen-off launch)
- Multi-device `-s` switching, automatic `adb mdns` discovery/reconnect, wireless pairing & USB-to-TCP/IP (`5555`) dialog, and lightweight wireless heartbeat
- Non-main-screen Device Control Center Popover (`Ctrl+I` for notifications): live battery status, direct Bluetooth / Battery Saver / Auto-Rotate / DND / Brightness slider, volume/media/sleep controls, zero-APK read-only notification snapshots (click any app notification to jump directly into its virtual display), plus main-screen shade fallbacks
- Automatic real Android app icon extraction via embedded `app_process` helper (no APK install, no root), plus drag-and-drop OS file icon replacement
- Built-in upstream `scrcpy` (`win64`) release manager: check GitHub releases, download with streaming progress + SHA-256 verification, switch/rollback across `runtime/<tag>/`, and delete old versions
- Close-to-tray resident mode with native quick-launch tray menu and configurable post-launch behavior (`keep` / `minimize` / `exit`)

## Download & Quick Start

1. Download the portable `ScrcpyApps-win64-<version>.zip` from [GitHub Releases](https://github.com/0xjax/scrcpy-gui/releases) and extract `ScrcpyApps.exe` into an empty folder (or build from source below).
2. Run `ScrcpyApps.exe`. On first launch without a local runtime, click **`安装 scrcpy`** in the bottom-right corner to download and verify an official `scrcpy-win64` release into `runtime/`.
3. Connect your Android device with USB or wireless ADB debugging enabled, then click **`+ 添加`** to browse installed apps and create virtual-display app cards.
4. Optional (Windows Search): open **`设置`** → click **`添加到开始菜单`** (or build with `scripts\build.bat --shortcut`) so `ScrcpyApps` appears in Windows Search while keeping portable files in place.

All launcher state (`data/apps.json`, `data/icons/`) and downloaded runtimes (`runtime/`) stay self-contained alongside `ScrcpyApps.exe`.

## Prerequisites (Build from Source)

- [Go](https://go.dev/dl/) 1.27.5+ (`mygo` CLI pinned in `go.mod` via `go tool mygo`)
- Windows 10/11 (no external runtime or WebView2 required)
- Optional (only to recompile `icon-helper.dex`): JDK + Android SDK (`JAVA_HOME` and `ANDROID_HOME` / `ANDROID_SDK_ROOT`)

## Directory Layout

- `main.go`, `internal/` — Pure Go backend and Native UI (`paths`, `config`, `runtime`, `scrcpy`, `app`, `selftest`)
- `android/IconHelper.java` — Android icon extraction source compiled to `internal/scrcpy/icon-helper.dex`
- `resources/icon.png` — Application & tray icon
- `scripts/build.bat` — Pure-Go build script producing portable root `ScrcpyApps.exe`
- `ScrcpyApps.exe` — Compiled launcher binary (gitignored)
- `data/` — Local `apps.json` and cached `icons/` (gitignored)
- `runtime/` — Downloaded upstream `scrcpy-win64` versions and `active.txt` (gitignored)

## Android Icon Helper (`icon-helper.dex`)

`internal/scrcpy/icon-helper.dex` (~6.8 KB) is committed prebuilt so Go users can build `ScrcpyApps.exe` without installing a JDK or Android SDK. When extracting missing app icons from a connected phone, the launcher temporarily pushes it to `/data/local/tmp/scrcpy-icon-helper.dex`, runs `chmod 444` followed by `app_process / IconHelper <packages>` to render 192×192 PNGs over stdout, and removes the temporary file in a `finally` cleanup step (no APK installation, no root).

To reproduce `internal/scrcpy/icon-helper.dex` from [android/IconHelper.java](android/IconHelper.java), set `JAVA_HOME` and `ANDROID_HOME` (or `ANDROID_SDK_ROOT`) and run `scripts\build.bat`.

## Develop, Build & Verify

```cmd
go tool mygo dev
```

Production build & full checks:

```cmd
go tool mygo vet ./...
go test -v -count=1 ./...
scripts\build.bat --shortcut
ScrcpyApps.exe --self-test
```

Pass `--offline` to `--self-test` (`ScrcpyApps.exe --self-test --offline`) when running in an offline environment without GitHub API access.

## License & Upstream

- This repository is licensed under the [MIT License](LICENSE).
- All mirroring and Android device control is powered by [Genymobile/scrcpy](https://github.com/Genymobile/scrcpy) (**Apache-2.0**). `resources/icon.png` is derived from upstream `scrcpy` (Apache-2.0). Upstream binaries are not bundled in this repository and are downloaded separately into `runtime/`.
