# GitHub Copilot

Copilot chat and agent mode can use models of your own ("bring your own key") through a
base URL and a static API key. They cannot run a command for the credential, so they go
through the [local proxy](proxy.md): Copilot sends its requests to
`http://127.0.0.1:18484` with the proxy's local key, and the proxy forwards them to the
gateway with your ID token. The [setup generator](https://agw-token.nversion.dk/) fills
in the files below.

> **VS Code is tested**, with VS Code 1.151 (Copilot Chat 0.79) against agentgateway
> v1.8.1: a chat with a Claude model through the proxy, signed in to GitHub Copilot and
> also without a GitHub sign-in. Visual Studio is not tested; that section is based on
> Microsoft's announcements.

Only chat, agent mode and Copilot's utility requests use your model. Inline
suggestions (completions), embeddings and semantic search still go to GitHub and need a
GitHub account and network access to it. The gateway does not see that traffic.

## Before you start

1. Install `agw-token` and sign in once, as for any other harness.
2. Start the proxy at login, with your gateway (add the flags that select your profile
   or provider, as for `agw-token login`):

   ```sh
   agw-token proxy install --gateway https://gateway.example.com
   ```

3. Print the local key; it goes into the file below:

   ```sh
   agw-token proxy key
   ```

## VS Code

VS Code 1.122 or later. The **Custom Endpoint** provider is configured in
`chatLanguageModels.json` in your VS Code user folder:

| System | File |
|---|---|
| Windows | `%APPDATA%\Code\User\chatLanguageModels.json` |
| macOS | `~/Library/Application Support/Code/User/chatLanguageModels.json` |
| Linux | `~/.config/Code/User/chatLanguageModels.json` |

Add this group to the array in that file, with the output of `agw-token proxy key` in
place of the placeholder. **Chat: Open Language Models (JSON)** opens the file.

```json
[
  {
    "name": "Agent Gateway",
    "vendor": "customendpoint",
    "apiType": "messages",
    "models": [
      {
        "id": "claude-sonnet-5",
        "name": "Claude Sonnet (gateway)",
        "url": "http://127.0.0.1:18484",
        "toolCalling": true,
        "vision": true,
        "maxInputTokens": 200000,
        "maxOutputTokens": 64000,
        "requestHeaders": { "x-api-key": "<output of agw-token proxy key>" }
      }
    ]
  }
]
```

The model then shows up in the chat model picker.

- The URL has no [marker](proxy.md#signing-in) with the harness's name, because nobody has
  checked yet that Copilot keeps a path in it. The proxy goes by the `User-Agent` instead.
- The key goes in `requestHeaders`, not in `apiKey`. VS Code reads `apiKey` only as a
  reference to its own secret storage, which no file or script can fill: with a key
  typed there it sends an empty key, and the chat fails with the proxy's message
  "missing or wrong local key". VS Code refuses `authorization` and `api-key` in
  `requestHeaders`; `x-api-key` passes, and the proxy reads the key from it whatever the
  API format.
- The file now holds the local key, so make it readable only by you (`chmod 600`). The
  key only opens the proxy on your own machine; it is not a gateway credential.
- `id` is the model name as the gateway knows it, for example `claude-haiku` in the
  [minimal gateway setup](agent-gateway.md). A gateway that serves `claude-sonnet-*`
  answers 404 for `claude-sonnet`; use a full name such as `claude-sonnet-5`. Set the
  token limits and `vision` to match the model.
- `apiType` is the API format the gateway serves for that model: `messages` (Anthropic),
  `chat-completions` (OpenAI, the default) or `responses`. VS Code appends `/v1/messages`,
  `/v1/chat/completions` or `/v1/responses` to `url`. A model can set its own `apiType`,
  so one group can hold Claude and Gemini models.
- Use `messages` for Claude models. With `chat-completions` Copilot sends `temperature`
  and `top_p`, which newer Claude models refuse ("temperature is deprecated for this
  model"), unless the gateway
  [drops them](agent-gateway.md#dropping-sampling-parameters-for-claude).
  `chat-completions` works for Gemini models. `responses` only works if the gateway
  serves the Responses API for the model; agentgateway does not convert it for Claude
  on Vertex AI.
- Start a new chat when you switch to a Gemini model. Gemini refuses a conversation
  whose earlier tool calls were made by another model or through another API format
  ("Function call is missing a thought_signature").
- No GitHub sign-in is needed for chat with your own model: choose **Continue without
  Signing In** when VS Code offers to sign in.
- When you are signed in to Copilot, the model picker opens on the **Copilot** tab, which
  lists only Copilot's own models. Yours is on the tab next to it; the search icon in
  the picker finds it by name too.

The [setup generator](https://agw-token.nversion.dk/) writes this file, and
[Deploying with an MDM](mdm.md#deploying-the-copilot-settings) shows how to write
it for each user with `agw-token setup copilot`.

## Visual Studio

Visual Studio 2026 has **Bring Your Own Model** in preview, for the new Agent mode
(from 18.10). Of its providers, only **OpenAI** and **Ollama** take a custom URL, so the
gateway must serve OpenAI chat completions for the model. In the chat window's model
picker choose **Add model provider**, then OpenAI, and enter:

- **URL:** `http://127.0.0.1:18484/v1`
- **API key:** the output of `agw-token proxy key`
- **Model:** the model name as the gateway knows it

Microsoft has not documented which header carries the key or whether an `http` URL is
accepted, and one user reported that an `http` URL was refused as badly formatted. If
that happens, there is no workaround yet: the proxy does not serve HTTPS.

## Signing in

The proxy opens the browser when it needs a new sign-in and holds Copilot's request for
up to 25 seconds; see [Signing in](proxy.md#signing-in). Copilot's own request timeout
is not documented, so sign in from a terminal (`agw-token login`) before you start work,
and retry the chat message if the first one fails with "sign-in required".
