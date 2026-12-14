# scrcpy-gui

- Companion Windows desktop launcher for upstream `Genymobile/scrcpy` (`win64` releases), built in pure Go 1.27 using `github.com/egoist/mygo` Native UI (`ui` / `style`, Direct3D 11 GPU rendering, zero CGO / zero WebView2 / zero Node or Bun); never fork or commit upstream `scrcpy` binaries.
- Layout: `main.go` + `internal/{paths,config,runtime,scrcpy,app,selftest}`, `android/IconHelper.java` + embedded `internal/scrcpy/icon-helper.dex`, `resources/icon.png` (app & tray icon), `scripts/build.bat` (pure ASCII), `mygo.json` (with `linux.webview: false`), and gitignored `data/`, `runtime/`, `build/`, `.mygo/`, root `ScrcpyApps.exe`.
- Follow MyGo Native UI 1.0 rules strictly (`go tool mygo vet ./...` and `ui.Tester` `Untracked()` / `OwnedWrites()` / `DisposedMemos()`):
  - Views run once; never read signals (`Get`) or `c.Theme()` / `c.Preferences()` / `c.Size()` outside bindings/effects/memos/handlers.
  - Never write signals inside a view body, `Effect`, `Memo`, or style binding; write only in handlers, `Watch` apply, or `c.Post(...)`.
  - Never nest reactive attributes inside `s.Hover`, `s.Pressed`, `s.When`, `s.Enter`, or `s.Exit`.
- `android/IconHelper.java` runs via `adb shell app_process` (`d8 --min-api 24` -> embedded `internal/scrcpy/icon-helper.dex`): use only public `android.jar` symbols (literal UID `2000`, never `Process.SHELL_UID`), keep `System.exit(0)` at end of `main()`, `chmod 444` before execution, and `rm -f` remote dex in `finally`.
- Dev: `go tool mygo dev`. Build: stop running `ScrcpyApps.exe` first, then run `scripts\build.bat`.
- Verify: `go tool mygo vet ./...`, `go test -v -count=1 ./...`, and `.\ScrcpyApps.exe --self-test` must all exit `0` with `0` failures.
- Make only requested changes, match existing idioms, and keep UI copy concise (decision constraints, outcome/cause, actionable recovery; no raw technical errors or label repetition).
- Real-device ADB boundary: only read-only queries, temporary `icon-helper.dex` push/run/`rm -f`, and `scrcpy` launch; if `adb devices` is empty, check `adb mdns services` before treating the phone as offline; never run `uninstall`, `pm clear`, `reboot`, `fastboot`, or system mutations.
- Never read or expose `.env`, `.env.*`, credentials, private keys, tokens, or secret command arguments; never modify or overwrite user data in `data/apps.json` or `data/icons/` unless explicitly requested.
- Commit messages use English Conventional Commits; git commit, push, merge, rebase, reset, history rewrites, and destructive deletions require explicit user approval.
