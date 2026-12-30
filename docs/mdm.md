# Deploying with an MDM

This page is for the administrator who rolls the helper and Claude Desktop out to a
fleet with Intune, Jamf, Group Policy or another device manager. It covers what to
deploy, how each MDM takes the files, and the network rule that most often breaks Claude
Desktop afterwards. The per-harness guides explain what the files contain; the
[setup generator](https://agw-token.nversion.dk/) produces them.

Deploy in this order, so users open Claude Desktop for the first time and land in the
gateway configuration:

1. A machine-wide `agw-token.json` with the gateway and provider, in the helper's
   [install directory](#deploying-the-helper).
2. The helper installer: the `.msi` or `.pkg` from the
   [releases page](https://github.com/nversion/agent-gateway-token-helper/releases).
3. The harness settings, with [`agw-token setup`](#configuring-the-harnesses). The
   installer can run it. Claude Desktop on macOS needs a
   [configuration profile](#macos-1) instead.
4. The network allowances below.
5. Claude Desktop itself, following Anthropic's
   [Deploy with MDM](https://claude.com/docs/third-party/claude-desktop/mdm) page.

## Network: Claude Desktop downloads Claude Code

Claude Desktop does not ship with Claude Code. It downloads the Claude Code binary and
the Cowork workspace bundle from `downloads.claude.ai` at first start and after most
updates, and chats and tasks cannot start until it has. Allow the Claude Desktop
process, not only browsers, to reach that host. With the gateway provider the full set
of hosts is `downloads.claude.ai`, the gateway, and the identity provider the helper
signs in with (`login.microsoftonline.com` for Entra ID; `accounts.google.com` and
`oauth2.googleapis.com` for Google). Anthropic's
[Telemetry and egress](https://claude.com/docs/third-party/claude-desktop/telemetry#required-egress-paths)
page lists the hosts that other settings add.

### Microsoft Defender for Cloud Apps

Microsoft Defender for Cloud Apps (formerly Microsoft Cloud App Security) pushes every
app tagged **Unsanctioned** in Cloud Discovery to the devices as a block indicator, which
network protection enforces for all processes. The block covers every domain of the
app, so an **Unsanctioned** tag on Claude or Anthropic, set by hand or by an app
discovery policy, blocks `downloads.claude.ai` and with it Claude Desktop, even when the
model traffic goes to your own gateway. A Defender administrator lifts it in the
[Microsoft Defender portal](https://security.microsoft.com):

1. Under **Cloud apps > Cloud discovery > Discovered apps** (or **Cloud app catalog**),
   find the Claude entry and remove the **Unsanctioned** tag. Changes take up to three
   hours to reach devices. See Microsoft's
   [Govern discovered apps](https://learn.microsoft.com/en-us/defender-cloud-apps/mde-govern).
2. If an app discovery policy applied the tag, exclude the app from the policy or
   change its risk threshold, or the next policy run tags it again.
3. Under **Settings > Endpoints > Indicators > URLs/Domains**, remove any block entry for
   `downloads.claude.ai`, `claude.ai` or `anthropic.com`, or add `downloads.claude.ai`
   with the action **Allow**, which wins over warn and block indicators. Sanctioning an
   app creates no allow indicator by itself. See
   [Create indicators for IPs and URLs/domains](https://learn.microsoft.com/en-us/defender-endpoint/indicator-ip-domain).
4. Have the user restart Claude Desktop and start a new chat, which repeats the
   download.

#### Scoping the allowance

The allowance can be as narrow as one hostname for one set of devices, but not narrower:

- **Per hostname:** keep the **Unsanctioned** tag on Claude, so `claude.ai`,
  `api.anthropic.com` and the other Anthropic hosts stay blocked, and add the **Allow**
  indicator for `downloads.claude.ai` alone. Allow wins over the block the tag created,
  and covers only that host.
- **Per device group:** every indicator has a **Scope** that selects Defender for
  Endpoint device groups, and the **Unsanctioned** tag can be limited with a scoped
  profile under **Settings > Cloud apps > App tags > Scoped profiles**. Scope the tag
  through a scoped profile, not by editing the indicator it created, which Defender for
  Cloud Apps overwrites.
- **Per user:** not directly. Device groups are built from device properties (name,
  domain, OS, tags), never from the signed-in user. To follow a user group, set the
  Defender device tag (the `Group` string value under
  `HKLM\SOFTWARE\Policies\Microsoft\Windows Advanced Threat Protection\DeviceTagging`)
  with an Intune configuration profile assigned to that Entra group, build a device
  group on the tag, and scope the **Allow** indicator to it.

Where the organization cannot allow `downloads.claude.ai`, Anthropic publishes an
[offline installer](https://claude.com/docs/third-party/claude-desktop/installation#offline-installation)
with both components built in. Pair it with `disableAutoUpdates` and
`modelCatalogEnabled` set to `false` in the managed settings, and distribute each new
version yourself.

## Deploying the helper

The installers are signed, install for every user of the machine and replace an older
version in place; see the [Windows installer](configuration.md#windows-installer) and
[macOS installer](configuration.md#macos-installer) sections. Tokens stay per user in
the Keychain or DPAPI, so nothing on the device holds a shared credential.

### Windows

**Intune:** add the `.msi` as a line-of-business app under **Apps > All apps > Create >
Windows > Line-of-business app**. Intune reads the install context (per machine) and
version from the package and installs silently, so no command-line arguments are
needed. To update, open the app's properties and select the newer `.msi` under
**App information**; the package replaces the installed version. The same `.msi` also
works as a Win32 app (`.intunewin`), with `msiexec /i agw-token-<version>-windows-<arch>.msi /qn`
as the install command and `agw-token.exe` in `C:\Program Files\Agent Gateway helper`
as the detection rule. Microsoft's page:
[Add a Windows line-of-business app](https://learn.microsoft.com/en-us/intune/intune-service/apps/lob-apps-windows).

**Group Policy:** assign the `.msi` from a share under **Computer Configuration >
Policies > Software Settings > Software installation**. It installs at the next startup.

**Machine-wide settings:** an `agw-token.json` in the install directory configures every
user of the machine (see [Where settings come from](configuration.md#where-settings-come-from)).
Intune cannot place a file by itself: write it from a PowerShell script under **Devices >
Scripts and remediations**, run in the system context, or add it to a Win32 app's
install command. Group Policy Preferences can copy it under **Computer Configuration >
Preferences > Windows Settings > Files**.

The installer adds its directory to the system `PATH`, which processes started before
the install do not see until they restart. Claude Desktop uses the full path from its
settings and is not affected.

### macOS

**Jamf Pro:** upload the `.pkg` under **Settings > Computer Management > Packages**, then
create a policy under **Computers > Policies** with a **Packages** payload that installs
it, and scope it. The package is Developer ID signed and notarized, so there is no
Gatekeeper prompt. A newer version is a new package in the same policy; the fixed
package identifier `dk.nversion.agw-token` lets it replace the old files.

**Intune:** Intune's **macOS app (PKG)** and line-of-business app types detect a
successful install through the bundle identifiers of applications in the package. This
package installs command-line tools and no application bundle, so it can report as not
installed although it is. Deploy it from a shell script under **Devices > macOS > Scripts**
instead, which also verifies the download against the release checksums:

```sh
#!/bin/sh
set -eu
version=1.2.3
arch=$([ "$(uname -m)" = arm64 ] && echo arm64 || echo amd64)
base="https://github.com/nversion/agent-gateway-token-helper/releases/download/v$version"
cd "$(mktemp -d)"
curl -fsSLO "$base/agw-token-$version-darwin-$arch.pkg"
curl -fsSLO "$base/SHA256SUMS"
shasum -a 256 --check --ignore-missing SHA256SUMS
installer -pkg "agw-token-$version-darwin-$arch.pkg" -target /
```

Run it as root, once per device, and change the version to upgrade. Other Apple MDMs
(Kandji, Mosyle, Workspace ONE) install a signed `.pkg` through their custom package or
custom app feature. Use the `arm64` package on Apple Silicon; the `amd64` package also
installs there but runs through Rosetta.

**Machine-wide settings:** a `agw-token.json` in `/usr/local/bin` configures every user.
Deploy it with the same script, or with your MDM's file or script feature, owned by
root and world-readable.

### Linux

Extract the tarball into `/usr/local/bin` with your configuration management, or build a
distribution package from it. There is no signed package.

## Configuring the harnesses

[`agw-token setup`](configuration.md#setting-up-harnesses) writes the harness settings
described in the rest of this page. With `--system` it configures every user of the
device and reads the gateway and provider from the machine-wide `agw-token.json`:

```json
{
  "profiles": {
    "default": {
      "provider": "entra",
      "tenant": "contoso.onmicrosoft.com",
      "gateway": "https://gateway.example.com"
    }
  }
}
```

```sh
# As root or SYSTEM, once per device
agw-token setup claude-desktop,claude-code,codex,proxy --system

# As each user, for the harnesses whose settings hold the user's own key
agw-token setup copilot --user --copilot-model claude-sonnet-5
```

| Harness | `--system` on Windows | macOS | Linux |
|---|---|---|---|
| `claude-desktop` | Yes | No, use a [configuration profile](#macos-1) | Yes |
| `claude-code` | Yes, users cannot override it | Yes | Yes |
| `codex` | Yes, as defaults a user can override | Yes | Yes |
| `antigravity` | Yes | Yes, but the [desktop app stops working](#deploying-the-antigravity-settings) | The same |
| `proxy` | Yes | Yes | Yes |
| `copilot`, `gemini-cli` | No, run it [as each user](#deploying-the-copilot-settings) | No | No |

- Name the harnesses rather than using `all`: `all` includes `antigravity`, and grows
  when a new version supports more.
- A harness in the list that cannot be configured this way is an error, and nothing is
  written.
- Running it again changes only what differs, so run it after every upgrade. After an
  upgrade to 1.2.0 this adds the marker that lets the
  [sign-in page](configuration.md#how-the-caller-is-named) name the harness. When you deploy
  the files yourself, upgrade agw-token on every device first: an older version rejects
  `--harness`, and the harness then gets no token.
- `--dry-run` shows what it would write, and `--remove` takes it out again.
- `--system` settings make no user sign in. Each user signs in when a harness first runs
  the helper.

### From the Windows installer

Give the `.msi` the list in the public property `AGW_SETUP`:

```bat
msiexec /i agw-token-1.2.3-windows-amd64.msi AGW_SETUP=claude-desktop,claude-code,codex,proxy /qn
```

It runs `agw-token setup <list> --system` at the end of the install, or of an upgrade.

- **Put `agw-token.json` in `C:\Program Files\Agent Gateway helper` first,** creating the
  folder if needed. Without a gateway the setup fails.
- **A failed setup fails the install** with error 1603, and Windows undoes it: a first
  install leaves nothing behind, and a failed upgrade keeps the old version and its
  settings. The installer log does not say why. To find out, install without the
  property and run `agw-token setup <list> --system` from an elevated prompt.
- **Run `msiexec` as SYSTEM, as an MDM does, or from an elevated prompt.** From an
  ordinary prompt Windows leaves the property out after asking for administrator rights.
  It is also ignored on a repair.
- **It is not remembered.** An upgrade without it leaves the settings as they are, which
  is fine unless the new version writes something new, as 1.2.0 does.
- **Uninstalling removes the settings,** also when they were written by running the
  command. An MDM that upgrades by uninstalling the old version has to pass the property
  every time.
- Use either `proxy` in this list or [`AGW_PROXY_AUTOSTART=1`](#proxy-at-login-on-windows),
  not both.

### From the macOS installer

A `.pkg` takes no options, so it reads the list from a preference: the key `setup` in the
domain `dk.nversion.agw-token`. Deliver it before the package, in a configuration
profile (Jamf's **Application & Custom Settings**, Intune's **Preference file**) with this
content:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>setup</key>
	<string>claude-code,codex,proxy</string>
</dict>
</plist>
```

Without an MDM profile, `sudo defaults write /Library/Preferences/dk.nversion.agw-token
setup claude-code,codex,proxy` does the same. The package then runs
`agw-token setup <list> --system` at every install and upgrade. `agw-token.json` has to be
in `/usr/local/bin` by then. If the setup fails, the installer reports a failure but the
helper stays installed; `/var/log/install.log` has the message. An MDM that deploys the
package from a script can run `/usr/local/bin/agw-token setup <list> --system` after
`installer` instead.

### Checking and repairing with Intune

`--check` changes nothing and exits 1 when something differs, which is what an Intune
[remediation](https://learn.microsoft.com/en-us/intune/intune-service/fundamentals/remediations)
expects from its detection script. Run both in the system context, in 64-bit PowerShell:

```powershell
# Detection
& "C:\Program Files\Agent Gateway helper\agw-token.exe" setup claude-desktop,claude-code,codex --system --check
exit $LASTEXITCODE
```

```powershell
# Remediation
& "C:\Program Files\Agent Gateway helper\agw-token.exe" setup claude-desktop,claude-code,codex --system
exit $LASTEXITCODE
```

## Starting the proxy at login

Harnesses that only take a static API key, such as [GitHub Copilot](copilot.md) and
[Gemini CLI](gemini-cli.md), go through the [local proxy](proxy.md). Each user can turn
it on with `agw-token proxy install`. To turn it on for every user of a device instead,
run `agw-token setup proxy --system`, or deploy the entry it writes yourself as below,
together with a machine-wide `agw-token.json` that sets `gateway`
([example](#configuring-the-harnesses)).

The entry runs `agw-token proxy --tray`, which exits at once and shows nothing for users
with no `gateway` configured, so it is harmless on devices or accounts that do not use
the proxy. If a user also has their own entry, the second proxy to start sees the first
on the port and exits.

### Proxy at login on Windows

Install the `.msi` with the public property `AGW_PROXY_AUTOSTART=1`:

```bat
msiexec /i agw-token-1.2.3-windows-amd64.msi AGW_PROXY_AUTOSTART=1 /qn
```

In Intune, put `AGW_PROXY_AUTOSTART=1` in the line-of-business app's
**Command-line arguments**, or in the Win32 app's install command. The MSI then adds the
value `dk.nversion.agw-token.proxy` under `HKLM\Software\Microsoft\Windows\CurrentVersion\Run`,
which runs `"C:\Program Files\Agent Gateway helper\agw-tokenw.exe" proxy --tray` at
every login, and removes it on uninstall. The installer does not remember the property:
pass it again with every upgrade, or the upgrade removes the value.

To manage the value yourself instead, for example with Group Policy Preferences, create
that registry value as a string with that command.

### Proxy at login on macOS

Use `agw-token setup proxy --system`, or deploy a LaunchAgent with your MDM's file or
script feature, as `/Library/LaunchAgents/dk.nversion.agw-token.proxy.plist`, owned by
`root:wheel` with mode `644`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>dk.nversion.agw-token.proxy</string>
	<key>ProgramArguments</key>
	<array>
		<string>/usr/local/bin/agw-token</string>
		<string>proxy</string>
		<string>--tray</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
```

It takes effect at the next login. This is the same entry `agw-token proxy install`
writes for one user, under the same label, so a user's own entry and the machine-wide
one never run side by side. A user who chooses **Quit** stops the proxy until the next
login.

### Proxy at login on Linux

Install a desktop entry as `/etc/xdg/autostart/dk.nversion.agw-token.proxy.desktop`:

```ini
[Desktop Entry]
Type=Application
Name=Agent Gateway proxy
Exec=/usr/local/bin/agw-token proxy --tray
Terminal=false
NoDisplay=true
X-GNOME-Autostart-enabled=true
```

A user's own `~/.config/autostart` file of the same name, written by
`agw-token proxy install`, takes precedence over it.

## Deploying the Claude Desktop settings

On Windows and Linux `agw-token setup claude-desktop --system` writes these settings. On
macOS, or to manage them with your own tools, deploy the files.

The [Claude Desktop guide](claude-desktop.md) and the
[setup generator](https://agw-token.nversion.dk/) give you a `.reg` file for Windows, a
`.mobileconfig` and a bare `.plist` for macOS, and a JSON file for Linux. Anthropic's
own configuration window can also export the same formats plus an ADMX template and a
profile manifest; see [Export the profile](https://claude.com/docs/third-party/claude-desktop/mdm#2-export-the-profile).

### Windows

Claude Desktop reads string and DWORD values directly under
`HKLM\SOFTWARE\Policies\Claude` (every user) or `HKCU\SOFTWARE\Policies\Claude` (one
user). Any value under `HKLM` makes the app ignore `HKCU` entirely, so deploy the whole
configuration to one hive, and never as `REG_EXPAND_SZ` or in a subkey, which the app
cannot read.

**Group Policy:** a GPO cannot import a `.reg` file directly. Either create the values as
registry items under **Computer Configuration > Preferences > Windows Settings >
Registry** (the Registry Wizard can read them from a machine where you imported the
file), or add the ADMX template exported by Claude Desktop to the central store and set
the values under **Administrative Templates**.

**Intune:** the simplest route is a PowerShell script under **Devices > Scripts and
remediations** that runs `reg import claude-gateway.reg` in the system context with the
64-bit host; a remediation script can also check the values on each run. The alternative
with reporting in the admin center is ADMX ingestion: import Claude Desktop's exported
ADMX template under **Devices > Configuration > Import ADMX**, then set the values in a
configuration profile of type **Imported Administrative templates**. User-targeted
assignments write to `HKCU`, so assign to devices for machine policy.

### macOS

The settings live in the `com.anthropic.claudefordesktop` preference domain, delivered
as a configuration profile at the computer level. The `.mobileconfig` from the generator
wraps the `.plist` in a profile with `PayloadScope` set to `System`.

**Jamf Pro:** upload the `.mobileconfig` under **Computers > Configuration Profiles >
Upload**. Jamf maps the payload to its own editor and may drop keys it does not know; if
the profile appears empty after upload, create it with the **Application & Custom
Settings** payload instead, choose **Upload**, enter the preference domain
`com.anthropic.claudefordesktop` and upload the bare `.plist`.

**Intune:** under **Devices > Configuration > Create > New policy > macOS**, either choose
**Templates > Custom** and upload the `.mobileconfig` with the device deployment
channel, or choose **Templates > Preference file**, enter the preference domain and
upload the `.plist`. Microsoft's page:
[Add preference file settings to macOS devices](https://learn.microsoft.com/en-us/intune/intune-service/configuration/preference-file-settings-macos).

**Kandji, Mosyle, Workspace ONE** and other Apple MDMs take the `.mobileconfig` as a
custom profile.

### Linux

Place `managed-settings.json` in `/etc/claude-desktop/` with your configuration
management. The file and directory must be owned by root, not symlinks and not writable
by anyone else, or Claude Desktop ignores them.

## Deploying the Codex settings

`agw-token setup codex --system` adds the gateway to Codex's system `config.toml` and
keeps the rest of the file. To deploy it yourself, put the [Codex guide](codex.md)'s
`config.toml` there unchanged, writable by administrators only:

| System | File |
|---|---|
| macOS, Linux | `/etc/codex/config.toml` |
| Windows | `%ProgramData%\OpenAI\Codex\config.toml` |

These are defaults: a user's own `config.toml` and the command line win over them, so a
user who has chosen another `model_provider` keeps it. Tested on Windows with Codex
0.180.0.

Don't use `managed_config.toml` for this. OpenAI calls it legacy in its
[Managed configuration](https://learn.chatgpt.com/docs/enterprise/managed-configuration)
page, and Codex on Windows has ignored it
[since August 2026](https://github.com/openai/codex/pull/38947).

Codex reads the settings at startup, so users restart it after a change.

## Deploying the Antigravity settings

Antigravity's CLI and editor extensions read the gateway from a machine-wide
`admin_settings.json`, which users cannot override and which may name `agw-token` as
the key helper. The [Antigravity guide](antigravity.md#deploying-to-every-user) shows
the file; Google's
[Configure an enterprise gateway for Antigravity](https://docs.cloud.google.com/gemini/enterprise/docs/ai-developer-tools/deploy-enterprise-gateway)
page documents it, without the helper.

The file switches every Antigravity product on the device from Google sign-in to the
gateway. The desktop app runs no key helper, so with this file it calls the gateway
without a credential and stops working (seen with version 2.43.1). Leave the file off
devices where the desktop app must keep working.

`agw-token setup antigravity --system` writes the file on macOS and Linux and the
environment variables on Windows. To deploy them yourself:

**macOS:** place the file at
`/Library/Application Support/Antigravity/admin_settings.json`, owned by root and
world-readable, with the helper's full path (`/usr/local/bin/agw-token --harness antigravity`). Deploy it
with a Jamf policy script or an Intune shell script under **Devices > macOS > Scripts**.
Tested with Antigravity CLI 1.6.5 and the VS Code extension 1.14.0.

**Linux:** the same file at `/etc/antigravity/admin_settings.json`, with your
configuration management. Not tested.

**Windows:** Antigravity CLI 1.6.5 ignores the key helper in
`%ProgramData%\Antigravity\admin_settings.json`, so set two machine environment
variables instead: `AGY_LLM_GATEWAY_URL` with the gateway's URL and
`AGY_LLM_GATEWAY_API_KEY_HELPER` with the quoted full path of `agw-token.exe`, followed by `--harness antigravity`. Use Group
Policy Preferences under **Computer Configuration > Preferences > Windows Settings >
Environment**, or an Intune PowerShell script in the system context that calls
`[Environment]::SetEnvironmentVariable(name, value, "Machine")`. Users sign out and in
again before apps see them. Not tested.

Antigravity reads these settings at startup, so users restart it after a change.

## Deploying the Copilot settings

VS Code has no machine-wide file for Copilot's own models, and the proxy's local key is
different for every user, so `agw-token setup copilot` has to run once as each user. It
creates the key if needed and adds the gateway's model to the
[Copilot guide](copilot.md#vs-code)'s `chatLanguageModels.json`, beside any models the
user has added. Set up the [proxy at login](#starting-the-proxy-at-login) as well.
`agw-token setup gemini-cli` works the same way for [Gemini CLI](gemini-cli.md).

**macOS and Linux:** a Jamf policy with the **Login** trigger that runs the script as the
logged-in user, or an Intune shell script with **Run script as signed-in user**:

```sh
#!/bin/sh
# Run as the user, not as root.
exec /usr/local/bin/agw-token setup copilot --user --copilot-model claude-sonnet-5
```

**Windows:** an Intune PowerShell script with **Run this script using the logged on
credentials**:

```powershell
& "C:\Program Files\Agent Gateway helper\agw-token.exe" setup copilot --user --copilot-model claude-sonnet-5
exit $LASTEXITCODE
```

Deploy the script again with another model name to change it.

The file with a key in a request header is tested with VS Code 1.151 on macOS. The
scripts have not been run through an MDM. Two things to know:

- A user signed in to GitHub Copilot sees the gateway models on a second tab of the
  model picker, beside Copilot's own models. This file adds models; it does not remove
  Copilot's. Restricting those is done in the organisation's Copilot policies on GitHub.
- If users turn on Settings Sync, check whether this file is synced: the key is only
  valid on the machine it was written on. Not tested.

## Checking a device

On the device, confirm the helper and its configuration first:

```sh
agw-token version
agw-token setup claude-code,codex --system --check
agw-token status --provider entra --tenant contoso.onmicrosoft.com
```

`status` prints the configuration files in use. On macOS,
`sudo profiles show -type configuration` lists the installed profiles, and
`defaults read /Library/Managed\ Preferences/com.anthropic.claudefordesktop` prints the
managed values. On Windows, `reg query HKLM\SOFTWARE\Policies\Claude` prints them.

In Claude Desktop, **Help > Troubleshooting > Generate Diagnostic Report** writes a zip
whose `managed-config.txt` shows where each setting was read from, and the configuration
window opens read-only when a managed profile is in effect. The sign-in screen offers
Claude Desktop on 3P when the settings were read. If the app shows the standard sign-in
instead, the settings did not reach it; if it signs in but chats fail, check the
download host above.
