# Plan: a local proxy that adds the OIDC token

This is a brief for an agent implementing the feature in this repository. Read `AGENTS.md`
first; its rules (dependencies, linting, reproducible builds, documentation layout) apply
to everything below. Delete this file in the last pull request.

## Why

`agw-token` prints an ID token, and a harness that can run a command per credential
(Claude Code, Claude Desktop, Codex) sends it to the gateway. Some harnesses only accept a
static API key and a base URL:

- GitHub Copilot chat and agent mode in VS Code (`chatLanguageModels.json`, vendor
  `customendpoint`) and in Visual Studio 18.12 (Custom Endpoint provider).
- Gemini CLI. Checked in its source on 10 December 2026 (0.75.0 nightly): no helper
  command, the credential is read once at start, and the two upstream requests for a
  helper (issues 28325 and 26989 in `google-gemini/gemini-cli`) are closed as not planned.

An ID token lasts about an hour, so a pasted token is not usable. The fix is a process on
the user's machine that listens on loopback, accepts the harness's requests, replaces the
credential with a fresh ID token and forwards to the gateway. The user wants it to run in
the background, start at login, show a tray icon, and open the browser when sign-in is
needed.

## What to build

1. `internal/proxy`: the reverse proxy and its sign-in behaviour. No OS-specific code.
2. `agw-token proxy`: a foreground subcommand that runs it in a terminal. This is the
   headless form, and the one tests drive.
3. `agw-token proxy --tray`: the same subcommand with a tray icon on Windows, macOS and
   Linux. On Windows only, the same code is also built as a GUI program,
   `agw-tokenw.exe`, for the startup entry.
4. `agw-token proxy install` and `uninstall`: per-user start at login on all three systems.
5. Build, release and installer changes for `agw-tokenw.exe`.
6. Documentation, the setup generator and the compliance text.

Out of scope: any change to how tokens are obtained or stored, TLS on the local listener,
and serving several gateways from one process.

## Decisions already taken

These are the defaults to implement. The ones marked "owner" are the repository owner's
to change; ask before departing from them.

| Topic | Decision |
|---|---|
| Dependencies | Standard library and `golang.org/x/...`, as `AGENTS.md` requires, with one exception the owner has approved: `github.com/godbus/dbus/v5` for the Linux tray. Update the Dependencies section of `AGENTS.md` to name that exception and its scope. No general tray library. |
| Linux tray | A StatusNotifierItem over D-Bus, written against godbus, which is pure Go, so Linux builds stay cgo-free and reproducible. Only the Linux tray file may import it. |
| Windows GUI build | Decided by the owner: Windows ships two builds of the same code, `agw-token.exe` (console, unchanged) and `agw-tokenw.exe` (GUI subsystem, `-H windowsgui`), as `python.exe` and `pythonw.exe` do. A console program started at login always gets a console window, and hidden-launch tricks such as `conhost.exe --headless` are undocumented and may trip endpoint protection; do not use them. macOS and Linux have one binary. |
| Local key | The proxy requires a random per-user secret from the harness, sent in the API key field. It never leaves the machine and is worthless elsewhere, but it stops other users on a shared machine from sending requests as the signed-in person. (owner) |
| Port | Fixed, default `127.0.0.1:18484`, configurable. No port search: harness configs need a stable URL. Confirm the default does not clash with a well-known service before settling on it. (owner) |
| Autostart | Opt-in per user through `agw-token proxy install`. The installers leave it off; an MSI property turns it on machine-wide for MDM (phase 4). (owner) |

## Existing code to reuse

- `internal/tokens`: `Manager.Token(ctx, forceLogin)` returns a stored, refreshed or newly
  signed-in entry, under a per-configuration file lock. `Manager.Stored()` and
  `Manager.Logout(ctx)` cover the tray's status and sign-out. `Manager.OpenBrowser` and
  `Manager.Stderr` are the hooks for the pop-up policy and the log.
- `internal/config`: `Load(Sources)` and `Keys`. Every entry in `Keys` becomes a flag, an
  `AGW_*` variable and a profile field automatically (see `cmd/agw-token/main.go`).
  `Config.Key()` is the token cache key; the new settings must not be added to it, or
  the proxy and the CLI would stop sharing a sign-in.
- `internal/config.CheckIssuerURL`: the "https, or http on loopback" rule. Apply the same
  rule to the gateway URL.
- `internal/oidctest`: the fake provider. `SetTokenTTL`, `FailNextRefresh` and
  `RevokeRefreshTokens` make the refresh and re-login paths testable.
- `internal/store`, `internal/lock`, `internal/browser`: the pattern for per-OS files,
  including a cgo file on macOS with a `nocgo` stub (`keychain_darwin.go`,
  `keychain_nocgo_darwin.go`).
