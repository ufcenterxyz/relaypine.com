# Durable state contract

`Open` requires a MySQL DSN and a base64-encoded 32-byte AES key. It creates the
embedded `schema.sql` under a MySQL advisory lock, selects UTC, and enables
`parseTime`. Tables use InnoDB. The only seeded records are official upstream
endpoint definitions (`openai-official`, `anthropic-official` and
`deepseek-official`, each inserted only when its ID is absent, so an operator's
edits survive restarts) and the routing defaults; there are no seeded users,
passwords, customer credits, API keys, or sale prices.

## Money

All amounts are signed integer micro-USD (`1 USD = 1,000,000`); `wallets.currency`
is `usd`. `balance_micros` includes active reservations; available funds equal
`balance_micros - held_micros`. A metered request reserves both the customer wallet and
credential cost budget atomically. Credentials with `budget_micros = 0` have no
local monetary cap; they still retain spend/hold accounting.

Models default to `billing_mode=metered`, including historical snapshots that
omit this field. New relay calls require metered prices and spendable customer
balance. Official reference imports and updates capture their source, verification
time, standard-price context boundary, and official upstream routing policy.
`UpdateModelPrices` atomically checks every expected model version and only updates
price fields, reference metadata, a DeepSeek model's upstream limits
(`context_window`, `output_limit`, `input_modalities`) and the disabling of
unpriced entries. It never changes historical requests, balances or ledger
entries. Manual edits clear the reference policy when rates change;
`SaveManualModel` explicitly clears it even when rates remain identical.
Status-only edits preserve that policy.

Historical `billing_mode=usage_only` snapshots remain supported during settlement
and recovery. They require all eight rates to be zero, create no holds or charges,
and keep `cost_status=untracked`; later catalog repricing never rebills that history.
`Reserve` retains its positive credential-budget guard for durable historical
compatibility, while current API publication and relay admission reject enabled
usage-only models. Unknown reference models are saved disabled pending manual rates.

Money transactions lock a request row when applicable, then its wallet, then its
credential. Reserve/settle/recovery use `READ COMMITTED`; row locks and ledger
unique keys serialize accounting. Price configuration is snapshotted into each
request before upstream I/O, along with a durable attempt `send_intent`.

`ledger_entries` is an append-only journal for this implementation. Fields are
`id`, `tenant_id`, `kind`, `amount_micros`, `reference`, `reason`, `created_at`.
`UNIQUE(tenant_id, reference)` is the permanent business idempotency key. Credits
are positive and usage charges negative. Zero charge entries record metered
requests with a final zero charge; usage-only requests create no ledger entry.
This is not a full general ledger or separate cash/bonus lot system.

`CreditTx(ctx, tx, tenantID, amountMicros, reference, reason)` supports audited
internal credits in an existing transaction. It locks
the wallet and owns the credit journal insertion. Callers must not update the
same balance separately. Repeating the same reference and amount is a no-op;
changing the amount or kind returns `ErrConflict`.

## Settlement and recovery

The following monetary rules apply to metered requests, using the immutable
model snapshot taken at admission even if the model's billing mode changes:

- `not_sent` proves the upstream was never called and releases both holds.
- Known usage settles upstream cost once. Customer charges are capped at the
  original reservation; `error`/`failed` customer charges are zero, except a
  refusal by DeepSeek's content review (see DeepSeek).
- Unknown usage for a completed/canceled/unknown request retains both holds and
  shows `pending_usage`. Unknown usage for an error releases the customer hold,
  but keeps upstream cost held for reconciliation. For a DeepSeek model,
  unknown usage instead releases the customer hold at once with no charge,
  whatever the status, and keeps only the cost hold (phase `cost_bounding`;
  see DeepSeek).
- `Recover` releases customer holds older than 24 hours at zero customer charge.
  It preserves unknown upstream cost holds, except DeepSeek's, which it books
  as an upper bound after 24 hours (see DeepSeek). Trustworthy late usage may
  settle upstream costs but never back-charge an already finalized customer
  request.
- Final settlements are idempotent. A reservation with an existing request ID
  returns `ErrConflict` so the caller cannot accidentally send a second call.

