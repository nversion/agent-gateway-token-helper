# Other harnesses

Any harness that can run a command to get a credential can use `agw-token` (raw output)
or `agw-token --output headers`. For a harness that only takes a static API key and a
base URL, use the [local proxy](proxy.md); [GitHub Copilot](copilot.md) and
[Gemini CLI](gemini-cli.md) have their own pages. Calls are cheap when the stored token is still valid,
taking a few milliseconds with no network access. Calls sharing the same token cache
key and state directory are serialized, so concurrent token requests reuse the first
successful sign-in. Profile names do not isolate accounts; see
[Shared tokens and account selection](configuration.md#shared-tokens-and-account-selection).

For harnesses that run the command without arguments, configure the helper in any of
these ways:
[an `agw-token.json` next to the binary](configuration.md#where-settings-come-from), a
[binary named after the profile or provider](configuration.md#executable-name) such as
`agw-token-google`, or a [build with a default provider](configuration.md#build-time-default-provider).

Claude Code's `apiKeyHelper` and `headersHelper` are shell commands, so arguments go in
the string. [Claude Desktop](claude-desktop.md#passing-arguments) takes them as
`inferenceCredentialHelperArgs` and [Codex](codex.md#passing-arguments) as `auth.args`,
so all three can select a profile with one installed executable.

Set the harness's credential cache lifetime below `min-valid`; 4 minutes works with
the default 5 minutes. Check its command timeout and sign in from a terminal first if
it cannot wait for browser authentication. The
[setup generator](https://agw-token.nversion.dk/) prints the commands
with the right path and arguments for each platform.