- `test/integration`: builds the binary and plays the browser by following the
  `Open this URL:` line. Extend it for the proxy.

## Phase 0: check the assumptions (no code merged)

Stop and report if any of these fail, because they change the design.

1. With a real or local agentgateway and a Gemini model on Vertex, confirm with `curl` and
   `agw-token` which routes answer for Gemini: `/v1/chat/completions`, `/v1/messages` and
   the native `generateContent` paths. Note the agentgateway version; the docs pin v1.8.0.
2. Confirm each harness accepts `http://127.0.0.1:<port>` as a base URL and note which
   header carries the key:
   - VS Code custom endpoint: `Authorization: Bearer` for chat completions and responses,
     `x-api-key` for messages, per the VS Code model-provider docs.
   - Visual Studio Custom Endpoint: not documented; observe it.
   - Gemini CLI with `GOOGLE_GEMINI_BASE_URL` and `GEMINI_API_KEY`: gateway mode, expected
     `x-goog-api-key`; `http` is allowed for `127.0.0.1`.
3. Note each harness's request timeout, which bounds how long a request may wait for a
   sign-in.

A throwaway proxy of twenty lines is enough for this phase.

## Phase 1: `internal/proxy` and `agw-token proxy`

### Settings

Add to `config.Keys`, with flag help, validation and docs:

- `gateway`: the upstream base URL. Required for the proxy, ignored by other commands.
- `proxy-listen`: `host:port`, loopback hosts only, default `127.0.0.1:18484`.
- `proxy-login-wait`: how long a request waits for a sign-in before failing, default 60s.
- `proxy-login-cooldown`: minimum time between automatic browser pop-ups, default 10m.

### Request handling

Use `net/http/httputil.ReverseProxy` with `Rewrite`.

- Forward method, path, query and body unchanged to `gateway`, joining paths, and set the
  upstream `Host`. This keeps the proxy independent of the API format.
- Remove the client's credential wherever it may be: `Authorization`, `x-api-key`,
  `api-key`, `x-goog-api-key` and a `key` query parameter. Then set
  `Authorization: Bearer <ID token>`.
- Do not add `X-Forwarded-*` headers.
- Stream responses unbuffered (`FlushInterval: -1`) so server-sent events arrive as sent.
  Put no overall timeout on a response; do bound the wait for response headers.
- Honour `HTTPS_PROXY` and the system roots, as the default transport does.
- Pass upstream errors through unchanged, including 401 and 403. Do not start a sign-in
  because the gateway refused a token: that is usually a roster or policy decision.
- Reserve one local path, `/.agw/status`, which returns a small JSON status without the
  token or the local key. The tray, the single-instance check and tests use it.

### Who may call it

- Bind loopback only.
- Reject a request whose `Host` is not the listen address or `localhost` with the same
  port (DNS rebinding).
- Reject a request that carries an `Origin` header or `Sec-Fetch-Site: cross-site`
  (a web page calling the proxy). Answer `OPTIONS` preflights with a refusal.
- Require the local key, compared in constant time, in any of the credential locations
  listed above. Generate it on first use with `crypto/rand` and keep it in the state
  directory with owner-only permissions, following `internal/store/file.go`.
  `agw-token proxy key` prints it for pasting into a harness config.

### Tokens and sign-in

- Keep the current entry in memory for a short time (about 30 seconds) and otherwise call
  `Manager.Token`. The short time lets a `agw-token logout` in a terminal take effect
  without a store read on every request.
- Make sign-in single-flight across concurrent requests, and run it on the proxy's own
  context so a harness cancelling its request does not cancel the sign-in.
- When a sign-in is needed: open the browser once, hold waiting requests up to
  `proxy-login-wait`, then answer 401 with a JSON body saying that sign-in is required
  and a browser window was opened. Let the sign-in continue; the next request succeeds.
- After a sign-in fails or times out, do not open the browser again automatically until
  `proxy-login-cooldown` has passed. Requests in that window get the 401 at once. An
  explicit sign-in (tray menu, `agw-token login`) is always allowed. Implement this by
  wrapping `Manager.OpenBrowser`.
- Expose the state (signed in as whom, sign-in in progress, sign-in required, port in
  use, last upstream error) through a small interface that both `/.agw/status` and the
  tray read.

### Logging

One size-capped log file in the state directory. Log method, path, status and duration.
Never log headers, bodies, tokens or the local key. Send `Manager.Stderr` output there.

### Tests

Unit tests with `httptest` as the upstream and `oidctest` as the provider:

- the credential is replaced in each header and the `key` parameter is removed;
- a missing or wrong local key, a foreign `Host` and a request with `Origin` are refused;
- a streamed response arrives chunk by chunk, not at the end;
- twenty concurrent requests with no stored token cause one sign-in;
- a request that outlasts `proxy-login-wait` gets 401 and a later one succeeds;
- the cooldown suppresses a second automatic pop-up and an explicit sign-in bypasses it;
- a short token lifetime rolls over to a refreshed token without a failed request;
- an upstream 401 is passed through and starts no sign-in.

