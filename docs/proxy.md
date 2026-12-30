# Local proxy

Some harnesses take only a static API key and a base URL and cannot run a command to
get a credential. An ID token lasts about an hour, so a pasted token stops working.
`agw-token proxy` solves this with a small reverse proxy on your own machine: the
harness sends its requests to `http://127.0.0.1:18484`, and the proxy forwards each one
to the gateway with a fresh ID token in place of the API key.

The proxy uses the same configuration and the same stored sign-in as `agw-token`
itself. A token the proxy obtained is the one `agw-token` prints, and the reverse.

Harness setup: [GitHub Copilot](copilot.md), [Gemini CLI](gemini-cli.md). [Antigravity](antigravity.md)
needs the proxy only when it cannot be given environment variables.

## Running it

```sh
agw-token proxy --provider entra --tenant contoso.onmicrosoft.com \
  --gateway https://gateway.example.com
```

It runs in the foreground until you press Ctrl-C. It prints one line per request and
writes the same lines to `proxy.log` in the state directory. Put `gateway` in a profile
in [`agw-token.json`](configuration.md#where-settings-come-from) to leave out the flag:

```json
{
  "profiles": {
    "default": {
      "provider": "entra",
      "tenant": "contoso.onmicrosoft.com",
      "gateway": "https://gateway.example.com"
    }
  }
}
```

Then configure the harness:

- **Base URL:** `http://127.0.0.1:18484`, plus whatever path the harness expects after
  the gateway's own base URL. The proxy appends the request path to `gateway`, so
  `http://127.0.0.1:18484/v1/messages` goes to `https://gateway.example.com/v1/messages`.
- **API key:** the output of `agw-token proxy key`.

To have the sign-in page name the harness, add `/.agw/harness/<name>` to the base URL; see
[Signing in](#signing-in).

## Start at login and the tray icon

To have the proxy run in the background from login, with an icon in the system tray
(Windows), the menu bar (macOS) or the panel (Linux):

```sh
agw-token proxy install --gateway https://gateway.example.com
```

`install` writes a per-user entry that runs `agw-token proxy --tray` at login, starts
the proxy now, and prints the entry and the URL. It needs no administrator rights.
Every flag you give `install` is copied into the entry, for example `--profile work` or
`--proxy-listen 127.0.0.1:19000`. Settings you did not give as flags are read from
`agw-token.json` at each start, so a later change to the profile takes effect at the next
login. Environment variables are **not** copied: the proxy started at login does not
see the shell you ran `install` from, and `install` lists any `AGW_*` variables it
ignored. Running `install` again replaces the entry and restarts the proxy.

| System | Entry | Notes |
|---|---|---|
| macOS | `~/Library/LaunchAgents/dk.nversion.agw-token.proxy.plist`, loaded with `launchctl bootstrap gui/<uid>` | Starts in the graphical session only. Restarted if it crashes, not after **Quit**. |
| Windows | Value `dk.nversion.agw-token.proxy` under `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` | Runs `agw-tokenw.exe`, the same program built without a console window, from the directory of `agw-token.exe`. |
| Linux | `~/.config/autostart/dk.nversion.agw-token.proxy.desktop` | Runs inside the graphical session, so the browser and the panel are available. |

```sh
agw-token proxy uninstall
```

removes the entry and stops the running proxy. If you installed with another
`--proxy-listen`, pass it to `uninstall` too, so it finds the proxy to stop.

The icon is a hub with six nodes around it. It has three states: signed in (solid hub
connected to the nodes), sign-in required (hollow hub, not connected) and error (a cross
in place of the hub), in green, amber and red where the system shows colour. Its menu
has:

- a status line: who is signed in, or what is wrong;
- **Sign in**, which always opens the browser, even during the cooldown;
- **Sign out**, which deletes the stored tokens like `agw-token logout`;
- **Show decoded token**, which shows the signed-in token's header and claims in a
  dialog, the same JSON as `agw-token --output decoded`, without the signature. On
  Linux this needs `zenity` or `kdialog`; without them the JSON is written to
  `decoded-token.json` in the state directory, readable only by you, opened in your
  editor, and deleted on **Sign out** and **Quit**;
- **Open log**, which opens `proxy.log`;
- **Quit**, which stops the proxy until the next login.

You can also run `agw-token proxy --tray` from a terminal. On Windows,
`agw-token.exe proxy --tray` keeps the terminal's console, which helps with debugging.

Linux panels show the icon through the StatusNotifierItem protocol: KDE Plasma, most
other desktops, and GNOME with the AppIndicator extension (installed by default on
Ubuntu). Stock GNOME without that extension has no tray. The proxy then runs without an
icon, says so in the log, and shows the icon if a panel starts later.

`agw-token proxy --tray` stays invisible for anyone who has not configured it: with no
`gateway` set anywhere it exits at once. That makes a machine-wide entry
([Deploying with an MDM](mdm.md#starting-the-proxy-at-login)) harmless for people who
do not use the proxy. A second copy, for example one started by a machine-wide entry
and one by the user's own, notices the first on the port and exits quietly.

## Settings

| Flag | Environment variable | Default | Purpose |
|---|---|---|---|
| `--gateway` | `AGW_GATEWAY` | Required for `proxy` | Base URL of the gateway. HTTPS, or HTTP on a loopback host for testing. No query, fragment or credentials. |
| `--proxy-listen` | `AGW_PROXY_LISTEN` | `127.0.0.1:18484` | `host:port` to listen on. The host must be `localhost` or a loopback IP. |
| `--proxy-login-wait` | `AGW_PROXY_LOGIN_WAIT` | `25s` | How long a request waits for a browser sign-in before failing with 401. |
| `--proxy-login-cooldown` | `AGW_PROXY_LOGIN_COOLDOWN` | `10m` | After a sign-in fails or times out, the minimum time before the proxy opens the browser again by itself. |

These settings are not part of the token cache key, so changing them never asks you to
sign in again. The port is fixed because harness configurations need a stable URL; if
18484 is taken, choose another port and use it in the harness's base URL too.

## The local key

The proxy accepts only requests that carry a per-user random key as their API key.
`agw-token proxy key` prints it, creating it on first use in the file `proxy-key` in the
state directory, readable only by you. The key is not a gateway credential and is
useless on any other machine. It keeps other users of a shared computer from sending
requests through your proxy as you.

The proxy finds the key wherever harnesses put an API key: `Authorization: Bearer`,
`x-api-key`, `api-key`, `x-goog-api-key` or a `key` query parameter. It removes all of
them before forwarding and sends `Authorization: Bearer <ID token>` instead.

To change the key, stop the proxy, delete `proxy-key`, run `agw-token proxy key` and
update the harness.

## What it forwards

The proxy forwards the method, path, query and body unchanged, so it works with every
API format the gateway serves: OpenAI chat completions and responses, Anthropic
messages, and Gemini `generateContent`. Responses stream through as they arrive.
It adds no `X-Forwarded-*` headers. It uses `HTTPS_PROXY` and the system's trusted
certificates, like other programs.

The gateway's answers, including 401 and 403, are passed back unchanged. A refusal from
the gateway does not start a sign-in: it usually means a policy or roster decision, which
signing in again does not change.

## Signing in

Sign in once from a terminal (`agw-token login` with the same settings) before the
harness first needs the proxy. A sign-in that a request triggers has to finish within
the harness's own request timeout. Gemini CLI waits 60 seconds for a response to
start, and Copilot's limit is not documented. `proxy-login-wait` defaults to 25 seconds
so that the harness gets the proxy's explanation instead of a timeout.

When the proxy has no usable token and cannot refresh one, it opens the browser to sign
in. All requests that arrive meanwhile wait for that one sign-in, for up to
`proxy-login-wait`. A request that is still waiting then gets a 401 that says a browser
window was opened. The sign-in continues, and the next request after it finishes
succeeds.

The browser first shows a page from `agw-token` that says which application needs the
sign-in, for which gateway and with which provider. It continues to the provider after 5
seconds, or at once with **Continue to sign in**. Afterwards the browser shows who is
signed in, or what went wrong.

To tell the proxy which application is calling, put a marker in the harness's base URL:

```text
http://127.0.0.1:18484/.agw/harness/claude-code
```

The last part is a harness name such as `claude-code`, or your own text,
percent-encoded (`Our%20bot`). The proxy removes the marker before it forwards the
request, so `http://127.0.0.1:18484/.agw/harness/claude-code/v1/messages` also goes to
`https://gateway.example.com/v1/messages`. Some harnesses may drop or change a path in
their base URL; if requests fail with the marker, leave it out. Without a marker the proxy
looks for a known harness in the `User-Agent` header, and the page then adds
"(detected)" to the name.

If several requests wait for the same sign-in, the page names the one that started it.
The name is only a hint, because any program on your computer can send any marker. See
[How the caller is named](configuration.md#how-the-caller-is-named).

If a sign-in fails or nobody completes it within `login-timeout`, the proxy does not
open the browser again by itself for `proxy-login-cooldown`. That way a harness that
retries in the background does not open window after window. Requests during the
cooldown get a 401 at once. To sign in during the cooldown, run `agw-token login`
in a terminal with the same settings. The proxy's next request uses the new token.

`agw-token logout` also takes effect in the proxy within 30 seconds.

## Status

`http://127.0.0.1:18484/.agw/status` answers with a small JSON object. Without the
local key it only says that this is the proxy and its version. With the key (in any of
the places above) it also shows who is signed in, until when, whether a sign-in is in
progress or required, and the last error reaching the gateway. It never shows the
token or the key.

```sh
curl -s -H "x-api-key: $(agw-token proxy key)" http://127.0.0.1:18484/.agw/status
```

## Security

- The proxy listens on loopback only.
- It refuses requests whose `Host` header is not the address it listens on or
  `localhost` with the same port, which stops DNS rebinding from a web page.
- It refuses requests that carry an `Origin` header or `Sec-Fetch-Site: cross-site`,
  and all `OPTIONS` preflights, so a web page in your browser cannot call it.
- It holds the ID token in memory and stores nothing new apart from the local key, the
  log and, on Linux without a dialog tool, the decoded token without its signature while you
  look at it.
- The log records the time, method, path, status and duration of each request, plus
  sign-in events with the name of the application that caused them. It never records request headers, bodies or query strings, tokens or
  the key.
  It is capped at 1 MiB; the previous megabyte is kept as `proxy.log.1`.

## Troubleshooting

| Symptom | Cause |
|---|---|
| `another agw-token proxy is already listening` | A proxy is already running on that port. Use it, or stop it first. |
| `listening on 127.0.0.1:18484: … address already in use` | Another program uses the port. Pick another with `--proxy-listen` and change the harness's base URL. |
| 401 `missing or wrong local key` | The harness's API key is not the output of `agw-token proxy key`. |
| 401 `sign-in required: a browser window was opened` | Finish signing in in the browser, then retry. |
| 401 `no browser window opens automatically until …` | The last sign-in failed. Run `agw-token login` in a terminal. |
| 403 `refuses requests for host` | The harness used a host name other than `127.0.0.1` or `localhost`. |
| 502 `could not reach the gateway` | Check `gateway`, the network and `HTTPS_PROXY`. |
| No icon on Linux | The desktop has no StatusNotifierItem support; on GNOME install the AppIndicator extension. The proxy works without the icon. |
| No icon after `install` on Windows | `agw-tokenw.exe` must be next to `agw-token.exe`; the MSI and the zip include it. |
| Error icon, "Configuration error" | The settings in `agw-token.json` or the entry's flags are invalid; **Open log** shows which. |

The state directory is `~/Library/Application Support/agw-token/` on macOS,
`~/.config/agw-token/` on Linux and `%LOCALAPPDATA%\agw-token\` on Windows, or
`AGW_HOME` when set.
