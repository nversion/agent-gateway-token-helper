# Antigravity

Antigravity has an enterprise gateway mode: instead of signing in with Google, it sends
its model requests to your gateway. Its CLI (`agy`) can run a command to get the
credential, so `agw-token` works as the helper directly, with no static key and no
[local proxy](proxy.md). The [setup generator](https://agw-token.nversion.dk/) fills in
the snippets below.

| Antigravity product | Gateway mode |
| --- | --- |
| CLI (`agy`) | Tested, with `agw-token` as the key helper. |
| VS Code extension | Tested: it runs the CLI, which runs the key helper. Visual Studio works the same way according to Google; not tested. |
| JetBrains IDEs and Zed | Through `agy acp`, according to Google. Not tested. |
| Desktop app | Gateway mode works, but it does not run a key helper, so it needs the [local proxy](#desktop-app). |

> Tested with Antigravity CLI 1.6.5 on macOS against agentgateway v1.8.1. The key
> helper and `~/.gemini/config/config.json` are not in Google's documentation, which
> describes the rest:
> [Configure an enterprise gateway for Antigravity](https://docs.cloud.google.com/gemini/enterprise/docs/ai-developer-tools/deploy-enterprise-gateway).
> The Windows snippet has not been tested.

Gateway mode replaces Google sign-in: Antigravity cannot use both at once.

## Before you start

Install `agw-token` and sign in once, as for any other harness:

```sh
agw-token login
```

## CLI

Set two environment variables. In `~/.zshrc` (zsh, the macOS default) or `~/.bashrc`:

```sh
export AGY_LLM_GATEWAY_URL=https://gateway.example.com
export AGY_LLM_GATEWAY_API_KEY_HELPER="agw-token --harness antigravity"
```

On Windows, as user environment variables, from PowerShell:

```powershell
[Environment]::SetEnvironmentVariable("AGY_LLM_GATEWAY_URL", "https://gateway.example.com", "User")
[Environment]::SetEnvironmentVariable("AGY_LLM_GATEWAY_API_KEY_HELPER", "agw-token --harness antigravity", "User")
```

> **Needs agw-token 1.2.0 or later.** `--harness` tells `agw-token` which harness asks for a
> sign-in; an older version rejects it. Upgrade agw-token before changing the
> configuration.
>
> The [sign-in page](configuration.md#how-the-caller-is-named) then names Antigravity.

- `AGY_LLM_GATEWAY_API_KEY_HELPER` is a shell command. `agy` sends what it prints as
  `Authorization: Bearer`. Add the flags that select your profile, as in
  `"agw-token --profile work --harness antigravity"`, or use a
  [binary named after the profile or provider](configuration.md#executable-name).
- The models come from the gateway: `agy` reads its model list, so what people can
  use is decided in one place. See [Models](#models).
- The gateway URL must be `https`, unless it is on the same machine.
- If you used a Gemini API key before, remove `"modelProvider"` from
  `~/.gemini/antigravity-cli/settings.json`; with it, `agy` ignores the gateway.

Open a new terminal, then check that it works:

```sh
agy -p "What is 2+2? Answer with just the number."
```

### When the token expires

`agy` keeps the helper's token and runs the helper again when it needs a new one:

- **It reads the token's expiry.** An ID token is a JWT, and `agy` ran the helper again
  once the token's `exp` had passed, before sending the next request.
- **It retries after a 401.** When the gateway rejected the token, `agy` ran the helper
  again and repeated the request, and the turn succeeded.
- `AGY_LLM_GATEWAY_API_KEY_HELPER_TTL_SECONDS` sets a fixed lifetime instead. It is not
  needed with `agw-token`.

`agy` waits 30 seconds for the helper. When `agw-token` has to open the browser and the
sign-in takes longer, the turn fails with "Unable to authenticate with your enterprise
gateway"; finish signing in and send the message again. `agw-token login` before you
start avoids this.

## VS Code and other editors

The Antigravity extension for VS Code starts the CLI (`agy --hub`) with VS Code's own
environment, so the variables above are all it needs. With extension 1.14.0 and only
those two variables set, the Antigravity panel opened without a Google sign-in, and the
CLI ran the helper and sent its token to the gateway. With no variables and the
[machine-wide file](#deploying-to-every-user) instead, the panel offered the gateway's
models and answered a chat message. An app started from the macOS Dock
or a Linux launcher does not see variables set in a shell profile. Either:

- start VS Code from a terminal that has them (`code .`); on Windows, user environment
  variables reach every app; or
- use the [file-based setup](#without-environment-variables) below.

JetBrains IDEs and Zed run `agy acp`, which Google documents with the same variables in
`~/.jetbrains/acp.json` or Zed's `agent_servers` settings, plus
`{"auth": {"type": "gateway"}}` in `~/.gemini/antigravity-acp/settings.json`.

## Without environment variables

`agy` also reads the gateway from `~/.gemini/config/config.json`
(`%USERPROFILE%\.gemini\config\config.json`), but takes only a static key there, not a
helper. The [local proxy](proxy.md) turns its static local key into your ID token, so
point the file at the proxy:

1. Start the proxy at login, with your gateway:

   ```sh
   agw-token proxy install --gateway https://gateway.example.com
   ```

2. Print the local key with `agw-token proxy key`.
3. Merge this into `config.json`; the file has other settings, so keep those:

   ```json
   {
     "gateway": {
       "enabled": true,
       "url": "http://127.0.0.1:18484",
       "apiKey": "agw-local-..."
     }
   }
   ```

   The URL has no [marker](proxy.md#signing-in) with the harness's name, because nobody has
   checked yet that Antigravity keeps a path in it. The proxy goes by the `User-Agent`
   instead.

## Deploying to every user

An administrator can deploy the gateway for every user of a machine in
`admin_settings.json`, which users cannot override:

| Platform | Path |
| --- | --- |
| macOS | `/Library/Application Support/Antigravity/admin_settings.json` |
| Linux | `/etc/antigravity/admin_settings.json` |
| Windows | `%ProgramData%\Antigravity\admin_settings.json` |

```json
{
  "gateway": {
    "enabled": true,
    "url": "https://gateway.example.com",
    "apiKeyHelper": "/usr/local/bin/agw-token --harness antigravity"
  }
}
```

Unlike the user's `config.json`, this file may name the key helper; `agy` accepts
`apiKeyHelper` only from here and from the environment. Tested on macOS with CLI 1.6.5:
with this file and no variables, `agy` and the VS Code extension ran the helper and
reached the gateway. Give the
helper's full path. The file applies to every Antigravity product on the machine,
and that breaks the desktop app there: it runs no helper, so it calls the gateway
without a credential, cannot read the model list, and offers only its built-in model
names (seen with version 2.43.1). An administrator cannot point the same file at the
[local proxy](#desktop-app) for the app without doing so for the CLI as well.

On Windows, CLI 1.6.5 ignores `apiKeyHelper` from this file (its message says: until
file permission checks are enforced), so set the two environment variables there
instead, as machine or user variables through Group Policy or Intune. Not tested.
[Deploying with an MDM](mdm.md#deploying-the-antigravity-settings) has the steps for each
device manager.

## Desktop app

The desktop app (gateway mode from version 2.15.0, according to Google) reads
`AGY_LLM_GATEWAY_URL` and `AGY_LLM_GATEWAY_API_KEY`, but not the key helper: started with
only a helper, version 2.43.1 never ran it and sent its requests without a credential.
So it goes through the local proxy, with the proxy's local key as the static key.

Start the proxy and print its key as in
[Without environment variables](#without-environment-variables), then give the app the
two variables. To try it on macOS, quit the app and start it from a terminal:

```sh
AGY_LLM_GATEWAY_URL=http://127.0.0.1:18484 \
AGY_LLM_GATEWAY_API_KEY="$(agw-token proxy key)" \
/Applications/Antigravity.app/Contents/MacOS/Antigravity
```

Started this way, version 2.43.1 went into gateway mode without a Google sign-in. A full
chat session has not been tested yet.
Google documents `~/.antigravity/settings.json`, with the same `gateway` block as above,
as the file the app reads when it is started from the Dock; that has not been tested, and
the CLI does not read that file.

## Models

By default (`wireProtocol` `genai`) Antigravity calls the native Gemini API,
`POST /v1beta/models/<model>:streamGenerateContent?alt=sse`. That is the same API as
[Gemini CLI](gemini-cli.md), so the gateway serves it the same way; see
[Gateway models](gemini-cli.md#gateway-models). With
`AGY_LLM_GATEWAY_WIRE_PROTOCOL=openai` (or `"wireProtocol": "openai"` in the file) it
calls `POST /v1/chat/completions` instead, and `agy acp` supports only `genai`.

Antigravity reads `/v1/models` from the gateway and offers what it finds, so the
gateway decides which models people can use. It shows every name the gateway lists,
including aliases and wildcard names such as `claude-sonnet-*`, which cannot be called as
they are.

To narrow the list on one machine, set `AGY_LLM_GATEWAY_MODELS` to a comma-separated list
(the first is the default), or `models.list` and `models.defaultModelId` in the file. This
only changes what is offered; the gateway still decides what is served.

Not checked: which models Antigravity asks for on its own in gateway mode, for web
search, conversation titles and subagents. A 404 in the gateway's log names any that are
missing.

## What does not go through the gateway

- **Updates** come from Google's update service.
- **Web pages** the agent reads are fetched from your machine, not through the gateway.
- **`/usage` and `/quota`** show Google plan quota and do not apply. The gateway's
  budget shows up as a 429 "Budget exceeded" answer instead.
- **Telemetry**: a short CLI session sent only model requests to the gateway. Google
  describes background metric calls (`POST /v1beta:...`) that the gateway should answer
  with 200; agentgateway does not serve them. Not checked beyond that.
