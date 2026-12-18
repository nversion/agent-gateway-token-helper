#!/usr/bin/env bash
# Smoke test for a built agw-token: starts "agw-token proxy" and checks that it answers on
# /.agw/status, as the installed binary would. CI runs it on Linux, macOS and Windows.
#
# Usage: scripts/proxy-smoke.sh <agw-token binary> [port]
#
# The proxy only needs a configuration to start; it signs in on the first forwarded
# request, which this test does not send.

set -euo pipefail

usage() { sed -n '2,/^$/p' "$0" | sed 's/^# \{0,1\}//'; }
[[ "${1:-}" == "-h" || "${1:-}" == "--help" ]] && { usage; exit 0; }
[[ $# -ge 1 ]] || { usage >&2; exit 2; }

bin="$1" port="${2:-18484}"
home="$(mktemp -d)"
log="$home/stderr"
AGW_HOME="$home" "$bin" proxy --issuer https://issuer.example --client-id smoke \
    --gateway https://gateway.example --proxy-listen "127.0.0.1:$port" --store file 2>"$log" &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; rm -rf "$home"' EXIT

for _ in $(seq 100); do
    if body="$(curl -fsS "http://127.0.0.1:$port/.agw/status" 2>/dev/null)"; then
        if [[ "$body" == *'"service":"agw-token-proxy"'* ]]; then
            key="$(AGW_HOME="$home" "$bin" proxy key)"
            full="$(curl -fsS -H "x-api-key: $key" "http://127.0.0.1:$port/.agw/status")"
            [[ "$full" == *'"gateway":"https://gateway.example"'* ]] || { echo "status with the key: $full" >&2; exit 1; }
            code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/v1/models")"
            [[ "$code" == 401 ]] || { echo "request without the key answered $code, want 401" >&2; exit 1; }
            echo "proxy answered: $full"
            exit 0
        fi
        echo "unexpected status response: $body" >&2
        exit 1
    fi
    kill -0 "$pid" 2>/dev/null || { echo "the proxy exited:" >&2; cat "$log" >&2; exit 1; }
    sleep 0.1
done
echo "the proxy did not answer on port $port:" >&2
cat "$log" >&2
exit 1