Usage-only requests retain the same durable send intention and execution status.
Known token totals move them directly to `settled`; unknown totals remain in
`usage_only_pending` without any money holds. Recovery moves these records to
`usage_only_expired` after 24 hours and marks interrupted requests
`usage_unavailable`. Late trustworthy usage can fill missing totals and clear
the synthetic expiration error, but preserves recorded failures/cancellations
and never introduces a monetary charge. `not_sent` is known zero usage. Snapshot
responses expose `billing_mode` and `cost_status` (`untracked`, `pending`,
`recorded`, or `bounded` when an upper bound named by the operator-only
`usage.cost_basis` was booked as the cost) so consumers do not mistake unpriced
usage for free upstream calls.

## Reroutes and backup routes

`Reroute` moves an in-flight metered request to another credential after its
current attempt was refused before producing output. One transaction locks the
request, then both credentials in ID order. It requires the request to still be
`reserved`/`in_progress` on the stated credential with both holds active, closes
the current attempt as `failed_over` with its error code and zero cost, releases
that credential's upstream hold, reserves the next credential's budget, points
the request at it and records a new `send_intent` attempt (`<request>_<n>`). The
customer wallet hold and price snapshot are untouched, so settlement still
charges once. Settlement and recovery update only attempts that are not
`failed_over`. `attempts.error_code` is added to existing installations at
startup.

`SaveBackup` writes a vendor backup as one endpoint (`role=backup`, `vendor`, no
provider, preset address) and one credential (`backup-<vendor>`, quota group
`backup:<vendor>`) in a single transaction. `SaveEndpoint` and `SaveCredential`
refuse backup roles, `backup-` IDs and backup endpoints with `ErrBackupManaged`.
`Reserve` and `Reroute` accept a backup endpoint for either protocol, for any
model but a DeepSeek one.

`backup_management_keys` holds at most one optional vendor management key per
vendor, sealed with AES-GCM under `backup-management:<vendor>`. `SaveBackup`
replaces, keeps or deletes it in the same transaction and records
`management_key=true` on the backup endpoint while one exists. The key is used
only to read the vendor account balance and is never returned.

## DeepSeek

A `provider:"deepseek"` endpoint is DeepSeek's vendor preset: `SaveEndpoint`
stores it with `base_url` `https://api.deepseek.com` and `auth_mode` `bearer`
whatever the caller sends, and its keys reach both of DeepSeek's formats at
fixed addresses. An enabled `openai` or `anthropic` endpoint whose host is
`api.deepseek.com` is refused (`ErrDeepSeekPreset`); it can be saved disabled.
A saved endpoint keeps its provider and the ID `deepseek-official` belongs to
DeepSeek (`ErrEndpointProviderLocked`). `endpoints[].official` and
`models[].protocols` are computed on read and never stored. Moving a saved
credential to another endpoint needs its key again
(`ErrStoredKeyEndpointMismatch`); a DeepSeek credential may have no quota
group and never has a workspace.

A `provider:"deepseek"` model has a `deepseek-*` upstream ID, an ID and name
that do not start with another vendor's model name (`ErrModelVendorName`), no
`long_context`, an output cap up to the larger of its `output_limit` and
393,216, and alone may carry `output_limit`, `context_window`,
`input_modalities` and `default_thinking`. `off_peak` comes only with
DeepSeek's reference price (`domain.CheckOffPeak`): a save that leaves the
rates, provider and upstream unchanged keeps both, any other save drops both,
and `UpdateModelPrices` copies them with the page's limits. The customer
snapshot hides the `off_peak` cost rates. `Reserve` and `Reroute` check every
route (`domain.Routable` for a primary endpoint; backups never carry a DeepSeek
model). `Reserve` also refuses an invalid off-peak price in the snapshot,
which `Reroute` keeps unchanged.