Add one integration test that runs `agw-token proxy` as a subprocess against the fake
provider and a fake upstream.

## Phase 2: try it with the real harnesses

Run `agw-token proxy` from a terminal and use it with Copilot in VS Code, Copilot in
Visual Studio and Gemini CLI against the owner's gateway. Report what worked before
starting the tray. This is the point to stop if the harnesses misbehave.

## Phase 3: tray mode and start at login

### `agw-token proxy --tray` and `internal/tray`

The tray code is linked into `agw-token` on every system. It must cost nothing when
`--tray` is not given: no window, no bus connection, no Cocoa start-up. Measure that
`agw-token` with a valid stored token is as fast as before, since harnesses call it often.

On Windows the startup entry runs `agw-tokenw.exe proxy --tray`. `agw-tokenw.exe` is
`cmd/agw-token` built a second time with `-H windowsgui`; there is no separate source.
It has no console, so anything it would print goes to the log file. Given a command
other than `proxy`, it does the same as `agw-token.exe`; do not add special cases.
`agw-token.exe proxy --tray` also works from a terminal and keeps that terminal's
console, which is useful for debugging.

Keep the tray a thin layer: it receives state changes and emits menu actions. All logic
stays in `internal/proxy`.

Menu: a status line, "Sign in", "Sign out", "Open log", "Quit". The icon has three
states: signed in, sign-in required, error.

Per-OS files:

- `tray_windows.go`: `Shell_NotifyIconW` through `golang.org/x/sys/windows`, no cgo, so
  the build stays reproducible. Points that are easy to get wrong:
  - run the window and message loop on one locked OS thread;
  - use a hidden top-level window, not a message-only one, so it receives
    `TaskbarCreated` and can add the icon again after Explorer restarts;
  - call `SetForegroundWindow` before `TrackPopupMenu`, or the menu does not close;
  - embed the `.ico` with `go:embed` and create it at run time, so no resource compiler
    or `.syso` file enters the build.
- `tray_darwin.go`: cgo and Objective-C with `NSStatusItem`, plus a `nocgo` stub as the
  Keychain code has. Run `NSApplication` on the main thread (`runtime.LockOSThread` in
  `init`), set the activation policy to accessory so no Dock icon appears, and use a
  template image so the icon follows light and dark menu bars. The binary is not in an
  app bundle; do not rely on user notifications, which need one.
- `tray_linux.go`: a StatusNotifierItem (`org.kde.StatusNotifierItem`) with its menu
  served as `com.canonical.dbusmenu`, over the session bus with godbus. Points that are
  easy to get wrong:
  - register with `org.kde.StatusNotifierWatcher`, and register again when the watcher's
    name owner changes (the panel restarted);
  - when there is no watcher, as on stock GNOME without the AppIndicator extension, or no
    session bus, run headless and say so in the log; this is not an error;
  - supply the icon as `IconPixmap` data from an embedded image, so no icon file has to
    be installed into a theme directory;
  - the menu protocol needs `GetLayout`, `GetGroupProperties`, `Event` and
    `AboutToShow`, and a `LayoutUpdated` signal when the status line changes.
- `tray_other.go`: reports that no tray is available, and the proxy runs headless.

A second instance must exit quietly when `/.agw/status` on the configured port answers as
this program. If `gateway` is not configured, exit with status 0 and show nothing.

### `agw-token proxy install` and `uninstall`

Per user, no administrator rights. `install` copies every flag it was given into the
startup entry's command line, for example `agw-token proxy install --profile work
--proxy-listen 127.0.0.1:19000` starts `agw-token proxy --tray --profile work
--proxy-listen 127.0.0.1:19000` at login. Settings that were not given as flags are not
copied; the proxy reads them from the environment and `agw-token.json` at each start, so
a later change to the profile takes effect at the next login. Do not copy values from
the environment `install` ran in. `install` prints the entry it wrote and the URL the
proxy will listen on.

| System | Mechanism |
|---|---|
| macOS | A LaunchAgent in `~/Library/LaunchAgents`, loaded with `launchctl bootstrap gui/<uid>`: run at load, restart only on a failed exit, Aqua sessions only. |
| Windows | A value under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` that runs `agw-tokenw.exe proxy --tray`, found next to the running `agw-token.exe`. Fail with a clear message if it is missing. |
| Linux | An XDG autostart `.desktop` file in `~/.config/autostart`, which runs inside the graphical session so `xdg-open` has a display. |

`install` also starts the proxy now; `uninstall` stops it and removes the entry.

