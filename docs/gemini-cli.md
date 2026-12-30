# Gemini CLI

Gemini CLI reads its API key once at start and cannot run a command for a credential, so
it goes through the [local proxy](proxy.md): it sends its requests to
`http://127.0.0.1:18484` with the proxy's local key, and the proxy forwards them to the
gateway with your ID token. The [setup generator](https://agw-token.nversion.dk/) fills
in the files below.

> **Not yet tested against a gateway.** This page is based on the Gemini CLI v0.73.0
> documentation and source and on agentgateway v1.8.1. Report what you find.

## Before you start

1. Install `agw-token` and sign in once, as for any other harness.
2. Start the proxy at login, with your gateway (add the flags that select your profile
   or provider, as for `agw-token login`):

   ```sh
   agw-token proxy install --gateway https://gateway.example.com
   ```

3. Print the local key; it goes in the `.env` file below:

   ```sh
   agw-token proxy key
   ```

## Configuration

Gemini CLI 0.69 or later. Put the base URL and the key in `~/.gemini/.env`
(`%USERPROFILE%\.gemini\.env` on Windows). The base URL can only be set as an
environment variable. Gemini CLI reads this file at every start, but only in a folder
you have trusted (see [Folder trust](#folder-trust)):

```sh
# GEMINI_API_KEY is the output of agw-token proxy key
GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:18484/.agw/harness/gemini-cli
GEMINI_API_KEY=agw-local-...
```

> **Needs agw-token 1.2.0 or later.** The path `/.agw/harness/gemini-cli` tells the proxy
> which harness asks for a [sign-in](proxy.md#signing-in); an older proxy forwards it to the
> gateway, which does not know it. Upgrade agw-token, and restart the proxy, before
> changing the configuration.

And select API-key authentication in `~/.gemini/settings.json`
(`%USERPROFILE%\.gemini\settings.json`):

```json
{
  "security": {
    "auth": {
      "selectedType": "gemini-api-key"
    }
  },
  "model": {
    "name": "gemini-4-hydrogen"
  },
  "privacy": {
    "usageStatisticsEnabled": false
  }
}
```

- `selectedType` must be `gemini-api-key`. Gemini CLI has a `gateway` type internally,
  but the CLI refuses it as a setting.
- `model.name` is the model as the gateway knows it; it ends up in the request path.
  Without it, Gemini CLI asks for its own default model, which the gateway must then
  know by that name.
- Gemini CLI sends the key as `x-goog-api-key`, where the proxy looks for it, and allows
  `http` for `127.0.0.1`.

### Folder trust

Gemini CLI reads `~/.gemini/.env` only when the current folder is trusted. In any other
folder it fails with "you must specify the GEMINI_API_KEY environment variable", even
though the file is there. A folder you have never trusted counts as untrusted, and
`gemini -p` never asks. To trust one:

- run `gemini` in it once and accept the trust prompt, or use `/permissions` there;
  the answer is kept in `~/.gemini/trustedFolders.json`; or
- set `GEMINI_CLI_TRUST_WORKSPACE=true` for one run.

Don't work around it with a `.env` in your home folder: in an untrusted folder Gemini
CLI takes only the key from it and drops `GOOGLE_GEMINI_BASE_URL`, so the request goes
to Google with a key that works only on the local proxy.

### Gateway models

Gemini CLI uses the native Gemini API: `POST /v1beta/models/<model>:streamGenerateContent?alt=sse`,
`:generateContent` and `:countTokens`, with the model in the path. The gateway must
serve those paths. The `llm` section of agentgateway's configuration, as in the
[minimal setup](agent-gateway.md), serves them for every model it lists, and takes the
model from the path. So `model.name` must be a model `name` there, for example:

```yaml
llm:
  models:
  - name: gemini-4-hydrogen
    provider:
      reference: vertex
    params:
      model: gemini-4-hydrogen
  # one of the models Gemini CLI asks for on its own; see below
  - name: gemini-3-flash-preview
    provider:
      reference: vertex
    params:
      model: gemini-3.8-flash
```

Besides your chat, Gemini CLI makes requests of its own, and asks for those models by
fixed names, whatever `model.name` says. In 0.74 these are `gemini-3-flash-preview` (loop
detection, edit fixing, web fetch), `gemini-3-pro-preview` (chat compression),
`gemini-3.1-flash-lite` or `gemini-3.5-flash-lite` (classifier, summarising shell
output) and `gemini-3.5-flash`. The gateway answers 404 for any it does not list, so list
each of them, pointed at a model you serve, as `gemini-3-flash-preview` is above. A model
name matches exactly or with a single `*` at the start or end, never in the middle.

With agentgateway's `routes` and `backends` instead, map the paths on the backend's AI
policy (`routes: {":generateContent": generateContent, ":streamGenerateContent":
generateContent, ":countTokens": geminiCountTokens}`); otherwise every request is treated
as an OpenAI chat completion. A passthrough route does not work for Vertex, because the
client's `/v1beta/models/...` path is not a Vertex path.

## What does not go through the gateway

- **Usage statistics**, which Gemini CLI sends to `play.googleapis.com` unless
  `privacy.usageStatisticsEnabled` is `false`, as above.
- **Voice input**, which connects straight to `generativelanguage.googleapis.com`. Do
  not use it with this setup.

## Signing in

The proxy opens the browser when it needs a new sign-in and holds Gemini CLI's request
for up to 25 seconds; see [Signing in](proxy.md#signing-in). Gemini CLI waits 60
seconds for a response to start (`model.requestTimeoutMs`) and then retries, so a
sign-in that finishes within the retries goes unnoticed. Signing in from a terminal
(`agw-token login`) before you start avoids the wait.