`Settle` checks a DeepSeek settlement against the price snapshot: a
`usage.price_period`, when set, is `peak` or `off_peak`, and `off_peak` needs
the snapshot's off-peak price; `reasoning_tokens` lies within `output_tokens`.
The relay sets no period for a model without an off-peak price or for usage it
does not price, such as unknown usage. `Settle` computes `usage.overrun_micros`, the
charge priced above the customer reservation, which the customer is never
charged, ignoring any value the relay sends. The ledger reason names the
period when one is set, except on a content review refusal. A refusal by
DeepSeek's content review settles `failed` with zero tokens and
`usage.cost_basis:"content_review_bound"`: its bounded cost is recorded and
charged to the customer within the reservation, the only charge on a failed
request. It is accepted on every DeepSeek route, including a request of an
`openai` or `anthropic` model sent through a legacy endpoint at
`api.deepseek.com` (enabled or since disabled), and refused on every other
route. DeepSeek reports no usage after a request ends, so a DeepSeek
settlement with unknown usage releases the customer reservation at once
without a charge ("No verifiable DeepSeek usage; no customer charge") and
moves the request to phase `cost_bounding`, as `Recover` does for a DeepSeek
request the gateway never settled. Such requests read as `cost_status`
`pending`. After 24 hours the sweep in `Recover` selects them by phase (so
pending OpenAI and Anthropic costs never starve it), books the upstream
reservation as the cost, or half of it for a request that lay wholly in
DeepSeek's off-peak period while off-peak prices are not suspended, writes
`usage.cost_basis:"reservation_bound"`, and closes the attempt as
`cost_bounded`; the request then reads `cost_status:"bounded"`. A row the sweep
cannot book is logged and retried later without stopping the others. A gateway
rolled back to a release without DeepSeek (v0.1.33) recovers an unsettled
DeepSeek request as any other, leaving its cost in `cost_pending`; this release
never does, so `Recover` moves such rows to `cost_bounding` for the sweep. That
query reads every `cost_pending` row older than 24 hours, so it runs on a
gateway's first `Recover` and then hourly (sooner while it finds full batches
of 500). Customers
never see `cost_basis`, `overrun_micros` or a payload's `upstream_trace_id`.

## Image models and usage

`models.config` may carry `kind:"image"` and `image_input_rate`,
`image_output_rate`, `cost_image_input_rate` and `cost_image_output_rate`. The
kind is derived from an OpenAI `upstream_model` in a supported GPT Image family
(`gpt-image-2`, `gpt-image-2.5-*`, and dated snapshots) on every save and every
read, never taken from a client, so rows saved before image support read
correctly. Image rates on any other model are rejected. An enabled image model
needs positive sales and cost text input, image input and image output rates;
its text output rate may be zero.

`requests.usage_json` may carry `image_input_tokens`, `image_output_tokens` and
`image_text_tokens`. For Images API calls the first two are the image model's
image tokens, and `input_tokens`/`output_tokens` its text tokens. For a
Responses request with the image generation tool, `image_text_tokens`,
`image_input_tokens` and `image_output_tokens` are the image model's tokens
next to the text model's usage. The relay computes the charge from both models'
rates; `Settle` rejects negative counts. A Responses request with the web
search tool adds `web_search_calls`, the searches OpenAI prices per call, and
`web_search_micros`, their price, which is part of the charge. The customer snapshot hides
`cost_image_*` rates like every other cost rate.

Request inspection stores image calls without their images. Images API request
bodies with uploads keep every field, with each image replaced by its type and
size. Replies and stream events keep every field, with each base64 image
replaced by a short note, and record the real size of the reply.

## Long context prices

`models.config` may carry `long_context` with `above_input_tokens` and the
sales and `cost_*` input, output, cached and cache write rates of prompts above
it. Only metered text models have one; the input and output rates must be
positive and no rate may be below its standard rate. `Settle` stores the charge
the relay computed from the snapshot: the long context rates when the reported
prompt (input, cache reads and cache writes) is above the threshold. Request
views derive `long_context` from the snapshot and that prompt length. The
customer snapshot hides the long context `cost_*` rates.

`pricing_reference.max_input_tokens` is the longest prompt the standard price
covers, and `pricing_reference.all_prompt_lengths` marks a model with one price
for every prompt it accepts. A reference without either a long context price or
that flag was saved before they were recorded; the relay keeps refusing
requests whose input bound exceeds its `max_input_tokens`.

## Historical payment tables

