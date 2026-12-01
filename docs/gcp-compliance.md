# Google Cloud setup for EU data residency and no data sharing

How to set up the Google Cloud project behind the gateway so that prompts and responses
stay in the EU, are not used for training, and are not shared with Anthropic. It
complements the [compliance overview](../COMPLIANCE.md) and assumes the gateway from the
[deployment recipe](agent-gateway-deployment.md), with Claude and Gemini served by
Vertex AI (which Google now also calls Gemini Enterprise Agent Platform).

The statements about Google's terms and documentation were checked in December 2026.
They change; follow the links and recheck before relying on them. This is technical
guidance, not legal advice.

## Summary

| Requirement | What ensures it | Who controls it |
|---|---|---|
| Not used for training | Google's contract terms. There is no setting to turn on or off. | Google, by contract |
| Stays in the EU | The gateway only calls EU endpoints; organization policy blocks the others. | The organization |
| Not shared with Anthropic | Sharing is off by default; organization policy keeps it off and the audit script checks it. | The organization |
| Nothing retained beyond the request | Leave request logging off, or keep it in an EU dataset. Avoid features that store data. | The organization |

## Training

Whether Google trains on your data is not a configuration option. It is covered by the
contract every Google Cloud customer has:

- **[Service Specific Terms](https://cloud.google.com/terms/service-terms)**, section 18,
  "Training Restriction" (formerly section 17): "Google will not use Customer Data to
  train or fine-tune any AI/ML models without Customer's prior permission or
  instruction." Google's
  [data governance page](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/data-governance)
  says this applies to all managed models on the platform.
- **[Cloud Data Processing Addendum](https://cloud.google.com/terms/data-processing-addendum)**:
  Google is a processor acting on the customer's instructions (section 5.2), with the
  rules for subprocessors in section 11. This is the data processing agreement under
  GDPR; no separate agreement with Anthropic is needed for the setup described here.

Claude models are a third-party product sold through Google. The Service Specific Terms
call such products "Separate Offerings" (section 19) and make them subject to the
publisher's own terms, which are shown when the model is enabled in Model Garden. Read
and file those terms together with the two documents above.

## Keeping data in the EU

Vertex AI has three kinds of endpoint, and the choice decides where prompts are
processed. Google's
[data residency page](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/learn/data-residency)
lists the commitment per model.

| Endpoint | Host | Where requests are processed |
|---|---|---|
| Single region, e.g. `europe-west1` | `europe-west1-aiplatform.googleapis.com` | Within the EU. Newer Claude models are not offered on single-region endpoints. |
| EU multi-region, `eu` | `aiplatform.eu.rep.googleapis.com` | Within EU member states only; the UK and Switzerland are excluded. |
| Global, `global` | `aiplatform.googleapis.com` | Any Google Cloud location. No residency commitment. |

Data stored at rest stays in the selected region or multi-region. The contractual basis
is the "Data Location" and "AI/ML Data Location" sections of the
[Service Specific Terms](https://cloud.google.com/terms/service-terms) (sections 1 and
16), for the services listed on the
[data residency terms page](https://cloud.google.com/terms/data-residency).

What to configure:

1. **Name an EU location on every provider in the gateway configuration.** agentgateway
   uses the global endpoint when `vertexRegion` is missing, so an omitted line sends
   prompts anywhere.

   ```yaml
   providers:
   - name: vertex-eu
     provider: vertex
     params:
       vertexProject: example-project
       vertexRegion: eu
   - name: vertex-europe-west1
     provider: vertex
     params:
       vertexProject: example-project
       vertexRegion: europe-west1
   ```

   Review every change to this file for a provider without a region or with `global`
   or `us`.
2. **Block the global endpoint with organization policy.** The
   `constraints/gcp.restrictEndpointUsage` constraint can deny the global Vertex AI
   endpoint for the project, so a mistake in the gateway configuration fails instead of
   leaving the EU. See
   [partner models](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/partner-models/use-partner-models).
3. **Restrict resource locations.** Set `constraints/gcp.resourceLocations` to
   `in:eu-locations` so that the gateway, the database, log buckets and any BigQuery
   dataset can only be created in the EU. This constraint only controls where resources
   are created; Google's
   [documentation](https://docs.cloud.google.com/resource-manager/docs/organization-policy/defining-locations)
   states that it is not a data storage commitment. The endpoint choice above is what
   covers model requests.
4. **Use generally available models and endpoints only.** The data location terms and
   the Cloud Data Processing Addendum do not apply to pre-GA offerings (Service Specific
   Terms, section 5).
5. **Run the gateway and its database in an EU region**, so the request log, including
   prompt bodies if you enable them, is stored there.

## No sharing with Anthropic

Google's [partner models page](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/partner-models/use-partner-models)
states that customer prompts and model responses are not shared with third parties,
including for partner models. Claude runs on Google's infrastructure and Anthropic does
not see the traffic.

There is one exception, and it is opt-in. A per-model setting,
`dataSharingEnabledProvider`, shares logged requests and responses with Anthropic in
real time. It is off by default, can only be turned on through the API after the
project has accepted Google's Advanced AI Safety Addendum, and is described under
[request-response logging](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/capabilities/request-response-logging).
It exists because Anthropic requires it for a few advanced models: at the time of
writing Claude Mythos Preview, Claude Mythos 5 and Claude Fable 5. Those models cannot be
used without sharing, so the decision is whether to offer them at all.

What to configure:

1. **Deny the setting with a custom organization policy.** This is the constraint from
   Google's documentation; save it as `constraint.yaml`, replacing the organization ID:

   ```yaml
   name: organizations/ORGANIZATION_ID/customConstraints/custom.denyPartnerModelDataSharing
   resourceTypes:
   - aiplatform.googleapis.com/Endpoint
   methodTypes:
   - CREATE
   - UPDATE
   condition: "has(resource.publisherModelConfig.dataSharingEnabledProvider)"
   actionType: DENY
   displayName: Deny model partner data sharing
   description: Prompts and responses may not be shared with the model provider.
   ```

   and the policy that enforces it as `policy.yaml`:

   ```yaml
   name: organizations/ORGANIZATION_ID/policies/custom.denyPartnerModelDataSharing
   spec:
     rules:
     - enforce: true
   ```

   ```sh
   gcloud org-policies set-custom-constraint constraint.yaml
   gcloud org-policies set-policy policy.yaml
   ```

2. **Do not accept the Advanced AI Safety Addendum** in the project, and do not grant
   the `aiplatform.endpoints.setPublisherModelConfig` permission beyond the
   administrators who need it.
3. **Allow only the models the gateway routes to.** The `vertexai.allowedModels`
   policy takes a list such as `publishers/anthropic/models/claude-sonnet-5:predict`;
   leave the models that require sharing off it. Without a policy every model is
   allowed. See
   [control access to models](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/control-model-access).
4. **Leave partner web search denied.** The `vertexai.allowedPartnerModelFeatures`
   policy denies `web_search` by default for projects in an organization. Search
   queries derived from prompts leave the model endpoint, so keep it that way unless
   you have assessed it.

## Retention

- **Request-response logging** is off by default. When enabled it writes prompts and
  responses to a BigQuery table in your own project; it does not go to Anthropic unless
  data sharing is also on. Anthropic recommends 30 days of logging to investigate
  misuse. If you enable it, put the dataset in the EU and set a table expiry. The
  gateway's own request log can serve the same purpose.
- **Gemini caching.** Gemini models cache prompts for up to 24 hours, in the selected
  location on EU endpoints. It can be disabled per project; see the
  [data governance page](https://docs.cloud.google.com/vertex-ai/generative-ai/docs/data-governance).
- **Gemini grounding.** Grounding with Google Search stores derived queries for up to
  three days and this cannot be turned off. Do not enable it, or use the enterprise
  web grounding variant.
- **Abuse monitoring.** Google may log prompts to Google models to detect abuse, under
  section 4.3 of the [Google Cloud Platform Terms of Service](https://cloud.google.com/terms).
  Customers with an invoiced account can ask for an exemption. Google's pages do not
  state how this, or prompt caching, is handled for Claude. Ask your Google account
  team for a written answer if zero retention is a requirement.

## Audit

[`scripts/audit-claude-sharing.sh`](../scripts/audit-claude-sharing.sh) checks the
project without changing anything:

```sh
scripts/audit-claude-sharing.sh example-project
```

It prints the organization policies in effect, asks Vertex AI for the data sharing
setting of every Claude model in the EU multi-region and the EU regions (pass other
locations as further arguments), and lists any change to model configuration in the
audit log. It exits 0 when no model has sharing enabled, 1 when one does, and 2 when
it could not get an answer, so it can run on a schedule. It needs `gcloud`, signed in
with the Vertex AI Viewer, Organization Policy Viewer and Logs Viewer roles.

Keep the output with the date as evidence, together with:

- the organization policies and who can change them,
- the gateway's `providers` section from version control,
- the versions of the legal texts below that applied on that date.

## Legal texts

| Document | Relevant parts |
|---|---|
| [Google Cloud Platform Terms of Service](https://cloud.google.com/terms) | The agreement itself; section 4.3 on generative AI safety and abuse. |
| [Service Specific Terms](https://cloud.google.com/terms/service-terms) | Section 1 Data Location, section 5 Pre-GA Offerings, section 16 AI/ML Data Location, section 18 Training Restriction, section 19 Separate Offerings. |
| [Cloud Data Processing Addendum](https://cloud.google.com/terms/data-processing-addendum) | Section 5.2 instructions, section 10 data storage and transfers, section 11 subprocessors. |
| [Services with data residency](https://cloud.google.com/terms/data-residency) | The services the data location commitment covers. |
| [Subprocessors](https://cloud.google.com/terms/subprocessors) | Who else processes customer data, and where. |
| [Terms change log](https://cloud.google.com/legal-change-log) | Dated changes to the documents above. |

Section numbers move between versions of the Service Specific Terms; cite the heading
as well as the number, and record the "last modified" date of the version you read.
