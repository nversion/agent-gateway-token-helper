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
environment variable, and Gemini CLI loads this file at every start:

```sh
# GEMINI_API_KEY is the output of agw-token proxy key
GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:18484
GEMINI_API_KEY=agw-local-...
```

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
    "name": "gemini-2.5-pro"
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

Gemini CLI uses the native Gemini API: `POST /v1beta/models/<model>:streamGenerateContent?alt=sse`,
`:generateContent` and `:countTokens`, with the model in the path. The gateway must
serve those paths. The `llm` section of agentgateway's configuration, as in the
[minimal setup](agent-gateway.md), serves them for every model it lists, and takes the
model from the path. So `model.name` must be a model `name` there, for example:

```yaml
llm:
  models:
  - name: gemini-2.5-pro
    provider:
      reference: vertex
    params:
      model: gemini-2.5-pro
```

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
