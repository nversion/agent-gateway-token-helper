#!/usr/bin/env bash
# Check that a Google Cloud project does not share Claude prompts and responses with
# Anthropic. Read-only. See docs/gcp-compliance.md.
# Usage: scripts/audit-claude-sharing.sh <project-id> [location ...]
#
# Locations default to the EU multi-region and the EU regions that serve Claude; pass
# your own to match the gateway's model routes. Needs gcloud, signed in as a principal
# with roles/aiplatform.viewer, roles/orgpolicy.policyViewer and roles/logging.viewer on
# the project.
#
# Exits 0 when no model has data sharing enabled, 1 when one does, and 2 when nothing
# could be checked.

set -euo pipefail

if [[ $# -lt 1 || "$1" == -* ]]; then
    sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'
    exit 2
fi

project="$1"
shift
locations=("$@")
if [[ ${#locations[@]} -eq 0 ]]; then
    locations=(eu europe-west1 europe-west3 europe-west4)
fi

# Models tried when the Model Garden listing is unavailable. A model that does not exist
# in a location answers 404, the same as one with no configuration, so extra names are
# harmless.
fallback_models="claude-fable-5-2 claude-fable-5-1 claude-fable-5 claude-mythos-5
claude-opus-5-5 claude-opus-5 claude-opus-4-8 claude-opus-4-7 claude-opus-4-6
claude-sonnet-5-5 claude-sonnet-5 claude-sonnet-4-6 claude-haiku-5-5 claude-haiku-4-5"

command -v gcloud >/dev/null || { echo "gcloud not found" >&2; exit 2; }
command -v curl >/dev/null || { echo "curl not found" >&2; exit 2; }
token="$(gcloud auth print-access-token)"

# Hostname for a location: global, the us/eu multi-regions and single regions differ.
host_for() {
    case "$1" in
        global) echo "aiplatform.googleapis.com" ;;
        us | eu) echo "aiplatform.$1.rep.googleapis.com" ;;
        *) echo "$1-aiplatform.googleapis.com" ;;
    esac
}

echo "== Organization policies in effect on $project"
for policy in vertexai.allowedModels vertexai.allowedPartnerModelFeatures \
    gcp.resourceLocations gcp.restrictEndpointUsage custom.denyPartnerModelDataSharing; do
    echo "-- $policy"
    gcloud org-policies describe "$policy" --effective --project="$project" 2>/dev/null |
        sed 's/^/   /' || echo "   not set"
done

echo
echo "== Anthropic models to check"
listed="$(gcloud ai model-garden models list --model-filter=claude --limit=200 \
    --full-resource-name --format='value(name)' --project="$project" 2>/dev/null |
    sed -n 's|.*publishers/anthropic/models/||p' || true)"
models="$(printf '%s\n%s\n' "$listed" "$fallback_models" | tr ' ' '\n' |
    sed 's/@.*//' | grep -v '^$' | sort -u)"
echo "$models" | tr '\n' ' '
echo

echo
echo "== Data sharing setting per model and location"
shared=0
answered=0
failed=0
for location in "${locations[@]}"; do
    host="$(host_for "$location")"
    echo "-- $location ($host)"
    for model in $models; do
        url="https://$host/v1beta1/projects/$project/locations/$location/publishers/anthropic/models/$model:fetchPublisherModelConfig"
        if ! response="$(curl -sS --max-time 15 -w '\n%{http_code}' \
            -H "Authorization: Bearer $token" "$url" 2>&1)"; then
            echo "   ERROR $model: $response"
            failed=$((failed + 1))
            continue
        fi
        code="${response##*$'\n'}"
        body="${response%$'\n'*}"
        case "$code" in
            200)
                answered=$((answered + 1))
                provider="$(printf '%s' "$body" |
                    sed -n 's/.*"dataSharingEnabledProvider"[[:space:]]*:[[:space:]]*"\([A-Z_]*\)".*/\1/p' |
                    head -n 1)"
                if [[ -n "$provider" && "$provider" != "MODEL_PROVIDER_UNSPECIFIED" ]]; then
                    echo "   SHARED $model: data sharing enabled for $provider"
                    shared=$((shared + 1))
                else
                    echo "   ok     $model: configured, data sharing off"
                fi
                ;;
            404)
                # No configuration stored: logging and data sharing are both at their
                # default, which is off.
                answered=$((answered + 1))
                ;;
            *)
                echo "   ERROR $model: HTTP $code $(printf '%s' "$body" | tr -d '\n' | cut -c1-200)"
                failed=$((failed + 1))
                ;;
        esac
    done
done

echo
echo "== Changes to model configuration in the audit log (last 400 days)"
gcloud logging read 'protoPayload.methodName:"SetPublisherModelConfig"' \
    --project="$project" --freshness=400d --limit=50 \
    --format='table(timestamp, protoPayload.authenticationInfo.principalEmail, protoPayload.methodName, protoPayload.resourceName)' ||
    echo "could not read the audit log"

echo
echo "== Result"
echo "$answered answers, $shared with data sharing enabled, $failed errors"
if [[ $shared -gt 0 ]]; then
    echo "FAIL: data sharing with the model provider is enabled, see SHARED lines above."
    exit 1
fi
if [[ $answered -eq 0 || $failed -gt 0 ]]; then
    echo "INCONCLUSIVE: some or all checks did not get an answer, see ERROR lines above."
    exit 2
fi
echo "PASS: no Anthropic model in $project has data sharing enabled in: ${locations[*]}"
