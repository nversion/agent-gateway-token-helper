# GitHub Copilot

Copilot chat and agent mode can use models of your own ("bring your own key") through a
base URL and a static API key. They cannot run a command for the credential, so they go
through the [local proxy](proxy.md): Copilot sends its requests to
`http://127.0.0.1:18484` with the proxy's local key, and the proxy forwards them to the
gateway with your ID token. The [setup generator](https://agw-token.nversion.dk/) fills
in the files below.

> **Not yet tested against a gateway.** This page is based on the VS Code documentation
> and source as of VS Code 1.122 and on Microsoft's announcements for Visual Studio.
> Report what you find.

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

3. Print the local key; you paste it into Copilot below:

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

The command **Chat: Manage Language Models** opens it too. The file is a JSON array of
provider groups; add this group:

```json
[
  {
    "name": "Agent Gateway",
    "vendor": "customendpoint",
    "apiKey": "${input:agwProxyKey}",
    "apiType": "messages",
    "models": [
      {
        "id": "claude-sonnet",
        "name": "Claude Sonnet (gateway)",
        "url": "http://127.0.0.1:18484",
        "toolCalling": true,
        "vision": true,
        "maxInputTokens": 200000,
        "maxOutputTokens": 64000
      }
    ]
  }
]
```

- `id` is the model name as the gateway knows it, for example `claude-haiku` in the
  [minimal gateway setup](agent-gateway.md). Set the token limits and `vision` to match
  the model.
- `apiType` is the API format the gateway serves for that model: `messages` (Anthropic),
  `chat-completions` (OpenAI, the default) or `responses`. VS Code appends `/v1/messages`,
  `/v1/chat/completions` or `/v1/responses` to `url`. The proxy accepts the key in the
  header each format uses (`x-api-key` or `Authorization: Bearer`).
- `apiKey` cannot hold the key itself: VS Code reads it from its secret storage, and a
  literal value in the file does not work. When VS Code asks for `agwProxyKey`, paste the
  output of `agw-token proxy key`. If it does not ask, add a **Custom Endpoint**
  provider through **Chat: Manage Language Models**, which asks for the key and stores
  it, and then copy the `models` entry into the group it writes.

The model then shows up in the chat model picker.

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
