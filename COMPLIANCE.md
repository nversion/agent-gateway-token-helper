# Compliance overview

This document is for compliance, legal and security reviewers who must decide whether
employees may use AI assistants such as Claude Code, Claude Desktop and Codex. It
describes one way to deploy them: the AI models run on the organization's own Google
Cloud or AWS account, all traffic passes through a gateway the organization operates
([agentgateway](https://agentgateway.dev)), and employees sign in with their normal
corporate account through a small signed program, `agw-token`.

It states what the organization controls itself, what rests on a contract with the cloud
provider, and which risks remain. It is technical guidance, not legal advice. Statements
about vendors' terms and products were checked in December 2026 and change over time;
follow the links and recheck them.

## Why this setup

AI assistants send source code, documents and command output to an AI model as part of
every prompt. An organization that must keep such data in the EU (or another region), or
that has other legal or contractual limits on where data goes and who processes it, meets
three obstacles when employees use the model vendor's own service:

- **Location.** Anthropic's own service has no EU option. Its
  [data residency documentation](https://platform.claude.com/docs/en/build-with-claude/data-residency)
  offers processing in the US or "global" (any location), and storage in the US only.
  Google Cloud and AWS offer the same Claude models on endpoints that process requests
  inside the EU. The gateway also supports Microsoft Azure, but as of 3 December 2026
  Azure does not offer Claude models with EU-only processing (see
  [Data residency](#controls) below).
- **Processor.** Buying from the model vendor adds a new data processor, with its own
  data processing agreement, transfer assessment and vendor review. Most organizations
  have already assessed and contracted with Google Cloud or AWS. When the models are
  served from that account, prompts are processed under the existing contract, and the
  cloud provider states that the model vendor does not receive them (see
  [Data residency](#controls) below).
- **Control and evidence.** With a vendor API key on each laptop, the organization has no
  record of its own of who sent what to which model, and no single place to enforce
  where requests go, who may send them, or how much they may spend.

Training on customer data is *not* what separates the options. Anthropic's
[Commercial Terms](https://www.anthropic.com/legal/commercial-terms) prohibit it
("Anthropic may not train models on Customer Content from Services"), and so do Google
Cloud's terms. The difference is where the data is processed and which company processes
it.

Each part of the setup answers one of these obstacles:

| Part | What it gives the organization |
|---|---|
| Models hosted on Google Cloud or AWS | Processing in regions the organization chooses, under a contract and data processing agreement it already has. No new processor. |
| agentgateway, run by the organization | One control point for all AI traffic. It decides which region and provider each model request goes to, verifies who is asking, checks them against a roster, enforces a spend budget and writes an audit log naming the person. The provider or model can be changed centrally without touching laptops, so the organization is not locked to one vendor. Only the gateway holds cloud credentials. |
| `agw-token` | Sign-in with the corporate account, with the organization's existing multi-factor and access policies. No API keys to hand out, store or rotate; access ends when the account is disabled. The program is open source, signed for Windows and macOS, and installed by the organization's device management (MDM). |
| [Setup generator](https://agw-token.nversion.dk/) and [MDM guide](docs/mdm.md) | The configuration files for each assistant, ready to push by MDM as administrator-owned policy. Every laptop gets the same reviewed settings, and managed settings take precedence over an employee's own. |

What the setup does not do:

- It does not replace the contract. Training, retention and abuse monitoring by the cloud
  provider are governed by that provider's terms, which the organization must read and
  file.
- The location guarantee depends on configuration: the gateway must name an EU endpoint
  for every model, and the cloud account's policies should block the others. The cloud
  providers also offer cheaper "global" endpoints with no location commitment.
- The assistants are still vendor software. They contact their vendor directly for
  updates and, unless turned off, telemetry (see [Harness updates](#harness-updates)).
- The gateway can also route tool connections (Model Context Protocol, MCP) and apply
  further policies. Those features are outside this assessment; enabling them calls for
  a new review (see [agentgateway assessment](#agentgateway-assessment)).

## Alternatives

The simpler route is to buy seats from the vendor. The table shows what each option
gains and gives up compared to this setup, as of 10 December 2026.

| Alternative | For | Against |
|---|---|---|
| Personal plans paid by the employee or expensed (Claude Free, Pro and Max; Copilot Free, Pro and Pro+) | Cheapest and needs no setup. | Consumer terms, not a contract with the organization. Prompts and code are used for model training unless each user opts out ([Anthropic](https://privacy.claude.com/en/articles/10023580-is-my-data-used-for-model-training), [GitHub](https://github.blog/changelog/2026-03-25-updates-to-our-privacy-statement-and-terms-of-service-how-we-use-your-data/)). No EU processing, no central control or log. |
| [Claude Team or Enterprise](https://claude.com/pricing) | No training on the organization's content by default. Nothing to operate. Team is a flat fee per seat (20 to 25 USD a month, or 100 to 125 USD for a premium seat with more usage), which can cost less for heavy users. | Anthropic becomes a new processor. Anthropic documents no EU processing option. Enterprise is 20 USD per seat plus usage at API rates, so it costs more than this setup, not less. |
| [Copilot Business](https://docs.github.com/en/copilot/get-started/plans) on github.com. This is the plan an organization on GitHub Team gets. | No training on customer data. 19 USD per seat a month including 19 USD of usage. GitHub is often a processor already. | No commitment to process in the EU. A different assistant: it does not cover Claude Code, Claude Desktop or Codex. Its [Claude coding agent](https://docs.github.com/en/copilot/concepts/agent-capabilities/about-agents/about-third-party-coding-agents), built on the Claude Agent SDK that Claude Code also uses, comes closest and works on GitHub Team, but it is a public preview that installs an Anthropic GitHub App, and the data residency policy below does not cover preview features. |
| [Copilot with data residency](https://docs.github.com/en/enterprise-cloud@latest/admin/data-residency/github-copilot-with-data-residency) | As Copilot Business, and inference stays in the EU. | Not available on GitHub Team: it needs the GitHub Enterprise plan in its [data residency](https://docs.github.com/en/enterprise-cloud@latest/admin/data-residency/about-github-enterprise-cloud-with-data-residency) variant, which is hosted on a separate `ghe.com` address, so an existing organization on github.com must upgrade and migrate. The policy is off by default, usage costs 10 percent more, preview features are not covered, and only the models on the EU list can be used. For Anthropic that list has Claude Haiku 4.5 and 5.5, Sonnet 5 and 5.5 and Opus 5.5, but not Sonnet 4.6, Opus 4.8 or the Fable models. GitHub does not say which company hosts them in the EU. |

Which Copilot plan an organization can buy follows from its GitHub plan. On GitHub Free
or GitHub Team it is Copilot Business. Copilot Enterprise (39 USD per seat a month) is
sold only with GitHub Enterprise Cloud, and differs from Copilot Business in features
and included usage, not in where data is processed. EU processing comes only with the
data residency variant of GitHub Enterprise Cloud, with either Copilot plan.

Two points decide most cases:

- **Training and location are separate questions.** Only the personal plans train on
  prompts by default. The business plans do not, but apart from Copilot with data
  residency they still process outside the EU. If employees have no approved option,
  personal plans are what they tend to use.
- **Cost.** This setup has no seat fee and pays the cloud provider's list price per
  token, about 10 percent higher on EU endpoints. Anthropic
  [reports](https://code.claude.com/docs/en/costs) an average of 150 to 250 USD per
  developer a month for Claude Code at such rates. The options that bill usage on top of
  the seat (Claude Enterprise, Copilot) cost about the same; only a flat-rate Claude Team
  seat is clearly cheaper, and only for those who stay within its usage limit.

## Terms and overview

A *harness* is the AI assistant application the employee works in: Claude Desktop,
Claude Code, Codex (each as a desktop app, terminal tool or IDE extension) or any other
tool that can run a command to obtain its credential. Harnesses that only accept a
static API key, such as GitHub Copilot chat and Gemini CLI, reach the gateway through
the `agw-token` local proxy instead (see [How it works](#how-it-works)).
Harnesses differ in features, but in this setup they all behave the same way: they send
prompts to the gateway and get their credential from `agw-token`. The rest of this
document says "harness" for any of them.

![Overview of laptops, agw-token, agentgateway, identity provider and model providers](docs/compliance-overview.drawio.svg)

## Summary

- Employees use their harness as normal, but with no vendor API key. `agw-token` signs
  them in with their corporate account (Microsoft Entra ID or Google Workspace) and
  hands the harness a short-lived OpenID Connect ID token.
- Every model request goes over HTTPS to the organization's agentgateway with that token.
  The gateway verifies it, checks the user belongs to the organization and is on an
  explicit roster, enforces a per-person spend budget, logs the request against the user
  and forwards it to the model provider.
- Only the gateway holds cloud credentials. It forwards to models on the organization's
  own cloud account (Google Cloud Vertex AI, AWS Bedrock or Azure AI Foundry) in
  regions the organization chooses. Changing provider or model changes nothing on the
  laptops.
- No new accounts, passwords or API keys are created. Access is granted and revoked in
  the identity provider and the gateway roster.

## Components

| Component | Runs on | Role |
|---|---|---|
| Harness (Claude Desktop, Claude Code, Codex, ...) | Employee laptop | The AI assistant application. Sends prompts, including file contents and tool output, to the gateway. |
| `agw-token` (this repository, MIT) | Employee laptop, installed by MDM | Obtains, stores and refreshes the employee's ID token. Open source; runtime dependencies are the Go standard library and `golang.org/x`, plus `godbus` for the Linux tray icon. |
| `agw-token` local proxy (same program) | Employee laptop, optional, started at login per user | For harnesses that only accept a static API key: listens on `127.0.0.1`, replaces a local key with the employee's ID token and forwards each request to the gateway unchanged. |
| Identity provider | Entra ID or Google Workspace | Authenticates the employee with the organization's normal MFA and Conditional Access policies. |
| agentgateway (open source, Apache 2.0) | Cloud Run or Kubernetes, organization's cloud | Verifies tokens, authorizes, budgets, logs, routes to models. See [agentgateway assessment](#agentgateway-assessment). |
| PostgreSQL | Same region as the gateway | Request log and budget counters. |
| Model provider | Vertex AI, Bedrock or AI Foundry | Inference under the organization's own contract with that cloud provider. |

## How it works

1. **First sign-in.** The harness runs `agw-token`, which opens the system browser at the
   identity provider (OAuth 2.0 authorization code with PKCE, loopback redirect, RFC
   8252). The employee signs in as for any other corporate app. `agw-token` exchanges
   the code directly with the provider over TLS, validates the ID token's issuer,
   audience, expiry and nonce, and stores the tokens in the OS secret store.
2. **Every later request.** The harness caches the token for a few minutes, then asks
   again. `agw-token` prints the stored token while it is valid (no network access), or
   refreshes it silently. The browser only reopens if the refresh fails, for example
   because the account was disabled.
3. **Harnesses with a static API key.** GitHub Copilot chat and Gemini CLI cannot run a
   command for their credential. For them `agw-token proxy` runs on the laptop, on the
   loopback address only, and the harness is configured with its URL and a random
   per-user local key. The proxy checks the key, replaces it with the ID token, and
   forwards the request to the gateway over HTTPS, opening the browser when a sign-in is
   needed. It applies no policy of its own: the gateway checks every request as below.
4. **At the gateway.** Signature checked against the provider's published keys, then
   issuer, audience and expiry; then organization membership (Entra tenant ID, or
   Google hosted domain with `email_verified`); then the user roster; then the budget.
   The request is logged and forwarded with the gateway's own cloud identity.

## Why not static API keys

A long-lived API key on every laptop is a secret to distribute, store and rotate, works
for anyone who copies it until someone notices, and names a key rather than a person
in the logs. Here there is no secret to distribute: the employee signs in with their
normal account, the token expires after about an hour, every request is attributed to a
person, and access is revoked by disabling the account. MFA, Conditional Access and
joiner/leaver processes apply unchanged, and the cloud credentials never leave the
gateway.

## Controls

- **Authentication** is entirely the identity provider's. The helper never sees
  passwords or MFA. Disabling the account stops token refresh; access ends when the
  current token expires (about an hour). Removing the roster entry is immediate.
- **Credentials on the laptop** are the employee's own ID and refresh token, per user,
  in the OS secret store: DPAPI-encrypted file on Windows, login Keychain on macOS,
  Secret Service on Linux (0600 file where no keyring exists). No cloud or AI vendor
  keys exist on laptops. The helper contacts only the identity provider, sends no
  telemetry, and never prints a token in status output.
- **The local proxy**, when used, holds the current ID token in memory and keeps two
  files in the user's own state directory: the local key (owner-only permissions) and a
  log capped at 2 MB of method, path, status and duration per request. It stores no
  request or response content, headers, query strings or tokens. The menu can show the
  token's claims in a dialog; only on Linux without a dialog tool are they written,
  without the signature and so not usable as a credential, to an owner-only file there
  until sign-out or quit. The local key is not
  a gateway credential and is useless on another machine; it stops other users of a
  shared computer from using the proxy as the signed-in employee. The proxy refuses
  requests from web pages (by `Origin` and `Host`), so a website cannot reach the
  gateway through it. It contacts only the identity provider and the configured gateway.
- **What the gateway does not see.** A harness can send some traffic to its vendor
  directly. GitHub Copilot's inline code completions, embeddings and code search go to
  GitHub even when chat uses the gateway, Gemini CLI sends usage statistics to Google
  unless they are turned off, and Antigravity gets its updates from Google and fetches
  web pages from the user's machine. Configure or restrict those in the harness, as the
  [Copilot](docs/copilot.md), [Gemini CLI](docs/gemini-cli.md) and
  [Antigravity](docs/antigravity.md) guides describe.
- **Shared public clients.** For a quick start the helper can use the Azure CLI or
  gcloud public client, so anyone with those CLIs can get a token with the same
  audience. The gateway's tenant/domain pin and roster are therefore mandatory. For
  production, register an organization-owned client; it gets its own Conditional
  Access policies and a unique audience.
- **Data residency.** Prompts travel laptop, gateway, model provider, over TLS, within
  the regions the gateway and models are deployed in. The organization decides those
  regions: the gateway configuration names the region for every model route, so it can
  for example be limited to EU regions only, and the cloud account's own policies can
  enforce the same limit (Google Cloud resource location constraints, AWS Organizations
  region restrictions, Azure Policy allowed locations) so nobody can deploy a route
  elsewhere by mistake. The provider's handling of prompts (training use, retention,
  abuse monitoring) is governed by the organization's contract with that cloud: see
  [Vertex AI](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/data-governance),
  [Bedrock](https://docs.aws.amazon.com/bedrock/latest/userguide/data-protection.html) or
  [Microsoft Foundry](https://learn.microsoft.com/en-us/azure/foundry/responsible-ai/openai/data-privacy).
  This setup adds no processor of its own.
  - *Google Cloud:* the `eu` multi-region endpoint processes requests in EU member
    states only, and Google states that prompts are not shared with the model vendor
    unless the organization opts in. The settings, policies, legal texts and an audit
    script are in [docs/gcp-compliance.md](docs/gcp-compliance.md).
  - *AWS:* an EU
    [geographic inference profile](https://docs.aws.amazon.com/bedrock/latest/userguide/geographic-cross-region-inference.html)
    (model IDs starting with `eu.`) keeps requests within AWS's EU Regions; a profile
    starting with `global.` does not, and should be denied by service control policy.
    AWS's [data protection page](https://docs.aws.amazon.com/bedrock/latest/userguide/data-protection.html)
    states that model providers "don't have access to Amazon Bedrock logs or to customer
    prompts and completions". This repository has no AWS counterpart to the Google Cloud
    guide yet; confirm training and retention in AWS's service terms.
  - *Azure:* agentgateway can route to Microsoft Foundry as well, but as of 3 December
    2026 Azure does not offer Anthropic's Claude models with processing limited to the
    EU. Microsoft's
    [Claude models page](https://learn.microsoft.com/en-us/azure/foundry/foundry-models/concepts/claude-models)
    lists two deployment types: Global Standard (any Azure region) and Data Zone
    Standard for the US only. Azure is therefore not an option for Claude where data
    must stay in the EU. This may change; recheck that page.
- **Logging and budgets.** Each request is attributed to the verified user and group with
  model, token counts, cost and time. Budgets are per person over a rolling 30-day
  window and block when exceeded. The gateway UI is OIDC-protected and read-only;
  configuration and the roster are version-controlled files. Whether prompt and
  response bodies are retained is a separate gateway setting; decide and record it.
- **Supply chain.** Releases are built by CI from a tagged commit, Authenticode-signed
  for Windows (`.msi`), Developer ID-signed and notarized for macOS (`.pkg`), and
  attested with GitHub build provenance. Linux and Windows builds are reproducible from
  source. Deployed and updated by MDM, with machine-wide configuration pinned by an
  administrator-owned file. See [DEVELOPMENT.md](DEVELOPMENT.md#verifying-a-release-against-the-source).

## agentgateway assessment

`agw-token` is covered under Supply chain above. The gateway is a separate open source
project. The facts below are from December 2026; recheck them against its
[repository](https://github.com/agentgateway/agentgateway) and
[security advisories](https://github.com/agentgateway/agentgateway/security/advisories).

- **Licence and governance.** Apache License 2.0, and a Linux Foundation project with a
  public charter and technical steering committee. The source can be reviewed, built and
  forked, and nothing depends on a vendor: there is no licence, hosted service or
  contract in the request path.
- **Maturity.** The proxy is written in Rust, a memory-safe language. About 300
  contributors and a minor release roughly every month, which lowers the risk of
  abandonment and unfixed bugs compared to projects with a few maintainers. It is also
  young (first commit March 2025) and changes quickly.
- **Operational control.** The organization runs it in its own environment, under the
  network, identity, logging, scanning, patching and monitoring controls it already has.
- **Vulnerabilities.** Twelve advisories published, none critical, all fixed in v1.8.0
  or later. Nine concern Model Context Protocol (MCP) routing or the optional Kubernetes
  controller, neither of which this setup uses. Fixes ship in the next minor release,
  not as patches to older ones. Only one advisory has a CVE identifier (CVE-2026-29791,
  fixed in v0.12.0), so a scanner that matches on CVE alone misses the rest.

agentgateway is suitable for this use on these conditions:

1. Run a pinned version in which all published advisories are fixed, and follow new
   releases through the normal patch and change process, roughly monthly.
2. Scan the deployed artifact on every deployment with a scanner that reads GitHub
   advisories as well as CVEs, or subscribe to the project's advisories.
3. Enable only the features in use, require a token on every route, and keep the admin
   interface private.
4. After each deployment, check that requests with no token, an expired token, and a
   valid token from another tenant or domain are rejected.

## Harness updates

The gateway and helper control model access, not the harness binaries. Each harness
has its own update path, and the organization should decide for each one whether MDM
or the vendor's updater owns the installed version. Status at the time of writing:

| Harness | Default behavior | Enterprise control |
|---|---|---|
| Claude Desktop | Checks for updates about every 4 hours and installs them itself. Also downloads a private copy of Claude Code from `downloads.claude.ai`. | Managed setting `disableAutoUpdates` lets MDM own the version (Windows registry under `HKLM\SOFTWARE\Policies\Claude`, macOS profile for `com.anthropic.claudefordesktop`, Linux managed settings file); `autoUpdaterEnforcementHours` bounds the forced restart. MSIX on Windows, signed app bundle on macOS. |
| Claude Code | The native install updates itself in the background from `downloads.claude.ai`. Homebrew, WinGet, apt, dnf and apk installs do not. | Managed settings `autoUpdatesChannel` (`stable` or `latest`), `minimumVersion`, `requiredMinimumVersion` and `requiredMaximumVersion`; `DISABLE_AUTOUPDATER` or `DISABLE_UPDATES` when the organization distributes the binary. Releases have a GPG-signed manifest, Apple and Authenticode code signatures, and signed Linux package repositories. |
| Codex CLI | Does not update itself. Updated by rerunning the installer or the package manager (npm, Homebrew, WinGet). | The installed version is what MDM or the package manager put there. OpenAI's deployment guide pins it with the installer's `-Release` flag or an explicit npm version, packaged as an Intune Win32 app on Windows. |
| Codex app (part of the ChatGPT desktop app) | Built-in updater checks and installs on its own, downloading from `persistent.oaistatic.com`. On Windows the Microsoft Store or Intune can update it as well. | Managed configuration `in_app_updates = false` under `[features]` in `requirements.toml` (`/etc/codex/requirements.toml`, `%ProgramData%\OpenAI\Codex\requirements.toml`, or the `com.openai.codex` macOS profile) turns the updater off. OpenAI offers no version pinning, so MDM or the Store then owns the version. |
| Claude Code VS Code extension | Bundles its own copy of Claude Code; the extension version is the Claude Code version. Updated by VS Code's extension auto-update from the Marketplace. | Reads the same `~/.claude/settings.json` and managed settings as the CLI, so the gateway and helper configuration applies unchanged. Version and updates are governed by VS Code's own policies, below. |
| Codex VS Code extension | Updated by VS Code's extension auto-update from the Marketplace. | Shares the configuration layers of the CLI (`config.toml`, `requirements.toml`), so the same managed configuration applies. Governed by VS Code's policies, below. |
| `agw-token` | Never updates itself and contacts nothing but the identity provider (and, as a local proxy, the gateway). | MDM pushes the signed `.msi` or `.pkg`; see Supply chain above. |

The managed settings that carry the gateway and helper configuration reach every
surface of a harness. Claude Code reads them from `managed-settings.json` in a system
directory, a `com.anthropic.claudecode` macOS profile or the `HKLM\SOFTWARE\Policies\ClaudeCode`
registry key, and applies them in the terminal, the VS Code and JetBrains extensions and
the desktop app's Code tab. Codex reads `requirements.toml` from `/etc/codex`,
`%ProgramData%\OpenAI\Codex` or the `com.openai.codex` profile in the CLI and the IDE
extension alike.

The IDE extensions themselves are governed by VS Code's enterprise policies, delivered
by Group Policy or Intune (registry key `Software\Policies\Microsoft\VSCode`), a macOS
configuration profile, or `/etc/vscode/policy.json`: `AllowedExtensions` limits which
extensions may be installed, `ExtensionsAutoUpdate` and `ExtensionsAutoUpdateDelay`
control extension updates, `ExtensionGalleryServiceUrl` can point at a private gallery,
and `UpdateMode` controls VS Code's own updates.

Update checks and telemetry go to the vendor directly, not through the gateway. Allow or
restrict that egress deliberately, and treat the harness like any other endpoint software
in the patch process.

## Risks

| Risk | Mitigation |
|---|---|
| Any Azure CLI or gcloud user could reach the gateway | Tenant/domain pin and roster on the gateway; own client for production. |
| Refresh token stolen from a laptop | OS secret store, MDM-managed encrypted disks, identity-provider session policies; disable the account to cut refresh. Same exposure as any other OIDC session on the laptop. |
| Employee calls the gateway outside the harness (e.g. `curl`) | By design; roster, budget and logging apply regardless of client. |
| Another process on the laptop uses the local proxy | It needs the per-user local key, readable only by the employee's account; a process running as the employee could equally run `agw-token` itself. Web pages are refused. |
| Sensitive data in prompts | Reaches only the organization's gateway and cloud provider; set usage guidance and decide on body logging. |
| Vulnerability in agentgateway exploited before it is patched | Its cloud identity is limited to model inference; budgets and logging make abuse visible; monthly upgrades as above. |
| Gateway outage | Stateless instances share the database; run more than one. Affects only the harnesses. |
