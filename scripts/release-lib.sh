# shellcheck shell=bash
# The globals set here are used by the scripts that source this file.
# shellcheck disable=SC2034

# Shared helpers for the release scripts. Source it, don't run it.
#
# Release flow (all run on the Mac mini, each takes the tag as first argument):
#   1. scripts/release-download.sh <tag>  fetch the CI build of the tag into dist/<tag>/unsigned
#   2. scripts/release-sign.sh <tag> ...  sign, notarize and package into dist/<tag>/release
#   3. scripts/release-upload.sh <tag>    upload dist/<tag>/release to a (draft) GitHub release

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# GOOS-GOARCH pairs built by the build job in .github/workflows/build.yaml.
PLATFORMS=(linux-amd64 linux-arm64 windows-amd64 windows-arm64 darwin-amd64 darwin-arm64)

# Default-provider variants built per platform ("" is the plain binary).
VARIANTS=("" google entra)

# GUI is the extra Windows variant: agw-tokenw.exe, the plain binary built for the GUI
# subsystem so that "agw-token proxy install" can start the proxy at login without a
# console window. It has no default provider.
GUI=gui

JSIGN_JAR="tools/jsign-7.5.jar"

# Root of the Artifact Signing certificate and timestamp chains, for osslsigncode verify.
MS_ROOT_CA="tools/microsoft-identity-verification-root-2020.pem"

die() {
    echo "error: $*" >&2
    exit 1
}

info() {
    echo "==> $*"
}

step() {
    echo "==> $*"
    "$@"
}

need() {
    local cmd
    for cmd in "$@"; do
        command -v "$cmd" >/dev/null 2>&1 || die "$cmd not found on PATH"
    done
}

# release_init <tag> sets TAG, VERSION and DIST.
release_init() {
    TAG="${1:-}"
    [[ -n "$TAG" ]] || die "missing tag argument, e.g. v1.2.3"
    [[ "$TAG" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$ ]] ||
        die "tag must look like v1.2.3 or v1.2.3-rc1, got $TAG"
    VERSION="${TAG#v}"
    DIST="dist/$TAG"
}

# variants_for <platform> prints the variants built for the platform, one per line: the
# default-provider variants, plus $GUI on Windows. The plain binary is an empty line.
variants_for() {
    local platform="$1" variant
    for variant in "${VARIANTS[@]}"; do
        echo "$variant"
    done
    if [[ "$platform" == windows-* ]]; then
        echo "$GUI"
    fi
}

# binary_name <variant> <platform> prints the CI artifact name, e.g.
# agw-token-google-darwin-arm64, agw-token-windows-amd64.exe or
# agw-tokenw-windows-amd64.exe.
binary_name() {
    local variant="$1" platform="$2" ext=""
    [[ "$platform" == windows-* ]] && ext=".exe"
    if [[ "$variant" == "$GUI" ]]; then
        echo "agw-tokenw-${platform}${ext}"
    else
        echo "agw-token${variant:+-$variant}-${platform}${ext}"
    fi
}

# short_name <variant> <platform> prints the name used inside archives, e.g.
# agw-token-google, agw-token.exe or agw-tokenw.exe.
short_name() {
    local variant="$1" platform="$2" ext=""
    [[ "$platform" == windows-* ]] && ext=".exe"
    if [[ "$variant" == "$GUI" ]]; then
        echo "agw-tokenw${ext}"
    else
        echo "agw-token${variant:+-$variant}${ext}"
    fi
}

# binaries_for <os> prints the CI artifact names for every platform of that OS.
binaries_for() {
    local os="$1" platform variant
    for platform in "${PLATFORMS[@]}"; do
        [[ "$platform" == "$os"-* ]] || continue
        while IFS= read -r variant; do
            binary_name "$variant" "$platform"
        done < <(variants_for "$platform")
    done
}
