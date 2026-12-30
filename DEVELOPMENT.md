# Development

This covers building, testing, verifying and releasing `agw-token`. For using it, see
the [README](README.md).

For a VS Code setup (settings, tasks and debug configurations) to copy, see
[EDITOR_SETUP.md](EDITOR_SETUP.md).

## Building

Build and install from source:

```sh
go install github.com/nversion/agent-gateway-token-helper/cmd/agw-token@latest
```

On macOS, build with cgo enabled (the default for native builds) so the Keychain can be
used. A `CGO_ENABLED=0` build falls back to a file store.

`scripts/build.sh <goos> <goarch>` builds the three release variants for a platform the
way CI does: `agw-token`, `agw-token-google` and `agw-token-entra`, into `build/`. For
Windows it also builds `agw-tokenw.exe`: the plain `agw-token` for the GUI subsystem
(`-H windowsgui`), which has no console window. `agw-token proxy install` registers it to
start the proxy at login, since a console program started at login always gets a console
window. It behaves exactly like `agw-token.exe`, but anything it prints is lost, so the
proxy also writes its log file. The script is the only place build flags live. It pins the exact Go version from the `go` line in
`go.mod`, so bumping that line changes every release hash.

```sh
scripts/build.sh darwin arm64
scripts/build.sh windows amd64
```

Linux and Windows builds must stay byte-for-byte reproducible: no cgo, no VCS stamping,
nothing time- or path-dependent in ldflags. CI's `reproducible` job builds them twice and
diffs. macOS needs cgo, for the Keychain and the menu bar icon, and is not reproducible.

The tray icon (`internal/tray`) needs no extra build steps. Windows uses the Win32 API
through `golang.org/x/sys/windows`, Linux talks D-Bus through godbus, and macOS uses
Cocoa through cgo, loading AppKit only when the tray starts. The icons are drawn in Go
at the size each system asks for, so there are no image files, resource compiler or
`.syso` file. A `CGO_ENABLED=0` macOS build runs the proxy without an icon.