`topup_orders`: `id VARCHAR(64) PRIMARY KEY`, `tenant_id VARCHAR(64)`,
`amount_micros BIGINT`, `currency VARCHAR(8)`, `status VARCHAR(32)`, nullable unique
`session_id VARCHAR(255)` and `payment_id VARCHAR(255)`, plus `created_at` and
`updated_at` (`DATETIME(6)`).

`payment_events`: `id VARCHAR(255) PRIMARY KEY`, `event_type VARCHAR(128)`,
`payload JSON`, `status VARCHAR(32)` default `pending`, `last_error TEXT NULL`,
`attempts INT` default zero, plus `created_at` and `updated_at`. These and any
existing supplemental refund tables are retained for historical data only.
There is no checkout, refund, webhook, payment worker, or Stripe integration.

## Security and verification

Historical password fields no longer authenticate. Email codes use a separate
HMAC-SHA-256 key derived from MASTER_KEY; Redis stores only the keyed digest and
challenge metadata. Session and customer API tokens use 256 bits from the OS
random source and are stored only as SHA-256 hashes. Credential secrets and
proxy URLs use AES-GCM with their configuration identity as associated data.
Only the configured administrator can obtain a snapshot. Secrets and token hashes
are always omitted.
Responses mappings are immutable and scoped to tenant and project.

Run `go test ./internal/store` for pure invariant/crypto tests. Set
`MYSQL_TEST_DSN` to run real MySQL integration tests; optionally set `MASTER_KEY`
to the development key. Use an isolated test database: tests provision a synthetic
administrator and remove their fixtures. Run packages sequentially (`-p 1`)
because bootstrap enforces one administrator per database. Never point tests at the
application database. `go test -race ./internal/store`
also exercises concurrent wallet reservations under the race detector.

## Verified users and administrative access

`SUPERADMIN_EMAIL` is required at startup and normalized to lowercase with
surrounding whitespace removed. Invalid or missing values fail before connecting
to MySQL. `store.Open` copies this identity into immutable instance state. Every
gateway replica sharing a database must configure the same administrator.
An email match is an authorization policy, never proof of mailbox ownership.

`EnsureSuperAdmin` provisions this identity without a usable password and demotes
other operators. It revokes legacy password credentials and former operators'
sessions/API keys, preserving their identities, tenants, money and history.
Verified ordinary customers and their sessions/API keys survive repeated startup.
The unusable `!email-otp` marker separates verified identities from legacy
password identities; it is not an authentication secret.

After consuming a successful OTP on the customer origin, `EmailUser` provisions
a new tenant, user, default project and zero-balance wallet in one transaction.
It never grants credit or creates an API key automatically. A previously
waitlisted or legacy email must verify ownership first; existing identities keep
their own historical tenant and balance. Restoring a legacy identity revokes its
old sessions and API keys before enabling verified access. Duplicate concurrent
sign-ins converge on the unique email identity. Lookup uses an exact normalized
email comparison so database collation cannot authenticate a different mailbox.

`CreateSurfaceSession` and `SurfaceSessionUser` use explicit `customer` or `admin`
audiences stored as `email_otp_customer` / `email_otp_admin` in `auth_method`.
Older `legacy` and `email_otp` sessions fail closed and require a fresh OTP.
Admin sessions also require the exact configured email and durable operator flag.
The gateway accepts only configured `APP_URL` / `ADMIN_APP_URL` hosts, checks the
matching Origin for writes, and sets host-only cookies. On the public surface,
even the administrator receives a customer audience and `operator=false`.

Snapshot and key methods recheck durable user/tenant ownership, active status and
mailbox-verification marker. Customer snapshots scope request, key, wallet and
ledger queries to the tenant and remove procurement prices, pricing-reference
metadata and operational resources. Relay keys authenticate for verified active
customers and remain bound to their tenant/project and model permissions.

Changing `SUPERADMIN_EMAIL` is an administrator change, not an account rename or
data transfer. A new address gets a new tenant, project, and zero-balance wallet;
an existing address retains its own historical tenant. Bootstrap revokes the
former administrator's sessions/keys and demotes its role, preserving its tenant,
balance, ledger and usage. Changing back never reactivates revoked keys. Stop old
replicas before changing the configured administrator to avoid policy conflicts.
The new owner must still verify a code delivered to its mailbox.
