# Codex

Codex can send model traffic to a
[custom model provider](https://learn.chatgpt.com/docs/config-file/config-advanced) and get the
bearer token from a command in the provider's `auth` table. Add this to
`~/.codex/config.toml` (`%USERPROFILE%\.codex\config.toml` on Windows), or let the
[setup generator](https://agw-token.nversion.dk/) fill it in:

```toml
model_provider = "gateway"

[model_providers.gateway]
name = "Agent Gateway"
base_url = "https://agw.example.com/v1"
wire_api = "responses"

[model_providers.gateway.auth]
command = "/usr/local/bin/agw-token-entra"   # or agw-token-google
# Windows: command = 'C:\Program Files\Agent Gateway helper\agw-token-entra.exe'
args = ["--harness", "codex"]
timeout_ms = 300000
refresh_interval_ms = 240000
```

> **Needs agw-token 1.2.0 or later.** The `--harness` argument tells `agw-token` which harness asks for a
> sign-in; an older version rejects it. Upgrade agw-token before changing the
> configuration.

The [sign-in page](configuration.md#how-the-caller-is-named) then names Codex.

`agw-token setup codex` writes these tables for you and keeps the rest of the file; see
[Setting up harnesses](configuration.md#setting-up-harnesses). An administrator can put
them in Codex's system `config.toml` with `--system`; see [Deploying with an MDM](mdm.md#deploying-the-codex-settings).

Codex sends requests to `base_url` plus `/responses`, so the gateway must route the
OpenAI Responses API. `timeout_ms` has to cover a browser sign-in, hence 5 minutes
here. Codex reruns the command every `refresh_interval_ms`, and the 4 minutes
here stays under `agw-token`'s default `min-valid` of 5 minutes, so it never holds an
expired token. Use a single-quoted TOML string for Windows paths so the backslashes are
kept as written. Don't combine the `auth` table with `env_key` or
`requires_openai_auth`.

## Passing arguments

`args` is an array of arguments for the command, so the plain `agw-token` can select a profile from
[`agw-token.json`](configuration.md#where-settings-come-from) or any other flag:

```toml
[model_providers.gateway.auth]
command = "/usr/local/bin/agw-token"
args = ["--profile", "work", "--harness", "codex"]
timeout_ms = 300000
refresh_interval_ms = 240000
```

The arguments can instead start with
`"--provider", "entra", "--tenant", "contoso.onmicrosoft.com"`.
Codex runs the command directly, not through a shell, so each argument is one array
element.
