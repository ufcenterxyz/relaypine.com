# RelayPine

**An open-source, self-hosted API gateway for Claude, OpenAI and DeepSeek.**

[Website](https://relaypine.com) · [简体中文](README.zh-CN.md) · [Contributing](CONTRIBUTING.md) · [MIT license](LICENSE)

Route native API requests across multiple upstream keys, control their usage and budgets, and assign a separate SOCKS5 proxy to each key. RelayPine includes a Go gateway and a Next.js / HeroUI management console.

## What it does

- **Native protocols:** OpenAI Chat Completions and Responses, with image inputs and the Responses `image_generation` and `web_search` tools, and the Images API (GPT Image 2 and 2.5); Anthropic Messages and token counting; JSON and SSE streaming; OpenAI Flex processing at OpenAI's Flex prices.
- **DeepSeek's official API:** one DeepSeek key serves Chat Completions, Responses, Messages and token counting. A DeepSeek model keeps one ID on both base URLs and is billed at DeepSeek's peak or off-peak price, whichever period the request ran in. See [DeepSeek](#deepseek).
- **Multiple upstreams:** official OpenAI, Anthropic and DeepSeek hosts by default, plus configurable compatible hosts and authentication modes.
- **Key discovery and batch import:** verify credentials, discover models, and import a selection with matched official reference prices. Workspaces and rate limits are imported when the provider exposes them, and a DeepSeek key also shows its account balance. Discovery does not run paid inference.
- **Routing:** lowest load, highest remaining local budget, or a balanced strategy, with RPM, TPM, concurrency, and shared quota groups.
- **Backup routes:** when every official route for a model is failing, rejecting its key, rate-limited, or out of budget, Chat Completions and Messages fail over to OpenRouter or ZenMux under the same model name and customer price. DeepSeek models have no backup route: only DeepSeek's official API serves them.
- **Per-key egress:** direct connections or an assigned SOCKS5 proxy. A failed proxy does not silently fall back to a direct connection.
- **Usage accounting:** integer micro-USD balances, price snapshots, reservations, settlement, and separate upstream cost budgets.
- **Request inspection:** each request's details show the client's request body and the response it received, with conversations, tool calls, streamed output, and inline images rendered. Image generation calls and edits are stored with each image replaced by its size, so generated images never fill the database. Bodies are encrypted at rest and kept indefinitely by default; `REQUEST_BODY_RETENTION_DAYS` deletes them after a number of days, and `REQUEST_BODY_CAPTURE=false` stops recording. They are stored in MySQL, or in S3-compatible object storage (COS, S3, R2, MinIO) when `OBJECT_STORAGE_*` is set, where a bucket lifecycle rule moves old bodies to cheaper storage. Customers see their own workspace. The administrator sees every workspace and, for failed requests, the provider's reply that was withheld from the client.
- **Management UI:** English and Chinese, light and dark themes, email verification codes, isolated customer workspaces, and a separate administration domain.

Customers sign in with an email code at [relaypine.com](https://relaypine.com). The administrator uses [admin.relaypine.com](https://admin.relaypine.com) with the same verification flow. Each verified customer receives an isolated workspace with zero initial balance. Only the configured administrator can manage upstreams, prices, and audited balance credits. Team roles and online payment processing are not implemented.

## Quick start

Prerequisites: Go 1.26, Node.js 22.23.4 (`nvm install && nvm use` from the repository root), Yarn Classic, Python 3, and Docker Compose.

```sh
git clone https://github.com/ufcenterxyz/relaypine.com.git
cd relaypine.com
SUPERADMIN_EMAIL=you@example.com make setup
```

Setup creates local database credentials and an encryption key in `.env`. Configure these Mailgun values in that file using a verified sending domain:

```dotenv
MAILGUN_API_KEY=your-mailgun-api-key
MAILGUN_DOMAIN=mg.example.com
MAILGUN_FROM='RelayPine <login@mg.example.com>'
```

For a Mailgun EU domain, also set `MAILGUN_API_BASE=https://api.eu.mailgun.net`.

```sh
make infra
make gateway  # terminal 1
make console  # terminal 2
```

Open [localhost:4810](http://localhost:4810) for the customer console or [admin.localhost:4810](http://admin.localhost:4810) for administration. The latter requires the email configured in `SUPERADMIN_EMAIL`. Login requires the six-digit code delivered to that mailbox; there is no password or development-code bypass. Without Mailgun configuration, the services can start but cannot send login codes.

| Service | Local address |
| --- | --- |
| Customer console | `http://localhost:4810` |
| Administration | `http://admin.localhost:4810` |
| Gateway | `http://127.0.0.1:4811` |
| MySQL | `127.0.0.1:4812` |
| Redis | `127.0.0.1:4813` |

`SUPERADMIN_EMAIL` is required and validated at startup. It is not a list of administrators. Keep `.env` private and back up `MASTER_KEY` with your database: stored upstream secrets cannot be decrypted without it. Setup preserves an existing `.env`; supplying the email again only fills a missing administrator setting. See [.env.example](.env.example) for the remaining options.

## Configure the first route

1. **Upstreams:** choose the official OpenAI or Anthropic endpoint, the seeded **DeepSeek official** host, or add a compatible host.
2. **Credentials:** paste the upstream API key and verify it. Save the detected workspace when needed. Proxy, capacity overrides, and budgets are under advanced settings. Verifying a DeepSeek key lists its models and reads its account balance.
3. **Models & rates:** choose **Import from upstream**, select a saved key and models, then review their reference prices. Exact official matches receive the standard prices, any higher price for long prompts, OpenAI's Flex prices, and DeepSeek's off-peak prices, for sales and upstream cost at 1:1. Unknown models and custom hosts need explicit pricing before activation. Existing model IDs are skipped without overwriting their configuration. Use **Update reference prices** to review and apply the latest prices to existing models.
4. **Routing:** select the routing policy and any shared quota groups.
5. **Backup routes (optional):** under Upstreams, add an OpenRouter or ZenMux key. **Check key** confirms the key without paid inference and lists which enabled models the provider offers under their official names. Backups are tried only after every official route, in the order you set. OpenRouter shows the account balance with the API key itself; ZenMux needs its optional Management API key to show the balance. An OpenRouter key with its own credit cap also shows what that cap still allows.
6. Record an internal credit adjustment with a reason for the customer workspace, then create an access key in that workspace and call a priced model. Calls reserve and deduct the RelayPine balance using the captured model rates. New workspaces have no credit by default.

Published model lists are filtered by protocol, enabled state, and access-key permissions. An empty `/v1/models` response usually means there is no matching published model. No example model prices or spendable balances are seeded.

### Upstream API funding

Enter only a provider-issued API key. Keep cookies, login tokens and account exports out of the gateway. In **Upstreams → Keys and hosts**, set **API funding** to **Pay as you go** or **Subscription / pack**. Existing keys stay **Unclassified** until labeled.

Open **Upstreams → Usage** to see the last 30 days of completed requests, known tokens, failovers and gateway costs per credential. The report reads existing history on demand. Rotating a key preserves the credential’s history. Unknown usage, pending costs and booked upper bounds are shown separately.

A provider organization can draw from both included and purchased credits. Model access, rate limits and gateway costs do not identify which balance paid for a request. Check the organization’s billing records before assigning a funding label. Keep unverified keys unclassified.

In **Plans and packs**, record a monthly plan or quota pack once. Link each key drawing from it to that plan. Set a renewal or expiry date and update the remaining allowance manually. A blank balance means unknown. Zero means depleted. The dashboard flags plans due in the next seven days, past their date, or with no remaining allowance. Archive a plan to stop reminders while keeping its key links.

Verify resets and overage terms with the provider. Plan records do not change routing, rate limits, model prices, local budgets or settlement. A zero local key budget means no spending cap. Hosts with saved keys keep their original scheme, hostname and port. To change origin, add a host and supply the key again.

## Client connections

Keep your native SDK and replace its base URL and API key:

| Protocol | Local base URL | Supported endpoints |
| --- | --- | --- |
| OpenAI | `http://127.0.0.1:4811/openai/v1` | Chat Completions; Responses create, retrieve, delete; Images generate and edit; Models |
| Anthropic | `http://127.0.0.1:4811/anthropic` | Messages; Count tokens; Models |

Authenticate with your RelayPine `rp_live_…` access key using `Authorization: Bearer …`, or Anthropic's `x-api-key`. Upstream API keys remain on the server. An unknown, revoked or disabled key gets 401; when the gateway cannot check keys at all, for example because its database is unreachable, it answers 503 `service_unavailable` with `Retry-After: 5`, so clients retry instead of treating the key as invalid. Behind the hosted domain, the base URLs are `https://relaypine.com/openai/v1` and `https://relaypine.com/anthropic`. Chat Completions, Responses, Messages, Count tokens and both Models endpoints also answer without `/v1` (for example `/openai/chat/completions` and `/anthropic/messages`). An OpenAI client can therefore use `https://relaypine.com/openai` as its base URL for Chat Completions, Responses and Models, but the Images API needs `/openai/v1`. DeepSeek models are listed by, and callable through, both base URLs.

RelayPine preserves each provider's protocol and does not convert between OpenAI and Anthropic. It supports text and client-executed function tools. Responses also accepts a `namespace` tool, which Codex sends for its multi-agent tools, when every tool in it is a function tool. Anthropic Messages and Count tokens also accept inline base64 PNG/JPEG images in user content, including a user message's `tool_result.content`. Chat Completions and Responses accept OpenAI image inputs in user content, and Responses also in function and custom tool outputs, as https URLs or base64 PNG, JPEG, WebP or GIF data URLs; file IDs are refused. Each image first holds the most tokens it can cost on that model at its `detail` level (for example 3,001 on gpt-5.4 at `high`, and 36,001 at `auto` on GPT-6 Astra or on any model OpenAI has not documented), then settles at the input tokens OpenAI reports. Use `detail: "high"` or `"low"` to keep the hold small when sending many images. File inputs/references, audio, hosted tools other than Responses image generation, and background generation remain unsupported. A request moves to another route only after an upstream refused it before producing output: the request never left, or the upstream answered HTTP 401, 402, 403, 429, or 5xx. Each request tries at most three routes, official ones first. A request whose outcome is unknown, such as a connection that drops after the request was sent, is never replayed. Responses API calls and token counting never use a backup, because another provider cannot continue their stored state. A request that is not streamed must get its upstream reply within 90 seconds, or it fails with 503 `upstream_timeout`. Its reply starts only when it is complete, so stream requests that can take longer, such as high-quality images or long reasoning. A streamed request can wait for its upstream up to five minutes (15 for a Flex request): while nothing arrives, the gateway sends an SSE comment (`: keepalive`) every 15 seconds, starting the stream itself if needed, and an error after that arrives as an SSE error event.

Image generation uses the OpenAI Images API with GPT Image 2 or 2.5 models (`gpt-image-2`, `gpt-image-2.5-sunburst`, `gpt-image-2.5-flare`):

```ts
import OpenAI from "openai";

const client = new OpenAI({ baseURL: "https://relaypine.com/openai/v1", apiKey: process.env.RELAYPINE_API_KEY });
const result = await client.images.generate({
  model: "gpt-image-2",
  prompt: "A lighthouse at dusk, watercolor",
  size: "1024x1024",
  quality: "medium",
});
const png = Buffer.from(result.data![0].b64_json!, "base64");
```

On OpenAI models, Responses can also offer the `image_generation` tool (`tools: [{"type": "image_generation", "quality": "medium"}]`). The tool's image model (default `gpt-image-2`) is billed at its own rates on top of the text model's tokens, from OpenAI's `tool_usage`. Because OpenAI may omit or undercount that report, each generated image is billed at least at OpenAI's calculator value for its size and quality, and at its worst case when no report arrives. `max_tool_calls` (default 1, at most 4) bounds the images per response.

On OpenAI models, Responses can also offer the `web_search` tool, or `web_search_preview` (`tools: [{"type": "web_search", "user_location": {"type": "approximate", "country": "US"}}]`, with `include: ["web_search_call.action.sources"]` for every source the model consulted). Each search is billed at OpenAI's per-call price ($10 per 1,000; $25 for `web_search_preview` with a model that does not reason), and the pages the model reads are part of its input tokens. `max_tool_calls` (default 10, at most 20) bounds the calls per response, and each allowed call holds a full 128,000-token context window of input until the request settles, so a lower limit holds less. The request's usage shows `web_search_calls` and their price `web_search_micros`. Chat Completions `web_search_options` is not supported yet.

Responses and Chat Completions accept `service_tier: "flex"` for [OpenAI's Flex processing](https://developers.openai.com/api/docs/guides/flex-processing): slower, at OpenAI's Flex rates, for example $0.50 input, $0.025 cached input and $2.50 output per million tokens on gpt-6.1-terra, half its standard rates. Only models whose official reference price includes a Flex price take it, and only official OpenAI routes serve it, never a backup. A Flex request holds its Flex price and is billed at the tier OpenAI reports: Flex, or the standard rates if OpenAI ran it at the default tier. Web searches keep their per-call price. When OpenAI lacks Flex capacity, the client receives 429 `flex_unavailable` (type `resource_unavailable`) with OpenAI's `Retry-After`; nothing is charged, and the key keeps serving every other request. Retry later with backoff, or send the request without `service_tier: "flex"`. Stream Flex requests: a streamed one may run up to 15 minutes, while one that is not streamed must get its reply within 90 seconds.

Image requests are billed per token from the usage OpenAI reports: text input, input images and generated image tokens at their published rates. Each request first holds the worst case for its size, quality and image count, and settles at the actual amount. Edits accept uploaded PNG, JPEG or WebP images and base64 data URLs, not file IDs or remote URLs.

For a configured model that supports vision:

```ts
import Anthropic from "@anthropic-ai/sdk";
import { readFile } from "node:fs/promises";

const client = new Anthropic({
  apiKey: process.env.RELAYPINE_API_KEY,
  baseURL: "https://relaypine.com/anthropic",
});
await client.messages.create({
  model: "your-enabled-vision-model",
  max_tokens: 256,
  messages: [{ role: "user", content: [
    { type: "image", source: {
      type: "base64", media_type: "image/png",
      data: (await readFile("screenshot.png")).toString("base64"),
    } },
    { type: "text", text: "Describe this image." },
  ] }],
});
```

The default limits are 20 images and **2 MiB** for the entire JSON request, including base64 and text. Image-enabled deepseek-flash allows up to 600 images. Only the official DeepSeek route accepts more than 20. Anthropic Flash image requests can reach 8 MiB total, with at most 2 MiB per base64 image and 2 MiB for all other content. Local decoding limits are 8,000 pixels per axis, 16 million pixels per image, and 32 million pixels in total. All limits apply together. Only complete static PNG/JPEG files with a matching media type are accepted. Resize or crop before encoding; JPEG compression may help photographs fit, while PNG often suits text and diagrams. Base64 adds roughly one third to the binary size, so leave room for JSON and text. RelayPine forwards the image payload without resizing or recompressing it. Image data never appears in operational logs; like the rest of the request body, it is kept encrypted for request inspection.

Anthropic workspace headers come from the saved upstream credential. Only explicitly supported `anthropic-beta` capabilities are accepted; unknown betas and `fallbacks` are rejected before forwarding. The Anthropic SDK's `?beta=true` is accepted on Messages and token counting. See [Anthropic compatibility](docs/anthropic-compatibility.md), [DeepSeek compatibility](docs/deepseek-compatibility.md) (Chinese) and the [HTTP contract](contracts/http.md).

## DeepSeek

DeepSeek models are served by DeepSeek's official API. DeepSeek processes requests in the People's Republic of China under its terms and privacy policy, and PRC law governs them. RelayPine is not affiliated with DeepSeek.

**Setup.** The gateway seeds a **DeepSeek official** host (`deepseek-official`) whose addresses are fixed: `https://api.deepseek.com` for the OpenAI format and `https://api.deepseek.com/anthropic` for the Anthropic format, both with Bearer authentication. Add a key to it (preferably from a DeepSeek account used only by RelayPine, funded in USD), verify it, and import `deepseek-flash` and `deepseek-v4-pro`. A key defaults to 10,000 RPM, 100,000,000 TPM and 10 concurrent requests, and to no quota group: DeepSeek publishes no per-key limits and limits concurrency per account (2,500 requests on deepseek-flash, 500 on deepseek-v4-pro), so give keys of one account one shared group, and each account its own. The concurrency default is sized for the gateway's memory but does not cap it, since every quota group, and every key outside one, adds its own concurrent requests (keys in one group share the group's lowest limit): budget 10–15 MiB of gateway memory per concurrent DeepSeek request before adding keys or raising a key's concurrency (see the [deployment notes](k8s/README.md#gateway-memory)). An OpenAI- or Anthropic-provider host pointing at `api.deepseek.com` can no longer be saved enabled; move its key to DeepSeek official.

**Prices.** DeepSeek charges half its peak price off-peak. Peak hours are Monday to Friday, 01:00–04:00 and 06:00–10:00 UTC, except Chinese statutory public holidays. Weekends are off-peak all day, make-up working days included; weekday rest days of a holiday period that are not statutory holidays are billed at peak. A request is billed off-peak only when it runs entirely outside peak hours, with a minute to spare at both ends; holds always use the peak price. Holiday dates are verified through 2027; later lunar holidays bill at peak until the data is updated. The gateway rechecks DeepSeek's price page every six hours; while the page no longer matches the stored off-peak prices, everything settles at peak and customers see only peak prices. Costs are recorded at DeepSeek's USD list; an account funded in CNY pays DeepSeek's CNY prices, so its recorded cost is an estimate. Manual rates replace both prices and remove off-peak pricing for charges and cost alike.

**Behaviour.** DeepSeek's Responses API is stateless: `previous_response_id` is refused and stored responses cannot be retrieved, so send earlier output items, reasoning included, in `input`. `deepseek-v4-pro` reads text only and receives each image as the text `[Unsupported Image]`. A request without an output limit gets 8,192 tokens with thinking off, 131,072 at effort `max` or `ultra`, and 65,536 otherwise; Messages requests hold DeepSeek's full output limit (393,216 tokens, or the model's upstream output limit if larger) unless thinking is off, because DeepSeek may raise `max_tokens`. Live web search, `safety_check` other than `{"level":"low"}` and `title` other than `{"enabled":false}` are refused because their cost cannot be bounded, and image generation and Flex because DeepSeek offers neither. Long requests should stream: a DeepSeek request may run up to 90 minutes, and a non-streamed one receives a newline every 15 seconds while it waits. A request that ends without usage releases the customer's hold at once; its upstream cost is recorded as an upper bound after 24 hours.

**Coding agents.** Requests are limited to 2 MiB, about 300,000–600,000 tokens, so keep automatic compaction below 300,000 tokens and do not use the `[1m]` suffix. Claude Code:

```sh
export ANTHROPIC_BASE_URL=https://relaypine.com/anthropic
export ANTHROPIC_AUTH_TOKEN=<RelayPine API key>
export ANTHROPIC_MODEL=deepseek-flash
export ANTHROPIC_DEFAULT_OPUS_MODEL=deepseek-flash
export ANTHROPIC_DEFAULT_SONNET_MODEL=deepseek-flash
export ANTHROPIC_DEFAULT_HAIKU_MODEL=deepseek-flash
export CLAUDE_CODE_SUBAGENT_MODEL=deepseek-flash
export CLAUDE_CODE_AUTO_COMPACT_WINDOW=300000
# Optional: run deepseek-v4-pro as the main model.
# deepseek-v4-pro reads text only: images reach it as [Unsupported Image].
# export ANTHROPIC_MODEL=deepseek-v4-pro
```

Claude Code sends pasted screenshots to whichever model it runs and cannot tell which models read text only, so every model above, the small model for background tasks (`ANTHROPIC_DEFAULT_HAIKU_MODEL`) included, is `deepseek-flash`, which accepts images. Uncomment the last line to run `deepseek-v4-pro` as the main model. DeepSeek's web search is not available through RelayPine, so deny Claude Code's WebSearch tool in `settings.json`: `"permissions": {"deny": ["WebSearch"]}`. Codex (`~/.codex/config.toml`):

```toml
model = "deepseek-v4-pro"
model_provider = "relaypine"
model_context_window = 300000
model_auto_compact_token_limit = 250000
web_search = "disabled"

[model_providers.relaypine]
name = "RelayPine"
base_url = "https://relaypine.com/openai/v1"
wire_api = "responses"
env_key = "RELAYPINE_API_KEY"
```

The `web_search` line is optional with Codex's default sandbox: Codex's default cached search tool (`external_web_access: false`) is removed before the request reaches DeepSeek, and only live web search is refused. Keep the line, or set `"cached"`, when Codex runs with `--yolo` or another full-access sandbox, where it defaults to live search. A Codex model catalog based on DeepSeek's `models.json`, with a 300,000-token context window and text-only `deepseek-v4-pro`, adds reasoning levels; the rest of DeepSeek's catalog, its `multi_agent_version` included, works as is. See the [DeepSeek guide](docs/deepseek-compatibility.md#在编程-agent-中使用).

## Limits and accounting

Budgets are **local accounting limits**, not live provider balances. Credential discovery imports limits only when the API exposes them with the supplied key's permissions. Otherwise, it uses conservative local defaults of 60 RPM, 100,000 TPM, and 10 concurrent requests; these are not provider guarantees. Unknown keys on one endpoint share a default quota group until configured otherwise. DeepSeek keys are the exception: see [DeepSeek](#deepseek).

**Rate limits.** A request is admitted to the current minute of its tenant, access key, credential, and quota-group buckets with a realistic token estimate: about one token per four bytes of text, each image's bound, and the output limit. A bucket admits while its minute is below its TPM, so one large request still runs on an idle key; later requests wait for the next minute or for settlement. When a request settles, its estimate becomes the tokens it used, and a route that refused it returns the whole estimate. When a provider answers 429 for one model's rate limit, only that model is paused on that key, for the Retry-After time. Other models keep using the key. A billing, quota or spend refusal pauses the whole key for at least five minutes. On DeepSeek, a 429 means the account's concurrency is full and pauses the model on the key and its group for Retry-After or five seconds; a 402 means the balance is exhausted and pauses that key alone for at least five minutes. Tokens are counted the way each provider counts them. OpenAI counts every input token, cached or not, plus the output. Anthropic limits input (ITPM) and output (OTPM) separately: uncached input and cache writes count, while cache reads (except on Claude Haiku 3.5), output and `max_tokens` do not. An Anthropic key's TPM is therefore its ITPM, and its output limit is left to Anthropic. The local defaults only protect keys whose real limits are unknown. OpenAI and Anthropic state a key's per-minute limits on every response, and the Upstreams page shows the latest ones for each key and model next to its local limits. Set each credential's limits to its provider tier, especially for agents that send long contexts, or a 100,000 TPM key admits only about one such request at a time. Each workspace also has a requests-per-minute and a concurrency limit, shared by all its API keys and set on the Routing page. The defaults, 120 and 10, are low for agents that run many requests at once. A 429 says which limit refused the request: the workspace's, the API key's requests per minute, or upstream capacity (`All eligible upstream capacity is in use`). Its `Retry-After` says when that limit next has room.

**Output limits.** A request that names no output limit is sent with the model's configured output cap: `max_completion_tokens` for Chat Completions (`max_tokens` to a backup), `max_output_tokens` for Responses, and `max_tokens` for Messages. The cap also sizes the balance hold. OpenAI counts the output limit against its own rate limits, so high-volume clients should send a realistic limit. DeepSeek models use the defaults of their thinking mode instead, and may be capped up to 393,216 tokens, or up to the model's upstream output limit when that is larger.

**Long prompts.** Some models cost more when the prompt is long: OpenAI's gpt-6.x, gpt-5.6, gpt-5.5 and gpt-5.4 (not its mini and nano) above 272K input tokens, and Claude Haiku 5.5 above 100K tokens. Reference pricing imports these long context rates with the standard ones, and an operator can set them on a manually priced model. A request whose prompt, cache reads and writes included, is above the threshold is charged entirely at the long context rates, as the provider bills it, and the request log marks it. The balance hold uses those rates whenever the request's input bound is above the threshold. Every other model, DeepSeek's included, has one price for every prompt length it accepts. A model whose reference price was saved before long context rates were recorded refuses requests whose input bound exceeds its standard price range until **Update reference prices** is applied.

**Flex processing.** Reference pricing imports OpenAI's Flex prices, long context ones included, with the standard prices. A model priced before Flex prices were recorded refuses `service_tier: "flex"` until **Update reference prices** is applied. Manual prices have no Flex price.

Enabled models must have metered pricing with positive input/output sales and cost rates. Reference pricing reads the providers’ current public price tables (OpenAI's and Anthropic's pricing pages, and DeepSeek's at `https://api-docs.deepseek.com/quick_start/pricing.md`); the model-list APIs themselves do not expose these rates. The console shows the source and check time, previews changes, and applies selected updates with version checks. Official reference pricing is restricted to the matching official upstream among primary routes (a configured backup route can also carry an OpenAI or Anthropic model, never a DeepSeek one); compatible hosts need explicit rates. A price is a reference, not an account-specific invoice or negotiated discount.

A request served by a backup is charged at the model's normal price. Its upstream cost is recorded at the model's upstream cost rates, an estimate of the provider's price; spending limits for a backup are set in the OpenRouter or ZenMux account. A refused attempt has no upstream cost, and the administrator's request log shows every route tried.

For image requests, the conservative input bound excludes only the logical base64 length of validated images from the existing text/body estimate, then adds `2 * ceil(width / 28) * ceil(height / 28) + 256` per image (1,025 tokens per image for a DeepSeek model, DeepSeek's cap plus one). The same image bound feeds monetary reservations, the long context price check of the hold, and TPM admission, where text counts about one token per four bytes instead of the conservative bound; final charges use verified upstream usage. This does not reduce the 2 MiB HTTP limit. Explicit `count_tokens` requests are free of RelayPine monetary charges but still subject to access and capacity checks; the gateway does not automatically call that endpoint before generation.

Historical `usage_only` requests retain their original accounting snapshots. Migrating a model to metered pricing affects future requests only: it never rewrites old charges or gives a workspace credit. Import and price updates preserve access-key permissions and upstream budgets. Authentication, RPM, TPM, concurrency, output limits, and proxy rules still apply. Internal balance adjustments do not charge a payment method or add credit to an upstream provider. See [usage and budgets](docs/commercial-billing.md) for settlement behavior.

## Development

```sh
make check             # Go vet, TypeScript, ESLint
make test              # Go tests with the race detector
make test-integration  # dedicated local MySQL test schema and Redis
make build             # gateway binary and console production build
```

Integration tests run packages serially and use the separate `relaypine_test` schema. Do not point test variables at an application database. CI provisions disposable MySQL and Redis services. Tests use injected mail senders and mock upstreams. Opt-in live tests call real providers and are described in [operations](docs/operations.md), including the DeepSeek one (`RELAYPINE_LIVE_DEEPSEEK_KEY`).

```text
apps/console/       Next.js and HeroUI console and landing page
services/gateway/   Go relay, access control, scheduling, accounting
contracts/         HTTP API contract
docs/              Architecture, compatibility, and operations
k8s/               Maintainer deployment manifests
```

The manifests and tag-triggered deployment workflow target the maintainer's hosted service. Forks must supply their own infrastructure, domain, administrator email, registry, and secrets; the hosted deployment job is disabled outside this repository. See [deployment notes](k8s/README.md) and [operations](docs/operations.md). Architecture documents also include future design proposals; this README describes the implemented scope.

## Contributing and security

Bug reports and focused pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately through [GitHub security advisories](https://github.com/ufcenterxyz/relaypine.com/security/advisories/new), following [SECURITY.md](SECURITY.md).

RelayPine is distributed under the [MIT license](LICENSE).