`install` starts the proxy now by launching the same command the entry holds.

### Testing

The tray cannot run in CI. Write a manual checklist in `DEVELOPMENT.md` and run it on
each system: start at login, sleep and resume, Explorer restart on Windows, port already
taken, sign-in from the menu, sign-in triggered by a request, quit and reinstall. On
Linux cover KDE, GNOME with the AppIndicator extension, and GNOME without it.

## Phase 4: build, release and installers

Read these before changing them: `scripts/build.sh`, `scripts/release-lib.sh`,
`scripts/build-pkg.sh`, `scripts/build-msi.sh`, `scripts/release-sign.sh`,
`scripts/release-upload.sh`, `cmd/verify-build`, `.github/workflows/build.yaml` and
`packaging/`.

- `scripts/build.sh` stays the only place build flags live. For Windows it also builds
  `agw-tokenw` from `./cmd/agw-token` with `-H windowsgui` added to the ldflags, once,
  without provider variants. The macOS build gains the Cocoa framework through cgo. Linux and Windows
  must still pass the `reproducible` CI job.
- Extend the naming helpers in `release-lib.sh` for the extra Windows file rather than
  hard-coding its name in each script. Add it to the Windows archives, `SHA256SUMS`,
  Authenticode signing, the CI smoke tests and `verify-build`, and check it in the
  `reproducible` job.
- Add a CI smoke test that `agw-token proxy` starts and answers on `/.agw/status`.
- `scripts/linting.sh` already vets and lints with `GOOS=windows`, `GOOS=linux` and
  `GOOS=darwin CGO_ENABLED=0`. The new per-OS files must pass all of them.
- Installers: add `agw-tokenw.exe` to the MSI as its own component. The `.pkg` file
  list does not change. Never change the `UpgradeCode`
  in `packaging/windows/agw-token.wxs` or the package identifier in
  `packaging/macos/distribution.xml`. The MSI is built with `wixl`, which ignores some
  WiX attributes (see the comment in `build-msi.sh`); verify whatever is added by
  inspecting the built MSI.
- The installers do not turn on start at login by default. The MSI and the `.pkg` are
  per machine and cannot write one user's choice; that is what `agw-token proxy install`
  is for.
- For MDM, add an opt-in machine-wide switch: an MSI public property, for example
  `msiexec /i ... AGW_PROXY_AUTOSTART=1`, that adds a Run value under `HKLM` running `agw-tokenw.exe proxy --tray`, so the proxy
  starts for every user of the machine. Check that `wixl` honours a component condition
  on a property by inspecting the built MSI; if it does not, document a registry value
  the MDM sets itself. The macOS equivalent is a LaunchAgent in `/Library/LaunchAgents`
  shipped by the MDM, documented in `docs/mdm.md`, since a `.pkg` has no install-time
  options. With the "exit quietly when no gateway is configured" rule, a machine-wide
  entry stays invisible to people who do not use the proxy.

## Phase 5: documentation

Follow the layout in `AGENTS.md`.

- `docs/proxy.md`: what the proxy is, settings, the local key, start at login, the tray,
  troubleshooting.
- `docs/copilot.md` and `docs/gemini-cli.md`: one file per harness, with the exact config
  verified in phase 2. State plainly what does not go through the gateway: Copilot's
  inline completions and embeddings still go to GitHub.
- `docs/configuration.md`: the new settings and commands. `docs/other-harnesses.md` and
  `README.md`: link the new pages.
- `docs/mdm.md`: deploying the autostart entry and the settings.
- `docs/index.html` and `scripts/check-generator.mjs`: generate the new harness configs.
  Keep the generators in the `AGW` object free of DOM access.
- `COMPLIANCE.md`: the proxy is a new component on the employee's machine. Describe what
  it holds (the token in memory, the local key on disk) and what it does not (no request
  or response content is stored). Recheck the dated facts in that file when editing it.
- `DEVELOPMENT.md`: building the tray binary, the manual checklist, release changes.

## Done means

- `scripts/linting.sh` passes on macOS, and CI passes including `reproducible`.
- The phase 1 tests exist and pass, including under `-race`.
- The manual checklist has been run on Windows, macOS and one Linux desktop, and the
  result is reported, including anything that was not tested.
- Copilot in VS Code and Gemini CLI complete a session longer than one token lifetime
  through the proxy without a manual step.
- No new runtime dependency outside the standard library and `golang.org/x/...`, except
  godbus in the Linux tray file, and `AGENTS.md` says so.
- This file is deleted.

## Suggested pull requests

1. `internal/proxy`, the settings and `agw-token proxy`, with tests and `docs/proxy.md`.
2. `--tray`, the Windows GUI build, and `install` and `uninstall`.
3. Build, release, installer and CI changes.
4. Harness guides, setup generator, MDM and compliance text.
