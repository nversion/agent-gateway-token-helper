# Editor setup

Nothing here is required: `scripts/linting.sh` and `go test` are what CI runs (see
[DEVELOPMENT.md](DEVELOPMENT.md)). This is a working VS Code setup to copy from. The
repository ignores `.vscode/`, so the files you create there stay local and you can
change them freely.

Users of other editors can take the gopls settings and the commands from the tasks
and launch configurations below.

## Extension

Install the [Go extension](https://marketplace.visualstudio.com/items?itemName=golang.go)
(`golang.go`). To have VS Code suggest it, create `.vscode/extensions.json`:

```jsonc
{
    "recommendations": [
        "golang.go"
    ]
}
```

## Settings

`.vscode/settings.json`:

```jsonc
{
  "editor.formatOnSave": true,
  "[go]": {
    "editor.defaultFormatter": "golang.go"
  },
  "gopls": {
    "ui.semanticTokens": true,
    "staticcheck": true,
    "analyses": {
      "shadow": true,
      "unusedparams": true
    },
    "local": "github.com/nversion/agent-gateway-token-helper"
  },
  "go.formatTool": "goimports",
  "go.lintTool": "golangci-lint",
  "go.lintOnSave": "workspace",
  "go.testFlags": [
    "-v"
  ],
  "go.buildTags": "integration"
}
```

These match what CI checks, so keep them if you use gopls:

- `gopls.local` and `go.formatTool`: imports in three groups (stdlib, third-party, this
  module), as goimports enforces in `.golangci.yml`.
- `go.lintTool`: the same linter and config as `scripts/linting.sh`.
- `go.buildTags`: without `integration`, gopls reports the files in `test/` as excluded.

The rest is preference. `shadow` and `unusedparams` are not part of the CI lint set, so
they show warnings that CI does not.

## Tasks

`.vscode/tasks.json` has two tasks:

- `fake-oidc` runs the fake identity provider (`cmd/fake-oidc`) on `127.0.0.1:9999` in
  the background. The fake IdP launch configurations start it themselves.
- `proxy: test requests` sends requests through a running
  `agw-token proxy: fake IdP` the ways the harnesses do.

```jsonc
{
  "version": "2.0.0",
  "tasks": [
    {
      // Background fake IdP for the "agw-token: fake IdP" launch configurations.
      // The task counts as ready once the server logs its issuer. The echo
      // matches beginsPattern at once: VS Code gives up on a background task
      // that shows no sign of starting within 5 seconds, and "go run" prints
      // nothing while it compiles.
      "label": "fake-oidc",
      "type": "shell",
      "command": "echo 'fake-oidc: building'; exec go run ./cmd/fake-oidc --addr 127.0.0.1:9999 --ttl 10m --rotate-refresh-tokens",
      "options": { "cwd": "${workspaceFolder}" },
      "isBackground": true,
      "presentation": { "reveal": "silent", "panel": "dedicated" },
      "problemMatcher": {
        "owner": "fake-oidc",
        // Never matches: the matcher is only here for the background
        // patterns. VS Code drops a pattern without file, line and message
        // groups, and then treats the task as having no matcher at all.
        "pattern": { "regexp": "^__never_matches__(.)(.)(.)$", "file": 1, "line": 2, "message": 3 },
        "background": {
          "activeBegin": true,
          "beginsPattern": "^fake-oidc: building",
          "endsPattern": "issuer: http://"
        }
      }
    },
    {
      // Sends requests through "agw-token proxy: fake IdP" the ways harnesses do:
      // Anthropic (x-api-key), OpenAI (Bearer), Gemini streaming (x-goog-api-key),
      // then one without the key (401) and the status page.
      "label": "proxy: test requests",
      "type": "shell",
      "command": "set -e; key=$(go run ./cmd/agw-token proxy key); u=http://127.0.0.1:18484; set -x; curl -sS -H \"x-api-key: $key\" -d '{}' $u/v1/messages; curl -sS -H \"Authorization: Bearer $key\" -d '{}' $u/v1/chat/completions; curl -sSN -H \"x-goog-api-key: $key\" \"$u/v1beta/models/gemini:streamGenerateContent?alt=sse\"; curl -sS -w ' %{http_code}\\n' $u/v1/messages; curl -sS -H \"x-api-key: $key\" $u/.agw/status",
      "options": {
        "cwd": "${workspaceFolder}",
        "env": { "AGW_HOME": "${workspaceFolder}/build/dev/fake" }
      },
      "problemMatcher": []
    }
  ]
}
```

## Launch configurations

`.vscode/launch.json` debugs `agw-token` against the fake IdP, Google or Entra ID, and
the local proxy against the fake or a real gateway. Each keeps its config, cache and
file-store tokens under `build/dev/<name>`, separate from an installed `agw-token`. The
fake IdP configurations need the `fake-oidc` task above.

```jsonc
{
  // Debug agw-token against Google, Entra ID or the local fake IdP.
  // Each configuration keeps its config, cache and file-store tokens in
  // build/dev/<name> (AGW_HOME), separate from an installed agw-token.
  // The "command", "store" and "output" pickers are asked on launch. With store=auto,
  // macOS shows a Keychain "allow" prompt after each rebuild, because the
  // debug binary is unsigned.
  "version": "0.2.0",
  "configurations": [
    {
      "name": "agw-token: fake IdP",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/agw-token",
      // Starts cmd/fake-oidc on 127.0.0.1:9999 in the background (tasks.json).
      "preLaunchTask": "fake-oidc",
      "console": "integratedTerminal",
      "env": {
        "AGW_HOME": "${workspaceFolder}/build/dev/fake"
      },
      "args": [
        "${input:command}",
        "--issuer",
        "http://127.0.0.1:9999",
        "--client-id",
        "agw-test-client",
        "--store",
        "${input:store}",
        "--output",
        "${input:output}",
        // The fake signs in without a login page, so the browser just shows
        // "Signed in". Add --no-browser to only print the URL.
        "--min-valid",
        "5m"
      ]
    },
    {
      "name": "agw-token: Google",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/agw-token",
      "console": "integratedTerminal",
      "env": {
        "AGW_HOME": "${workspaceFolder}/build/dev/google"
      },
      "args": [
        "${input:command}",
        "--provider",
        "google",
        "--no-account-picker=${input:noAccountPicker}",
        "--store",
        "${input:store}",
        "--output",
        "${input:output}"
      ]
    },
    {
      "name": "agw-token: Entra ID",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/agw-token",
      "console": "integratedTerminal",
      "env": {
        "AGW_HOME": "${workspaceFolder}/build/dev/entra"
      },
      "args": [
        "${input:command}",
        "--provider",
        "entra",
        "--no-account-picker=${input:noAccountPicker}",
        "--store",
        "${input:store}",
        "--output",
        "${input:output}"
      ]
    },
    {
      // The local proxy against the fake IdP, which also plays the gateway at
      // http://127.0.0.1:9999/gateway and echoes who each request came from.
      // Shares its sign-in with "agw-token: fake IdP". Then run the task
      // "proxy: test requests", or point a harness at http://127.0.0.1:18484
      // with the key from "agw-token proxy key" (AGW_HOME as below).
      // With the tray, the icon appears in the menu bar; Quit there or stop here.
      "name": "agw-token proxy: fake IdP",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/agw-token",
      "preLaunchTask": "fake-oidc",
      "console": "integratedTerminal",
      "env": {
        "AGW_HOME": "${workspaceFolder}/build/dev/fake"
      },
      "args": [
        "proxy",
        "--tray=${input:tray}",
        "--issuer",
        "http://127.0.0.1:9999",
        "--client-id",
        "agw-test-client",
        "--store",
        "file",
        "--gateway",
        "http://127.0.0.1:9999/gateway",
        // Short so the cooldown can be tried: cancel a sign-in in the browser,
        // or stop fake-oidc, and the next request gets a 401 at once.
        "--proxy-login-cooldown",
        "1m"
      ]
    },
    {
      // The local proxy against your real gateway with Google or Entra ID.
      // Shares its sign-in with the matching "agw-token: Google/Entra ID" config.
      "name": "agw-token proxy: real gateway",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/agw-token",
      "console": "integratedTerminal",
      "env": {
        "AGW_HOME": "${workspaceFolder}/build/dev/${input:provider}"
      },
      "args": [
        "proxy",
        "--tray=${input:tray}",
        "--provider",
        "${input:provider}",
        "--store",
        "file",
        "--gateway",
        "${input:gateway}"
      ]
    },
    {
      // Debug the fake provider itself. Stop the "fake-oidc" task first if
      // it is running, since both use port 9999.
      "name": "fake-oidc",
      "type": "go",
      "request": "launch",
      "mode": "debug",
      "program": "${workspaceFolder}/cmd/fake-oidc",
      "console": "integratedTerminal",
      "args": [
        "--addr",
        "127.0.0.1:9999",
        "--ttl",
        "10m",
        "--rotate-refresh-tokens"
      ]
    }
  ],
  "inputs": [
    {
      "id": "tray",
      "type": "pickString",
      "description": "Show the menu bar icon?",
      "options": ["true", "false"],
      "default": "true"
    },
    {
      "id": "provider",
      "type": "pickString",
      "description": "Identity provider",
      "options": ["entra", "google"],
      "default": "entra"
    },
    {
      "id": "gateway",
      "type": "promptString",
      "description": "Gateway base URL",
      "default": "https://agw.example.com"
    },
    {
      "id": "noAccountPicker",
      "type": "pickString",
      "description": "Skip the account picker and reuse the browser's signed-in account?",
      "options": ["false", "true"],
      "default": "false"
    },
    {
      "id": "output",
      "type": "pickString",
      "description": "Token output (decoded = header and payload as JSON)",
      "options": [
        "raw",
        "decoded",
        "json",
        "headers"
      ],
      "default": "raw"
    },
    {
      "id": "command",
      "type": "pickString",
      "description": "agw-token command",
      "options": [
        "token",
        "login",
        "status",
        "logout"
      ],
      "default": "token"
    },
    {
      "id": "store",
      "type": "pickString",
      "description": "Token store (auto = Keychain / DPAPI / Secret Service)",
      "options": [
        "file",
        "auto"
      ],
      "default": "file"
    }
  ]
}
```