`scripts/build-msi.sh` builds the Windows Installer packages with `wixl` from msitools
(`brew install msitools`). The layout, install directory
`C:\Program Files\Agent Gateway helper` and the system `PATH` entry, is in
`packaging/windows/agw-token.wxs`. Never change its `UpgradeCode`: it is how a newer MSI
finds and replaces an installed one. `agw-tokenw.exe` is its own component. The public
property `AGW_PROXY_AUTOSTART=1` installs a machine-wide Run value for it (see
[Deploying with an MDM](docs/mdm.md#starting-the-proxy-at-login)). `wixl` ignores
`Secure="yes"` and `Permanent="no"`, so the script patches both after building, and
checks the component condition and the secure property list with `msiinfo`.

The public property `AGW_SETUP` runs `agw-token setup` from a custom action (see
[Deploying with an MDM](docs/mdm.md#from-the-windows-installer)). It must not become a
secure property, and the actions need explicit `Sequence` numbers; the comments in the
`.wxs` say why, and the script checks both. On macOS,
`packaging/macos/scripts/postinstall` does the same with the list from the preference
`setup` in the domain `dk.nversion.agw-token`.

## Testing and linting

Install Go (the version in `go.mod`) and the `golangci-lint` version pinned in
`.github/workflows/build.yaml`. The following matches CI; rerun it when that pin changes:

```sh
curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b "$(go env GOPATH)/bin" v2.14.0
export PATH="$(go env GOPATH)/bin:$PATH"
```

For `scripts/linting.sh --fix`, also install `goimports` using the `golang.org/x/tools`
version in `go.mod`:

```sh
go install golang.org/x/tools/cmd/goimports@v0.50.0
```

If you set `GOBIN`, put that directory on `PATH` too. The script needs Bash and a native
C toolchain for race tests. `staticcheck` and `govulncheck` are pinned in `go.mod`'s
`tool` block and run through `go tool`; they do not need separate installs.

```sh
scripts/linting.sh                       # everything CI runs; --fix rewrites imports first
go test ./...                            # unit + in-process flow tests
go test -tags integration ./test/...     # runs the built binary against a fake provider
AGW_TEST_NATIVE_STORE=1 go test ./internal/store   # real Keychain/DPAPI/Secret Service
```

The native store test is opt-in because it touches your own secret store.
`scripts/linting.sh` also vets and lints with `GOOS=windows` and `GOOS=linux`, since
`internal/store`, `internal/lock`, `internal/browser`, `internal/tray` and
`internal/autostart` have per-OS files.

The Linux tray test runs a private `dbus-daemon`, plays the panel's
StatusNotifierWatcher and drives the menu over D-Bus. It is skipped where `dbus-daemon`
is missing, such as on macOS. To run it from a Mac:

```sh
docker run --rm -v "$PWD":/src -w /src -e GOTOOLCHAIN=auto golang:1.27 \
  bash -c 'apt-get update -qq && apt-get install -y -qq dbus && go test -race ./internal/tray ./internal/autostart'
```

`scripts/proxy-smoke.sh <binary>` starts a built `agw-token proxy` and checks that it
answers on `/.agw/status`; CI runs it on Linux, macOS and Windows.

The setup generator at `docs/index.html` is checked by `scripts/check-generator.mjs`
(Node, no packages), which `scripts/linting.sh` runs when `node` is installed. It
generates every file for a few configurations and validates them; on macOS it also lints
the plists with `plutil`. Pass `--write <dir>` to look at the files it produces.
It also compares the output with `internal/harness/testdata/generator`, which the Go tests
hold `agw-token setup` to. After changing both on purpose, run it with `--update-golden`.
`docs/` is published to GitHub Pages by `.github/workflows/pages.yaml`, which runs the
check and then uploads the folder with `actions/upload-pages-artifact` and publishes it
with `actions/deploy-pages`, like the root site in `nversion/nversion.github.io`. It runs
on pushes to `main` that touch `docs/`, and can be started by hand from the Actions tab.
The site is https://agw-token.nversion.dk/. Its one-time setup, already done, is the
Pages source "GitHub Actions" under Settings > Pages, the custom domain
`agw-token.nversion.dk` in the same place with "Enforce HTTPS" ticked, and a DNS CNAME
record for that name pointing at `nversion.github.io`.

`cmd/fake-oidc` runs the test provider as a standalone server. It signs in
`alice@example.com` without showing a login page:

```sh
go run ./cmd/fake-oidc --addr 127.0.0.1:9999 &
AGW_HOME=$(mktemp -d) go run ./cmd/agw-token --issuer http://127.0.0.1:9999 --client-id agw-test-client
```

## Tray and start at login: manual checklist

The tray and the login entries cannot run in CI. Run this list on Windows, macOS and a
Linux desktop before a release that changes `internal/tray`, `internal/autostart` or
`cmd/agw-token/proxy.go`. On Linux cover KDE Plasma, GNOME with the AppIndicator
extension, and GNOME without it. Use a test gateway, or `cmd/fake-oidc` and any HTTPS
or loopback upstream, and record the result and anything left untested in the pull
request.

1. **Install.** `agw-token proxy install --gateway <url>` (plus `--profile` if needed)
   prints the entry and the URL. The icon appears within a few seconds, in the
   "sign-in required" state.
2. **Sign-in triggered by a request.** Send a request through the proxy with the key from
   `agw-token proxy key`. The browser opens once; the icon shows signing in, then signed
   in; the status line names the account. A request that waited past
   `proxy-login-wait` got a 401 saying a browser window was opened, and the next one
   succeeds.
3. **Cooldown.** Close the sign-in tab without signing in. After `login-timeout`, requests
   get a 401 at once and no new window opens. **Sign in** in the menu opens one anyway.
4. **Sign out, sign in from the menu.** **Sign out** turns the icon to sign-in required
   and greys out the menu entry. **Sign in** opens the browser and the icon returns to
   signed in.
5. **Show decoded token, Open log.** **Show decoded token** is greyed out when signed
   out; signed in, it shows header and claims in a dialog in front of other windows
   (macOS alert with the hub icon, Windows message box, `zenity`/`kdialog` on Linux).
   On Linux without either, it opens `decoded-token.json` from the state directory
   (mode 0600), which **Sign out** and **Quit** delete. **Open log** opens `proxy.log` in the default viewer. It shows requests, without
   tokens, the key or query strings.
6. **Gateway unreachable.** Point `gateway` at a closed port (or take the network down)
   and send a request: 502, error icon, "Gateway unreachable". It recovers with the next
   good response.
7. **Port already taken.** Stop the proxy, occupy the port (`nc -l 127.0.0.1 18484`),
   start `agw-token proxy --tray`: error icon, "Port 18484 is in use"; **Quit** exits.
   With a second proxy running instead, the new one exits quietly (see `proxy.log`).
8. **Log out and in again; reboot.** The proxy starts with the session and the icon
   appears. Only one proxy runs.
9. **Sleep and resume.** After an hour asleep, the first request refreshes the token
   without a browser window.
10. **Windows: restart Explorer** (Task Manager > Windows Explorer > Restart). The icon
    comes back. The menu closes when clicking elsewhere.
11. **macOS:** no Dock icon; the icon follows light and dark menu bars. **Linux, GNOME
    without the extension:** no icon; the log says the proxy runs without one, and
    requests still work.
12. **Quit** exits the proxy and it stays stopped (launchd does not restart it).
    `agw-token proxy uninstall` removes the entry and stops a running proxy;
    `agw-token proxy install` again replaces the entry and restarts the proxy.
13. **No gateway configured.** `agw-token proxy --tray` with no `gateway` anywhere exits
    0 at once and shows nothing.

## CI

The Build workflow (`.github/workflows/build.yaml`) runs on pushes to `main`, pushes of
`v*` tags, pull requests targeting `main`, and manual dispatches:

| Job | What it does |
|---|---|
| `lint`, `test` | `scripts/linting.sh` and the unit and integration tests |
| `build` | `scripts/build.sh` for every platform, plus the proxy smoke test where the runner can execute the binary; attests tag-build binaries on a public repository |
| `reproducible` | builds Linux and Windows, including `agw-tokenw.exe`, twice and diffs the results |
| `msi` | builds the unsigned `.msi` packages |
| `msi-install` | installs one `.msi` on Windows, runs the proxy smoke test, uninstalls it, then installs it again with `AGW_PROXY_AUTOSTART=1` and checks the machine-wide Run value |
| `pkg` | builds the unsigned `.pkg` packages, installs one on macOS, runs the proxy smoke test and uninstalls it |

The "Attest signed release" workflow (`.github/workflows/attest-signed.yaml`) is run by
`scripts/release-upload.sh`. It rebuilds Linux and Windows from the tag, checks the
uploaded assets and `SHA256SUMS-unsigned` against that rebuild, and attests every asset.

## Verifying a release against the source

Linux and Windows builds are reproducible: building a release tag yourself gives
byte-for-byte the binaries CI built, before signing. The release lists their checksums in
`SHA256SUMS-unsigned`. With Go installed (the exact version in `go.mod` is downloaded
automatically):

```sh
git clone https://github.com/nversion/agent-gateway-token-helper && cd agent-gateway-token-helper
git checkout v1.2.3
gh release download v1.2.3 --pattern SHA256SUMS-unsigned   # or from the releases page
scripts/build.sh linux amd64           # or windows amd64, windows arm64, linux arm64
(cd build && shasum -a 256 --check --ignore-missing ../SHA256SUMS-unsigned)
```

The Windows binaries you download carry an Authenticode signature, so their checksum
differs from your build. `verify-build` removes the signature and compares what is left,
for single binaries or whole release archives. Continue from the repository root:

```sh
gh release download v1.2.3 --pattern agw-token-1.2.3-windows-amd64.zip
go run ./cmd/verify-build SHA256SUMS-unsigned agw-token-1.2.3-windows-amd64.zip
```

The `.msi` installers are not reproducible themselves, since they hold timestamps and a
random product code, but the executables inside are the same signed files. Extract them
with `msiextract` from msitools (`brew install msitools`, `apt install msitools`), or
with `msiexec /a agw-token-1.2.3-windows-amd64.msi /qn TARGETDIR=C:\extract` on Windows,
and check those:

```sh
gh release download v1.2.3 --pattern agw-token-1.2.3-windows-amd64.msi
msiextract -C msi agw-token-1.2.3-windows-amd64.msi
find msi -type f -name '*.exe' -exec go run ./cmd/verify-build SHA256SUMS-unsigned {} +
```

macOS builds are not reproducible: they use cgo for the Keychain, and the C compiler and
SDK version end up in the binary. Check those through their signature and notarization,
and the build provenance attestation instead. The `.pkg` holds the same signed
executables as the `.zip`; extract them with `pkgutil --expand-full` to compare.

A full release from the public repository has GitHub attestations once the signing
upload's attestation workflow succeeds. The Build workflow attests the unsigned CI
binaries. The separate "Attest signed release" workflow attests uploaded assets after
rebuilding and comparing Linux and Windows; it does not reproduce the macOS build or
the manual signing operation. Partial uploads do not request attestations.

```sh
gh attestation verify agw-token-1.2.3-darwin-arm64.zip --repo nversion/agent-gateway-token-helper
codesign --verify --strict --verbose=2 agw-token     # after unzipping, macOS only
spctl --assess --type install --verbose agw-token-1.2.3-darwin-arm64.zip
pkgutil --check-signature agw-token-1.2.3-darwin-arm64.pkg
spctl --assess --type install --verbose agw-token-1.2.3-darwin-arm64.pkg
```

## Releasing

Releases are signed by hand on a Mac, from the binaries CI builds for a `v*` tag. Set up
the [signing prerequisites](#signing-prerequisites) once, then:

**1. Tag the release.** The Build workflow builds the tag with `main.version` set to
`1.2.3` and attests each binary.

```sh
git tag v1.2.3 && git push origin v1.2.3
```

**2. Download the unsigned binaries.** This waits for the tag's Build run, downloads its
binaries into `dist/v1.2.3/unsigned` and checks their attestations.

```sh
scripts/release-download.sh v1.2.3
```

**3. Sign and package.** This codesigns and notarizes the macOS binaries, builds the
`.pkg` installers from them and signs, notarizes and staples those too, signs the
Windows ones with the vendored `tools/jsign-*.jar` through Azure Artifact Signing, builds
the `.msi` installers from the signed executables and signs those too. Everything lands
in `dist/v1.2.3/release`, with `SHA256SUMS` of the signed files and `SHA256SUMS-unsigned`
of the binaries as CI built them. It checks with `cmd/verify-build` that signing only
added a signature to the Windows binaries. On Windows that includes `agw-tokenw.exe`,
which goes into the `.zip` and the `.msi` next to the others.

```sh
az login
scripts/release-sign.sh v1.2.3 \
    --apple-identity "Developer ID Application: <Organization> (<TEAMID>)" \
    --apple-installer-identity "Developer ID Installer: <Organization> (<TEAMID>)" \
    --notary-profile <notary-profile> \
    --azure-endpoint https://<region>.codesigning.azure.net \
    --azure-account <signing-account> \
    --azure-profile <certificate-profile>
```

`--skip-macos` or `--skip-windows` leaves one OS unsigned, for example when you lack
the certificate for it.

**4. Upload.** This creates or updates a draft GitHub release and requests the
"Attest signed release" workflow. The upload script does not wait for that workflow.
Check the draft and wait for its attestation run to succeed before publishing:

```sh
scripts/release-upload.sh v1.2.3
gh run list --workflow attest-signed.yaml
# Use the run ID for this tag's upload from the list above.
gh run watch RUN_ID --exit-status
scripts/release-upload.sh v1.2.3 --publish
```

The publish command uploads the assets and requests attestation again; check that run
too before announcing the release.

It refuses unsigned builds unless you pass `--allow-unsigned`. `--only windows` uploads
one platform, and `--force` replaces assets on an already published release.
`release-sign.sh --help` and `release-upload.sh --help` list their flags.
`release-download.sh` takes only the release tag and does not support `--help`.

## Signing prerequisites

Common to both platforms:

```sh
gh auth login                  # the release scripts use gh
brew install msitools          # wixl and msiextract for the .msi packages
xcode-select --install         # pkgbuild, productbuild and stapler for the .pkg packages
```

### macOS: Developer ID and notarization

You need two certificates with their private keys in the login keychain, both created
under Certificates in the [Apple Developer account](https://developer.apple.com/account/resources/certificates/list):
**Developer ID Application** signs the executables and **Developer ID Installer** signs
the `.pkg` packages. List the identities and pass the full quoted names as
`--apple-identity` and `--apple-installer-identity`:

```sh
security find-identity -v
#  1) 0123ABCD... "Developer ID Application: <Organization> (<TEAMID>)"
#  2) 4567EF01... "Developer ID Installer: <Organization> (<TEAMID>)"
```

If an identity is missing or listed as invalid, import Apple's "Developer ID - G2"
intermediate certificate from
[Apple's certificate authority page](https://www.apple.com/certificateauthority/).

Notarization uses a `notarytool` keychain profile. Create it once with an
[app-specific password](https://support.apple.com/en-us/102654) for your Apple ID; the
name you choose is `--notary-profile`:

```sh
xcrun notarytool store-credentials <notary-profile> --apple-id <apple-id> --team-id <TEAMID>
```

`<TEAMID>` is the 10-character code in parentheses in the identity name. To check that an
existing profile works:

```sh
xcrun notarytool history --keychain-profile <notary-profile>
```

`notarytool` has no command to list saved profiles. If you don't know the name, store
the credentials again under a new one.

### Windows: Azure Artifact Signing

Signing runs the vendored `tools/jsign-*.jar`, so you need a Java runtime
(`brew install openjdk` if `java -version` fails) and the Azure CLI (`brew install
azure-cli`). Sign in as a user with the **Certificate Profile Signer** role on the
signing account:

```sh
az login
az account show --query '{subscription:name, user:user.name}'
```

Find the three flag values with the Azure CLI. Its extension still uses the product's
old name, `trustedsigning`, and installs itself on first use.

```sh
# --azure-account: the account name, plus its resource group for the commands below
az trustedsigning list --query '[].{account:name, group:resourceGroup, location:location}' -o table

# --azure-endpoint: the account URI without its trailing slash,
# e.g. https://neu.codesigning.azure.net for an account in North Europe
az trustedsigning show -n <signing-account> -g <resource-group> --query accountUri -o tsv

# --azure-profile: the certificate profile name
az trustedsigning certificate-profile list --account-name <signing-account> -g <resource-group> \
    --query '[].{profile:name, status:status}' -o table
```

If the subscription holding the account isn't your default, add `--subscription <name>`
or run `az account set --subscription <name>` first. To check you have the signing role:

```sh
az role assignment list --assignee "$(az account show --query user.name -o tsv)" --all \
    --query "[?contains(roleDefinitionName, 'Certificate Profile Signer')].scope" -o tsv
```

`release-sign.sh` gets its access token with
`az account get-access-token --resource https://codesigning.azure.net`, so if that
command fails, run `az login` again.
