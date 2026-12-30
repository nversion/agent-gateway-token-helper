# Configuration reference

## Commands and output

Use `agw-token [command] [flags]`. Put the command before its flags and use the same
provider, tenant and profile settings for token, login, status and logout commands:

```sh
agw-token login --provider entra --tenant contoso.onmicrosoft.com
agw-token status --provider entra --tenant contoso.onmicrosoft.com
agw-token logout --provider entra --tenant contoso.onmicrosoft.com
```

| Command | Behavior |
|---|---|
| `token` (default) | Print an ID token, using stored tokens or signing in as needed. |
| `login` | Sign in again, ignoring stored tokens, and print the new ID token. |
| `logout` | Delete the tokens for the resolved configuration from the selected store. It does not revoke provider tokens or sign the browser out. |
| `status` | Inspect stored credentials without refreshing or signing in. Show the user, expiry, store and config files; never print a token. |
| `proxy` | Run a [local proxy](proxy.md) that forwards requests to `--gateway` with the ID token, for harnesses that only take an API key and a base URL. |
| `proxy key` | Print the local key that harnesses send to the proxy as their API key, creating it on first use. |
| `proxy --tray` | Run the proxy with an icon in the system tray or menu bar. Exits 0 at once when no `gateway` is configured, or when a proxy already runs on the port. |
| `proxy install` | Start `proxy --tray` at login, with the flags given, and start it now. See [Start at login](proxy.md#start-at-login-and-the-tray-icon). |
| `proxy uninstall` | Remove the start-at-login entry and stop the running proxy. |
| `setup` | Write the configuration that points AI harnesses at `--gateway`. See [Setting up harnesses](#setting-up-harnesses). |
| `version` | Print the version and any compiled-in default provider. |
| `help`, `-h`, `--help` | Print CLI help. |

`status` exits 0 when a stored entry exists, even when its ID token has expired. Its
JSON output reports `logged_in`, `expired` and `has_refresh_token`; `expired` and the
refresh-token field are present only when an entry exists. An expired entry may still
be refreshable, and a successful status check does not test provider or gateway access.
No stored entry returns exit code 1. Other operational failures also return 1;
invalid commands, flags or configuration return 2.

`--output` controls token and login output:

| Value | Output |
|---|---|
| `raw` (default) | The ID token alone, followed by a newline. |
| `json` | An object with `id_token`, `expires_at` (UTC RFC 3339), `issuer`, `subject` and `email`. |
| `headers` | `{"Authorization":"Bearer …"}`, for MCP header helpers. |
| `decoded` | Pretty-printed JSON with `header` and `payload`. The signature is not verified. |

For `status`, `--output json` selects JSON; the other output values produce a readable
summary. Diagnostics go to stderr. See [Shared tokens and account selection](#shared-tokens-and-account-selection)
for the scope of login and logout.

## Setting up harnesses

`agw-token setup` writes harness configuration with `agw-token` as the credential
helper. Name the harnesses, separated by commas, or `all` for every one that supports the
scope on this system:

```sh
# Every user of the machine, as root or from an elevated prompt
sudo agw-token setup claude-desktop,claude-code --system --provider entra --gateway https://gateway.example.com

# Yourself
agw-token setup claude-code,codex --provider entra --gateway https://gateway.example.com
```

| Harness | `--user` (default) | `--system` |
|---|---|---|
| `claude-desktop` | Windows, with administrator rights | Windows and Linux; on macOS use an [MDM profile](mdm.md#macos-1) |
| `claude-code` | `~/.claude/settings.json`; with `--mcp-url`, also an MCP server named `gateway` in `~/.claude.json` | `managed-settings.d/50-agw-token.json`, which users cannot override |
| `codex` | `~/.codex/config.toml` | The system `config.toml`: defaults that a user's own file overrides |
| `antigravity` | Two environment variables: in `~/.zshrc` or `~/.bashrc` by your login shell, or your user environment on Windows | `admin_settings.json`, which stops the [desktop app](antigravity.md) from working; on Windows, machine environment variables |
| `proxy` | The same as `proxy install` | A start-at-login entry for every user, from their next login |
| `copilot` | A provider group in VS Code's `chatLanguageModels.json`. Needs `--copilot-model` | Not supported |
| `gemini-cli` | `~/.gemini/.env` and `~/.gemini/settings.json`. `--gemini-model` sets the model | Not supported |

Copilot and Gemini CLI go through the [local proxy](proxy.md) and get its key, which
differs per user. Add `proxy` to the list to start it at login.

- Running it again changes only what differs, so run it after every upgrade. After an
  upgrade to 1.2.0 this adds the marker that lets the
  [sign-in page](#how-the-caller-is-named) name the harness. Upgrade agw-token before
  changing the configuration by hand: an older version rejects `--harness`.
- `--dry-run` shows what would be written. `--check` writes nothing and exits 1 if
  anything differs, for example as an Intune detection script. Neither needs
  administrator rights.
- `--remove` removes what `setup` wrote. It leaves settings alone when their credential
  helper is not `agw-token`. Gemini CLI keeps its model and usage statistics settings.
- Files that you or the harness also write to keep their other content. `setup` stops
  with an error instead of replacing another Codex `model_provider`, another
  `GEMINI_API_KEY`, or a Codex provider or MCP server named `gateway` that does not use
  `agw-token`. It does not edit JSON files with comments.
- `--ttl` (240 seconds) is how long a harness reuses a token and must be below
  `min-valid`; `--timeout` (300 seconds) is how long it waits for the helper.
- The gateway and provider come from flags or `agw-token.json`. `AGW_*` variables are
  ignored, because the harness runs the helper without them, and `--system` reads only
  the `agw-token.json` next to the executable.

## Flags and environment variables

These are the defaults for the plain binary with the `generic` provider and no
configuration overrides. [Provider presets](#provider-presets) supply different
defaults where listed there. Every row except `profile` is also a profile key using
the flag name without `--`.

| Flag | Environment variable | Default | Accepted value or purpose |
|---|---|---|---|
| `--profile` | `AGW_PROFILE` | Executable-selected profile, otherwise `default` | Name of a profile; an explicitly selected profile must exist. |
| `--provider` | `AGW_PROVIDER` | `generic` | `generic`, `google`, `entra`; executable or build defaults may select a preset. |
| `--issuer` | `AGW_ISSUER` | Required | HTTPS OIDC issuer URL; may contain `{tenant}`. HTTP is allowed only on loopback for tests. |
| `--tenant` | `AGW_TENANT` | Empty | Tenant ID or domain substituted into `{tenant}`; Entra defaults to `organizations`. |
| `--client-id` | `AGW_CLIENT_ID` | Required | Public OAuth client ID. |
| `--client-secret` | `AGW_CLIENT_SECRET` | Empty | Client secret for native clients whose provider requires it. |
| `--scopes` | `AGW_SCOPES` | `openid email profile offline_access` | Space- or comma-separated scopes; must include `openid`. JSON profiles also accept an array of strings. |
| `--extra-auth-params` | `AGW_EXTRA_AUTH_PARAMS` | Empty | `key=value,key=value`; a JSON profile also accepts an object of string values. Merged with preset parameters. |
| `--no-account-picker` | `AGW_NO_ACCOUNT_PICKER` | `false` | Boolean; remove `select_account` from the login prompt. |
| `--min-valid` | `AGW_MIN_VALID` | `5m` | Nonnegative Go duration; only print tokens with more than this much life remaining. |
| `--redirect-host` | `AGW_REDIRECT_HOST` | `localhost` | `localhost`, `127.0.0.1`, `[::1]`. |
| `--redirect-port` | `AGW_REDIRECT_PORT` | `0` | `0` for a free port, `1`–`65535` for a fixed port, or `N+` to try up to 100 consecutive ports. |
| `--callback-path` | `AGW_CALLBACK_PATH` | `/callback` | Plain absolute URL path, or empty for no path; no query, fragment, escaping or dot segments. |
| `--no-browser` | `AGW_NO_BROWSER` | `false` | Boolean; print the URL and wait for a manual browser sign-in. This does not disable interactive login. |
| `--login-timeout` | `AGW_LOGIN_TIMEOUT` | `5m` | Nonnegative Go duration limiting browser sign-in. |
| `--store` | `AGW_STORE` | `auto` | `auto` for the platform backend, `file` for a file store. |
| `--output` | `AGW_OUTPUT` | `raw` | `raw`, `json`, `headers`, `decoded`; see [Commands and output](#commands-and-output). |
| `--harness` | `AGW_HARNESS` | Detected | Name of the program that needs the token, shown on the sign-in page: a harness name such as `claude-code`, or any text. See [How the caller is named](#how-the-caller-is-named). |
| `--gateway` | `AGW_GATEWAY` | Empty | Gateway base URL for [`proxy`](proxy.md), which requires it; other commands ignore it. HTTPS, or HTTP on loopback for tests. |
| `--proxy-listen` | `AGW_PROXY_LISTEN` | `127.0.0.1:18484` | Loopback `host:port` the proxy listens on. |
| `--proxy-login-wait` | `AGW_PROXY_LOGIN_WAIT` | `25s` | Go duration a proxied request waits for a browser sign-in before failing with 401. |
| `--proxy-login-cooldown` | `AGW_PROXY_LOGIN_COOLDOWN` | `10m` | Go duration after a failed sign-in before the proxy opens the browser again by itself. |

Boolean flags can be written as `--no-browser` or `--no-browser=false`. In environment
variables use `true` or `false`; JSON profiles can use JSON booleans. Durations use
units such as `s`, `m` and `h`, for example `30s` or `1h30m`.

`AGW_HOME` is an additional environment-only setting for the config, cache and file-store
directories; it has no flag or profile key. `-h` and `--help` have no environment equivalent.

## How the caller is named

When a harness needs a token and you have to sign in, the browser first opens a page
from `agw-token` itself. It says which application asked, for which gateway and with
which provider, and continues to the provider after 5 seconds. With `--no-browser` there
is no such page.

When a harness runs `agw-token`, the first of these that gives a name wins:

1. the `harness` setting: `--harness`, `AGW_HARNESS` or the profile
2. environment variables that the harness sets for the programs it starts
3. the nearest parent process that is a known harness

For a request through the [local proxy](proxy.md#signing-in), which ignores the `harness`
setting:

1. the marker in the base URL, `/.agw/harness/<name>`
2. the request's `User-Agent` header

If nothing matches, the page says "An application on this computer". A name from 1 is
shown as it is, and a detected one is followed by "(detected)". Known names are
`claude-code`, `claude-desktop`, `codex`, `copilot`, `gemini-cli` and `antigravity`,
which are shown as "Claude Code" and so on; other text is shown as you wrote it, up to 60
characters.

The name is a hint, not a security check: any program on your computer can claim to be
another. It does not change which token is used. Detection has been confirmed only for
Claude Code's shell commands and Gemini CLI's `User-Agent`, both on macOS; for the other
harnesses it is a best guess.

`agw-token login` and the tray's **Sign in** open the same page, but it says that you
started the sign-in and names no application.

## Where settings come from

Settings can come from several places. The first one that sets a value wins:

1. command line flags, e.g. `--client-id`
2. environment variables: `AGW_` plus the flag name, e.g. `AGW_CLIENT_ID`, `AGW_PROFILE`
3. a profile in `agw-token.json` next to the executable
4. a profile in `agw-token.json` in the user config directory
5. the executable name: `agw-token-<name>` picks a profile or provider
6. the provider compiled in at build time
7. the provider preset
8. the generic defaults in the table above

The profile is `--profile`, else `AGW_PROFILE`, else the executable name if a profile has
that name, else `default`. When both `agw-token.json` files exist they are merged one
setting at a time, and the file next to the executable wins. A named profile only has to
exist in one of them. `agw-token status` with the same provider/profile settings lists
the config files it read.

Named profiles do not inherit settings from `default`. Only the selected profile is
merged across the two files. In particular, `extra-auth-params` is selected as one
setting from the highest-precedence source, then merged with the provider preset;
its object members are not merged between config files or with the environment.
Empty environment variables are ignored. To override a lower-precedence string with
an empty value, use an explicit flag such as `--client-secret=` or a JSON empty string.

The user config directory is `$XDG_CONFIG_HOME/agw-token/` on Linux (default
`~/.config/agw-token/`), `~/Library/Application Support/agw-token/` on macOS and
`%APPDATA%\agw-token\` on Windows. The executable's directory is resolved through
symlinks, so the file goes next to the real binary. Example:

```json
{
  "profiles": {
    "default": { "provider": "entra", "tenant": "contoso.onmicrosoft.com" },
    "work": {
      "issuer": "https://idp.example.com/realms/main",
      "client-id": "agent-gateway",
      "scopes": ["openid", "email", "offline_access"],
      "extra-auth-params": { "audience": "agent-gateway" }
    }
  }
}
```

Set `AGW_HOME` to keep config, cache and file-store tokens in a single directory. It
replaces the user config directory. The file next to the executable is still read.

## Windows installer

The `.msi` installs all three executables for every user of the machine, into
`C:\Program Files\Agent Gateway helper`, and adds that directory to the system `PATH`.
It also installs `agw-tokenw.exe`, the same program without a console window, which
[`agw-token proxy install`](proxy.md#start-at-login-and-the-tray-icon) uses to start the
proxy at login. Nothing starts at login unless a user runs that, or the MSI is installed
with `AGW_PROXY_AUTOSTART=1` ([Deploying with an MDM](mdm.md#starting-the-proxy-at-login)).
The property `AGW_SETUP=claude-code,codex` runs
[`agw-token setup`](#setting-up-harnesses) for those harnesses with `--system`
([Deploying with an MDM](mdm.md#from-the-windows-installer)).
Installing needs administrator rights once; tokens and config stay per user. Installing
a newer `.msi` replaces the old version, and it is removed again under Settings > Apps
as "Agent Gateway helper". Uninstalling also removes what `agw-token setup --system`
wrote; settings that `setup --user` wrote stay. For unattended installs, e.g. from Intune:

```bat
msiexec /i agw-token-1.2.3-windows-amd64.msi /qn
msiexec /x agw-token-1.2.3-windows-amd64.msi /qn
```

An administrator can put an `agw-token.json` in the install directory to configure every
user of the machine. Its settings win over each user's own file (see
[Where settings come from](#where-settings-come-from)), and upgrades and uninstalls leave
it in place.

[Deploying with an MDM](mdm.md#windows) has the Intune and Group Policy steps for the
`.msi` and the machine-wide file.

## macOS installer

The `.pkg` installs all three executables for every user of the machine, into
`/usr/local/bin`, and `LICENSE` and `README.md` into `/usr/local/share/agw-token`.
Installing needs administrator rights once; tokens and config stay per user. Installing a
newer `.pkg` replaces the old version. The `arm64` package installs on Apple Silicon only;
the `amd64` one also installs there and runs through Rosetta. For unattended installs,
e.g. from an MDM:

```sh
sudo installer -pkg agw-token-1.2.3-darwin-arm64.pkg -target /
```

The package can also run [`agw-token setup`](#setting-up-harnesses) for a list of
harnesses from a configuration profile
([Deploying with an MDM](mdm.md#from-the-macos-installer)).

macOS keeps a receipt but has no uninstaller. To remove the machine-wide harness
settings, the files and the receipt:

```sh
sudo agw-token setup all --system --remove
pkgutil --only-files --files dk.nversion.agw-token | sed 's|^|/|' | sudo xargs rm -f
sudo pkgutil --forget dk.nversion.agw-token
```

[Deploying with an MDM](mdm.md#macos) has the Jamf and Intune steps for the `.pkg`.

## Executable name

Renaming or copying the binary to `agw-token-<name>` (`agw-token-<name>.exe` on Windows)
works like `--profile <name>` if a profile called `<name>` exists. Otherwise it works like
`--provider <name>` if `<name>` is a preset. On Unix a symlink also works, since the name
comes from how the binary was invoked. Release artifact names like
`agw-token-google-darwin-arm64` also work: if the full suffix matches nothing, the part
before the first dash is tried. A name that matches nothing, such as
`agw-token-linux-amd64`, is ignored.

```sh
cp agw-token agw-token-google      # Google preset, no flags needed
cp agw-token agw-token-work        # the "work" profile from agw-token.json
```

A `provider` set in the selected profile, including the `default` profile, wins over the
name.

## Build-time default provider

Build a binary that falls back to a preset when nothing else picks a provider:

```sh
go build -ldflags "-X main.defaultProvider=google" -o agw-token ./cmd/agw-token
```

`scripts/build.sh` builds all three variants for a platform the way CI does.

`agw-token version` shows the compiled-in provider. An unknown name makes commands
that load configuration fail; version and help still work.

CI builds one binary with no default and one for each preset, for example
`agw-token-darwin-arm64`, `agw-token-google-darwin-arm64` and `agw-token-entra-darwin-arm64`.

## Provider presets

| | `google` | `entra` |
|---|---|---|
| Client | gcloud SDK (`32555940559.apps.googleusercontent.com`) | Azure CLI (`04b07795-8ddb-461a-bbee-02f9e1bf7b46`) |
| Issuer | `https://accounts.google.com` | `https://login.microsoftonline.com/{tenant}/v2.0`, `--tenant` default `organizations` |
| Scopes | `openid email`, plus `access_type=offline`, `prompt=select_account consent` | `openid profile email offline_access`, plus `prompt=select_account` (same as `az login`) |
| `--no-account-picker` | sends only `prompt=consent`: reuses the single signed-in account, Google still asks when several are signed in | sends no `prompt`: reuses the browser's signed-in account |
| Redirect | `http://localhost:<8085…8184>/` (same as gcloud) | `http://localhost:<random>` (same as MSAL) |
| ID token `aud` | the gcloud client ID | the Azure CLI client ID |

Any preset value can be overridden. `extra-auth-params` is the exception: your
parameters are added to the preset's, with yours winning on conflicts, and an empty
value removes a preset parameter (`--extra-auth-params prompt=`). Parameters the
login sets itself (`state`, `nonce`, `code_challenge`, `code_challenge_method`,
`redirect_uri`, `client_id`, `response_type`, `scope`) are rejected; use `--scopes`
for scopes. In a profile, `extra-auth-params` can also be a JSON object, as in the
example above; its values may then contain commas, such as a JSON `claims` parameter. For example, to
limit Google's account picker to your Workspace domain:

```sh
agw-token --provider google --extra-auth-params hd=example.com
```

The `hd` parameter only filters the login screen. The gateway still has to check the
`hd` claim.

> **Restrict more than the audience on the gateway.** Every gcloud or Azure CLI user in
> the world can get a token with these audiences. When the gateway accepts preset tokens,
> it must also check the user's organization: `hd` for Google Workspace, `tid` (and
> `oid` or roles) for Entra. Tokens from the Azure CLI client have no `groups` claim.
> Google and Microsoft can also restrict their first-party clients at any time. For
> production, register your own client. [agent-gateway.md](agent-gateway.md) shows an
> agentgateway config that does these checks.

For Google Workspace, require `email_verified` and an allowed `hd` claim. An email
suffix alone does not establish Workspace membership, even when `email_verified` is
true; see [Google's ID-token validation guidance](https://developers.google.com/identity/gsi/web/guides/verify-google-id-token).

## Registering your own client

The presets borrow the gcloud and Azure CLI clients, whose token audiences every gcloud
or Azure CLI user shares. Your own registration gives the gateway an audience that only
your users can obtain, and lets the provider restrict who can sign in at all. Register a
**public** (native/desktop) client that uses the authorization code flow with PKCE and a
loopback redirect URI, then put its ID in a profile or pass it as a flag. The
[setup generator](https://agw-token.nversion.dk/) has a client ID field for both presets
and writes the `agw-token.json` below.

### Microsoft Entra ID

1. In the [Microsoft Entra admin center](https://entra.microsoft.com), go to
   **Entra ID** > **App registrations** > **New registration**. Enter a name users will
   see on the consent screen, such as `Agent gateway`.
2. Under **Supported account types**, keep **Single tenant only** so only accounts in
   your tenant can sign in. Leave **Redirect URI** empty and select **Register**.
3. On **Overview**, note the **Application (client) ID** and the
   **Directory (tenant) ID**.
4. Under **Manage** > **Authentication**, select **Add a platform** >
   **Mobile and desktop applications**, enter the custom redirect URI `http://localhost`
   and select **Configure**. Entra ignores the port of loopback redirect URIs, so the
   random port the helper listens on matches. Nothing else on this page is needed:
   **Allow public client flows** is for flows without a redirect URI.
5. Under **API permissions**, the default delegated `User.Read` permission covers
   `openid`, `profile`, `email` and `offline_access`. Each user is asked to consent on
   first sign-in; **Grant admin consent for <tenant>** skips that prompt.
6. Optional, to limit sign-in to specific users or groups: under **Entra ID** >
   **Enterprise apps**, open the app, set **Assignment required?** to **Yes** under
   **Properties**, and add them under **Users and groups**. Everyone else is refused
   before a token is issued.
7. Optional, for group-based rules on the gateway: under the app registration's
   **Token configuration**, select **Add groups claim**. The ID token then carries the
   group object IDs in `groups`; the Azure CLI client never does.

Then configure the helper. A single-tenant registration also needs the tenant: the
`organizations` endpoint the preset defaults to only accepts multitenant apps
(`AADSTS50194`).

```json
{
  "profiles": {
    "default": {
      "provider": "entra",
      "tenant": "contoso.onmicrosoft.com",
      "client-id": "00001111-aaaa-2222-bbbb-3333cccc4444"
    }
  }
}
```

Or on the command line: `agw-token --provider entra --tenant <tenant> --client-id <app id>`.
On the gateway, accept the application ID as the audience instead of the Azure CLI's,
and keep checking `tid`.

### Google Workspace

1. In the [Google Cloud console](https://console.cloud.google.com/), select or create a
   project that belongs to your Workspace organization. Projects outside an
   organization cannot be made internal.
2. Go to **APIs & Services** > **OAuth consent screen** (the **Google Auth Platform**
   section). Under **Branding**, enter the app name, a support email and a developer
   contact; under **Audience**, choose **Internal** so that only members of your
   organization can authorize the app. Everyone else gets an `org_internal` error from
   Google before any token is issued.
3. The `openid` and `email` scopes the helper requests are not sensitive, so the app
   needs no verification and no entries under **Data access**.
4. Go to **Clients** > **Create client**, choose the application type **Desktop app**,
   enter a name and select **Create**. Note the **Client ID** and the **Client secret**.
   Desktop clients have no redirect URI list; Google accepts any loopback port.

Google requires the client secret in the token exchange even for desktop apps, which
cannot keep it confidential, so it is a configuration value rather than a secret. Keep
`provider` set to `google` so the Google scopes and offline-access parameters still apply:

```json
{
  "profiles": {
    "default": {
      "provider": "google",
      "client-id": "123456789012-abc.apps.googleusercontent.com",
      "client-secret": "GOCSPX-your-desktop-client-secret",
      "extra-auth-params": { "hd": "example.com" }
    }
  }
}
```

Or on the command line:

```sh
agw-token --provider google \
  --client-id 123456789012-abc.apps.googleusercontent.com \
  --client-secret GOCSPX-your-desktop-client-secret
```

On the gateway, accept this client ID as the audience instead of the gcloud SDK's, and
keep requiring `email_verified` and an allowed `hd`: the internal audience setting is
enforced by Google at sign-in, but the gateway should not depend on project settings it
cannot see.

### Other OIDC providers

For Keycloak, Okta, Auth0, Dex and similar, use a public client with PKCE (S256) and
redirect URI `http://localhost:8400/callback` with `--redirect-port 8400`, or the
provider's supported loopback-port matching syntax if it accepts variable ports. Include
`offline_access` in the scopes if the provider needs it to issue refresh tokens.

Providers that require an exact redirect URI need a fixed port: `--redirect-port 8400`.
Use `--redirect-port 8400+` to also try the next 99 ports.

## Token lifetime

`agw-token` prints the stored token while it is valid for at least `--min-valid`
(default 5m). Otherwise it refreshes it with the refresh token, and opens the browser
again only if the refresh fails or returns a token that doesn't last that long. A token
valid for less than `--min-valid` is never printed: if even a new sign-in doesn't give
one, `agw-token` fails and says so.

## Token storage

| OS | `--store auto` (default) |
|---|---|
| macOS | Login Keychain, generic password service `agw-token`, via Security.framework (cgo). Release binaries are signed, so updates keep access. An unsigned or rebuilt binary triggers one "allow" prompt. |
| Windows | Files in `%LOCALAPPDATA%\agw-token\tokens`, encrypted with DPAPI for the current user. |
| Linux | Secret Service (GNOME Keyring, KWallet, KeePassXC) through `secret-tool`, with secrets passed on stdin. Falls back to a 0600 file in `~/.config/agw-token/tokens` when `secret-tool` is missing or no session bus is reachable (e.g. headless or SSH). |

`--store file` always uses the 0600 file. `agw-token status` shows which store is in use.

## Shared tokens and account selection

Token storage is keyed by the resolved issuer URL, client ID, scopes (order-independent)
and extra authorization parameters, excluding `prompt`. The profile name is not part
of that key. Equivalent profiles share credentials in the same store, and changing
`min-valid`, output format, account-picker behavior or the proxy settings does not
create another account.

`login` replaces the entry for that key after a successful sign-in. `logout` deletes
that entry, affecting every profile that shares it; it does not clear all profiles or
all stores. Concurrent token requests using the same key and state directory share a
lock, so they can reuse the first successful sign-in.

Use separate issuer/client settings when the accounts require different configurations.
If you need independent accounts with identical provider settings, use separate
`AGW_HOME` directories **and** `--store file`. Changing `AGW_HOME` alone does not isolate
entries in the macOS Keychain or Linux Secret Service. File storage has the protections
described above rather than native-store encryption.

## How tokens are validated

The ID token always comes straight from the provider's token endpoint over TLS. As OIDC
Core §3.1.3.7 allows in that case, `agw-token` checks the claims but not the signature:

- `iss` (Entra's `{tenantid}` template is resolved from `tid`)
- `aud` contains the client ID, and `azp`, if present, is the client ID
- `exp` and `iat`
- `nonce` after sign-in
- unchanged `sub` and resolved `iss` after a refresh

The gateway verifies the signature. `http://` issuers are accepted only for loopback
hosts, which is meant for local testing.
