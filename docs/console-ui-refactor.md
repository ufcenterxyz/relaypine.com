# Console UI refactor plan

Target release: `dev-tag/v0.1.38`. Scope: `apps/console` only. The gateway is not changed.

This document is the plan the refactor was built from: what was reviewed, what was found, the
design rules every page now follows, and the new UI and interaction for each page.

## 1. What was reviewed and how

Every page on both surfaces was captured and read, in light and dark, at 1440×900 and 390×844:

- Customer surface: landing, sign-in dialog (email step, code step), Overview, API keys, Models & rates,
  Usage, Balance & ledger, request detail (all tabs).
- Admin surface: Overview, API keys, Models & rates (catalog, add/edit, import wizard, reference
  price update), Upstreams (hosts, credentials, backups), Egress proxies, Routing, Workspaces,
  Usage, request detail.
- States: every dialog, the account menu, both phone drawers, loading, load failure, and an empty
  workspace on every customer page.

That is 64 page states, 57 interaction states and 10 empty-workspace states (611 images). Keyboard
behaviour was measured in a real browser (Tab inside dialogs, Escape, focus after Refresh, required
selects), and table overflow was measured per page and viewport.

The result was 278 candidate findings. After an adversarial verification pass 271 are confirmed
(1 blocker, 54 major, 168 minor, 48 nit) and 6 are refuted. A consistency pass found 22
cross-page inconsistencies (the same job drawn three ways), and a gap pass listed 22 things the
review did not cover.

Known coverage gaps, stated so the plan does not pretend otherwise:

- The seed data has no DeepSeek, usage-only, disabled, image, Flex or long-context model, and no
  failed or usage-unknown request with a body. Those states were reviewed from code only.
- No viewport between 390 and 1440 was captured, although the CSS has breakpoints at 520, 720,
  900, 1024 and 1280.
- Dark mode was not captured for the empty, loading and error states.
- No write-action failure was captured (only a failed read).

Section 9 adds all four to the verification matrix.

## 2. Principles

1. **Keep the visual language.** Same tokens, fonts, radii and palette. The refactor changes
   structure, interaction and correctness, not the look.
2. **Never present a cap as a total.** The snapshot returns at most 100 requests, 100 ledger
   entries and 500 keys or workspaces. Every count says when it is at a cap.
3. **One pattern per job.** One table, one toolbar, one dialog, one status chip, one empty state,
   one error state.
4. **Nothing loses focus.** A busy control stays focused, a dialog keeps Tab inside it, a failed
   submit moves focus to the error.
5. **Every page works at every width.** 390, 768, 1024 and 1440 are all first-class.
6. **Console only.** Anything that needs a gateway change is listed in section 8, not faked in
   the UI.
7. **Two languages.** English and Chinese, switched in the product.

## 3. System rules

### 3.1 Buttons and page-header actions

- Two tiers in a page header: primary (filled accent) and secondary (bordered). No ghost buttons.
- One primary per header: the page's main create action. Every create action has a leading "+".
- An Add dialog's primary button names the action ("Add API host", "Add proxy", "Add model",
  "Create API key", "Add credential"). Edit dialogs use "Save changes".
- A destructive confirmation's primary button names the action ("Disable Tokyo exit",
  "Revoke Production app") in danger colour.
- On a phone two header actions form an equal-width two-column grid; three or more become one
  full-width primary plus a "More" menu.
- A busy button keeps focus: `aria-busy="true"`, a spinner, still focusable, presses ignored. It
  is never `disabled` while focused.

### 3.2 Status

One `Status` component: sentence case, a leading dot, four tones (positive, warning, danger,
neutral). Raw values never reach the screen.

| Source | Value | Label | Tone |
| --- | --- | --- | --- |
| `request.status` | `completed`, `success` | Completed | positive |
| | `failed`, `error` | Failed | danger |
| | `canceled` | Canceled | neutral |
| | `not_sent` | Not sent | warning |
| | `in_progress` | In progress | neutral |
| | `pending_usage` | Billing pending | warning |
| | `unknown` | Usage unknown | neutral |
| | `usage_unavailable` | Usage unavailable | warning |
| `request.cost_status` | `pending` | Cost pending | warning |
| | `untracked` | Not tracked | neutral |
| | `bounded` | Upper bound | warning |
| Resource | enabled | Enabled (keys: Active) | positive |
| | disabled | Disabled (keys: Revoked) | neutral |
| `tenant.status` | `active` | Active | positive |
| | anything else | Suspended | warning |
| Credential health (derived) | | Healthy, Failing, Idle, Budget used up, Disabled | positive, danger, neutral, warning, neutral |

"Usage unknown" appears once per row: in the status chip or the tokens cell, never both.

### 3.3 Metric strip

One `MetricStrip`: a white band with hairline borders. Each tile has a label, a tabular value,
an optional caption, an optional icon and an optional link. Captions stay visible at 390px, where
the strip is a 2×2 grid.

### 3.4 Lists

- Every page whose main content is a table is a `ListPage`: the header and toolbar stay, only the
  rows scroll, the column header is sticky, and a footer line carries the count and the scope note.
- One `ListToolbar`: a bordered band holding filter tabs with counts, the search box and selects,
  with "Showing X of Y" on the right.
- One `DataTable`:
  - columns are `{ key, label, align, width, className }`; the first column is a row header;
  - numbers are right-aligned with tabular figures;
  - rows are 44px for one line and 56px for two;
  - an icon button is a 32px box inside a 44px hit area, so it no longer sets the row height;
  - a scroll shadow shows when the table is wider than its container;
  - sorting and row click are optional. Row click is for pointers; the Details button stays the
    keyboard control.
- Below 720px a table becomes a card list: the primary identifier with its mono id, one meta line
  with the two most useful figures, the status chip and the row action. Nothing scrolls sideways
  on a phone.
- One `Pager`: 25 rows per page, "1–25 of 66", Previous and Next. It returns to page 1 when a
  filter changes.
- Search placeholders name what they match.

### 3.5 Dialogs

- One `Dialog` wrapper. Tab and Shift+Tab stay inside it; Escape closes it and returns focus to
  the trigger; while a request is in flight Escape and Close remain available, the request
  finishes in the background and reports through a toast.
- The header is a mono-uppercase eyebrow naming the resource plus the title. The title is the
  accessible name; a description is the first element of the body and is the accessible
  description. Add and Edit have different descriptions.
- Required fields are marked and exposed (`isRequired`), with one "Required" legend per form.
- Validation errors sit on the field. A failed submit moves focus to the first invalid field, and
  an error inside a collapsed section expands it first.
- A required `Select` uses `disallowEmptySelection`.
- Footer order is: secondary actions, then Cancel, then the primary button.
- A confirmation names the resource and states the impact.

### 3.6 Empty, loading and error states

- Empty: one bordered card with an icon, a title, one sentence and one primary action.
- Loading: the shell (sidebar, topbar) stays and the content area shows a generic skeleton.
- Load failure: the shell stays with an error panel in the content area. Navigation, sign-out and
  the theme toggle keep working.
- Refresh failure: a dismissible banner at the top of the content area with Try again; the stale
  data stays visible.
- Route level: `app/error.tsx` keeps the console shell for `/app`; `app/not-found.tsx` exists; a
  forbidden section redirects without flashing an empty state.

### 3.7 Numbers, money and dates

- Money is two decimals. An amount below one cent that is not zero shows up to six decimals
  ("$0.000133") with the exact value in the tooltip. One precision per strip.
- A list date is "Dec 6, 2026, 14:32" inside a `<time>` whose tooltip has seconds and the time
  zone. Dialogs show the full timestamp.
- Counts use grouped digits everywhere, never compact notation.
- Every formatter takes the active locale.

### 3.8 Copy

- One term per concept: an upstream key is a "credential", wallet history is the "Ledger", prices
  are "Rates", a model with no rates is "Usage only" or "Not priced".
- No raw enums, no truncation without a tooltip or a way to read the rest, no sentence printed
  twice, and plurals that read "Import 1 model".

### 3.9 Languages

- A `LocaleProvider` and `useT()`; an EN / 中文 toggle in the console topbar and the landing
  header; the choice is stored in `localStorage`; a first visit follows `navigator.language`;
  `<html lang>` follows the choice.
- The font stack gains CJK fallbacks, so Chinese is not rendered in a different typeface.
- Every string exists in both dictionaries and both type-check.

### 3.10 Accessibility

- A skip link and a document title per page.
- Row actions have unique names ("Revoke Production app").
- Control borders reach 3:1 (`--rp-control-line`).
- Inputs and OTP cells show a 2px focus ring.
- Result counts are announced; segmented filters have `role="group"`.
- Touch targets are at least 44px on coarse pointers.
- Reduced motion disables HeroUI's dialog and dropdown animations.
- The first table column is a row header.

## 4. Shell

Now: no skip link, no page titles, a breadcrumb that is not a link, a Refresh button that drops
focus, no "last updated", an account menu that repeats the trigger and holds one item, the phone
drawer clips the account row, a load failure replaces the whole shell, the loading skeleton is
Overview-shaped, the theme never follows the OS on first visit.

New:

- **Skip link** "Skip to content" as the first tab stop, targeting the content region.
- **Document title** per page: "Usage · RelayPine Console", "Usage · RelayPine Admin".
- **Topbar**: `Workspace › Page`, where the workspace links to `/app`. Next to it, "Updated
  14:32" from the last successful fetch. Refresh keeps focus and spins its icon.
- **Admin badge** in the sidebar brand row: "Console · Admin" on the admin surface.
- **Account menu**: no repeated identity block; items are the signed-in address (read-only),
  the theme toggle and Sign out.
- **Phone drawer**: the account row is pinned at the bottom and never clipped.
- **Loading and failure**: the shell stays (section 3.6).
- **Theme**: follows the OS on first visit; the toggle switches light and dark.
- **Language toggle** in the topbar (section 3.9).
- **Navigation groups**: "Workspace" (Overview, API keys, Models & rates, Usage, Balance & ledger)
  and "Operations" (Upstreams, Egress proxies, Routing, Workspaces).

## 5. Pages

### 5.1 Landing page and sign-in

Now: a signed-in visitor sees the anonymous page with no way into the console; the quickstart
hard-codes `https://relaypine.com`; nothing says a new workspace starts at $0.00; the phone
simulator drops to 7–9px type; the code step breaks the email address mid-word; primary controls
are under 44px; there is no language switch; a waitlist mode exists that no route can reach.

New:

- **Session**: on mount the page calls `GET /api/auth/me`. A signed-in visitor gets "Open
  console" as a real link to `/app` in the header and the final call to action, and the sign-in
  dialog does not open.
- **Base URL**: the quickstart and the integration dialog use `app_url` from
  `GET /api/auth/config`, falling back to the page origin.
- **Zero balance**: one muted line under the final call to action and in the sign-in dialog:
  "New workspaces start with a $0.00 balance. An administrator adds credit before requests run."
- **Phone**: simulator body text is at least 11px, controls at least 36px, segmented buttons at
  least 44px; the primary conversion controls are at least 44px.
- **Code step**: the address is shown in one piece (smaller mono type, wrap only when it cannot
  fit); the resend control is a button reading "Resend in 0:59".
- **Header**: language toggle; Sign in and Get started lose the "opens in a new tab" arrow.
- **Footer**: the provider disclaimer stays visible on phones; the copyright line carries a year.
- **Removed**: the dead waitlist mode, its strings and the unreachable `/app/waitlist` page.

### 5.2 Overview — customer

Now: the Requests tile shows 100 because that is the snapshot cap; the chart legend does not add
up to the tile; failed requests are two 3px dashes; the "last 28 requests" label disappears below
1280px; the setup checklist is below the fold on an empty workspace; "View all" appears twice;
the integration dialog is a dead end.

New:

- **Metric strip**: Available balance (caption "after active reservations"), Spend in the loaded
  history, Requests ("latest 100 in this snapshot", with the success rate), Active keys ("n of m").
- **Request activity**: the last 28 requests as bars, oldest to newest, with the time range under
  the axis instead of "Earlier / Latest". Error bars are full width and at least 6px tall. The
  legend counts the bars that are drawn, so they add up. The scope label is always visible. A
  screen reader gets the same numbers as a sentence.
- **Recent requests**: the last 8, with Time, Model, Status, Tokens, Charge and Details. The row
  opens the request detail. One "View all" link.
- **Empty workspace**: the setup checklist comes first; the chart and the table are not rendered.
- **Integration dialog**: a footer with Close, plus "Create API key" when the workspace has none.

### 5.3 Overview — admin

Now: the admin Overview is the customer page. An operator sees no gateway state.

New: a "Gateway overview" above the operator's own workspace.

- **Gateway strip**: API hosts (enabled / total), Credentials (enabled / total), Models (enabled /
  total, with the number needing pricing), Egress proxies (enabled / total), Workspaces.
- **Needs attention**: only when something needs action. Each row is a sentence with a link:
  credentials whose budget is used up, disabled hosts, models that are not priced, disabled
  proxies, workspaces with no balance in the loaded history, and an error rate above 20% in the
  loaded requests. Links go to the page with the matching filter applied.
- **Recent traffic**: the same activity chart and recent requests as the customer page, with the
  Workspace column.
- **Your workspace**: one compact card with the operator's own balance, key count and a link to
  API keys.

### 5.4 API keys

Now: at 1440 the table is about 560px wider than its container, so Status, Requests/minute,
Created and Revoke are off-screen; the Model cell prints raw comma-joined IDs; there is no
search, filter, sort or pager; there is no last-used information; the create dialog asks for
comma-separated model IDs; the secret dialog has only Close; the SDK base URLs section duplicates
the Overview; revoked rows look like active ones.

New:

- **Columns**: Name (with the prefix in mono beneath), Model access ("All enabled models" or "n
  models" with the list in a popover), Requests / minute, Status, Last used, Created, Actions.
  Six columns fit at 1440.
- **Last used** is the newest request for that key in the loaded history, or "No requests in the
  loaded history". The column header says so.
- **Toolbar**: search by name or prefix, an All / Active / Revoked filter with counts, and a pager.
- **Revoked rows** are muted and have no action; the action cell is empty for a screen reader.
- **Create dialog**: Name; Model access as a multi-select of the enabled models with an "All
  enabled models" switch; Requests / minute with its unit and the 1–10,000 range.
- **Secret dialog**: the key name, the secret with Copy, the base URLs, the scope (models and rate
  limit), and a confirmation when it is closed without copying.
- **Rotation guidance**: the create dialog and the revoke confirmation say to create the new key,
  deploy it, then revoke the old one.
- **Removed**: the SDK base URLs section (it lives on Overview and in the integration dialog).
- **Admin surface**: a note that this page shows the operator's own workspace, with a link to
  Workspaces.

### 5.5 Models & rates — customer

Now: on a phone no price is visible; "Over 272K: $2.50" does not say tokens; the Flex long-context
tier is billed but not shown; the header scrolls away; a row offers no way to call the model; the
provider filter offers DeepSeek when there is none; operator wording leaks in.

New:

- **Columns**: Model (name, copyable ID, provider mark, context window and output limit as
  meta), Input, Output, Cached input, Cache write. Prices are right-aligned per 1M tokens.
- **Tiers**: long-context and Flex prices live in a "Pricing tiers" popover on the model, each
  labelled with its threshold in tokens and what it covers.
- **Toolbar**: search by name or ID, a provider filter that lists only providers present, sort by
  name or input price, and Enabled / Disabled tabs with counts.
- **Row actions**: Copy ID, "View usage" (Usage filtered to the model), "Call this model" (the
  integration snippet with the model selected).
- **Phone**: cards with a 2×2 price grid.
- **Copy**: "Cache write $0.00" reads "Not charged"; no operator wording; the page description
  lists what the page shows.
- **Freshness**: when a model carries a verified reference price, the popover shows the date it
  was checked.

### 5.6 Usage and request detail

Now: the list stops at 100 requests and says so only in a footnote; search then reports a false
"No matching results"; there is no key or workspace filter; the Errors tab shows billing-pending
rows and never the error code; status chips print raw enums; only the eye icon opens a request;
the detail has no URL; a failed request opens on a tab that does not mention the failure; the
dialog resizes per tab.

New:

- **Columns**: Time, Model, Key (name; admin: Workspace and Key), Status, Tokens, Latency, Charge,
  Details. The row opens the detail.
- **Toolbar**: All / Completed / Errors with counts; search over model, request ID, status, error
  code and (admin) workspace and key; key and workspace selects; removable filter chips; pager.
- **Errors** means `error_code` is set. The error code is shown beside the status.
- **Footer**: "Showing X of the 100 most recent requests in this snapshot."
- **URL state**: `?status=&key=&model=&workspace=&q=&request=`. A request id opens the detail, so
  a link to a request can be shared and survives a refresh.
- **Detail dialog**:
  - a compact header: model, status chip, request ID with Copy, full timestamp;
  - a failed request opens on the Response tab with the error code and message first;
  - fixed height with one scrolling body; the raw body has its own height cap;
  - the long-text preview is 400 characters with "Show all";
  - the overview no longer repeats the header facts;
  - admin sees workspace and credential names, the upstream trail, and a deleted credential is
    named as such.

### 5.7 Balance & ledger

Now: the ledger stops at 100 entries, so the credit that created the balance can be unreachable;
there is no filter or search; the credit reason is cut off behind an operator id; the Reference
cell is not a link; the explainer card outranks the ledger; there is no funding guidance.

New:

- **Balance strip**: Available, Reserved, Total, with the accounting explanation in an info
  popover.
- **Zero balance**: a banner: "Requests need a positive balance. Ask your workspace administrator
  to add credit."
- **Ledger** as a list page: Date (with year and time), Type (Charge, Credit, Adjustment), Reference
  (shortened, with the full value in a tooltip; a charge links to its request), Reason (wrapped,
  readable in full), Amount (right-aligned, signed, credits in green).
- **Toolbar**: All / Charges / Credits with counts, search over reference and reason, pager, and
  "Export CSV" for the loaded entries.
- **Footer**: "Showing X of the 100 most recent ledger entries."
- A zero-amount charge reads "No charge".

### 5.8 Upstreams

Now: the credentials table cannot say which key is healthy; "Available budget" reads like the
provider's credit; the edit dialog never names the credential; the disable confirmation states no
impact; with Advanced settings open the dialog scrolls its labels away; "Save without verification"
is hidden; secrets cannot be revealed while typing; the empty backup section is a 323px card.

New:

- **Hosts table**: Name (base URL beneath, the two DeepSeek URLs labelled), Provider, Auth, Status,
  Credentials (count), Actions.
- **Credentials table**: Name (quota group and proxy as labelled chips), Host, Health, Budget,
  Priority, Status, Actions.
- **Health** is derived from the loaded requests: "Healthy" with the success rate, "Failing" with
  the last error, "Idle" when there are no recent requests, "Budget used up", or "Disabled".
- **Budget**: spent against the local cap as a thin bar, "No local cap" when it is zero, and a
  tooltip that says it is a RelayPine cap, not the provider balance.
- **Dialogs**:
  - Edit credential is titled with the credential name and shows its host as text;
  - the header and footer stay fixed while the body scrolls;
  - "Save without verification" sits in the footer beside "Verify key";
  - secret fields have a reveal toggle while typing;
  - Priority says "Higher numbers win";
  - the host picker marks disabled hosts.
- **Disable confirmation** names the resource and the impact: how many credentials or models are
  affected, and whether traffic can move elsewhere.
- **Backup routes**: when there are none, one line with one "Add backup" button.
- **Summary**: one line of counts, not a strip of tiles.

### 5.9 Egress proxies

Now: the masked connection is percent-encoded (`socks5://%E2%80%A2…`); the enable/disable action
is clipped at 1440; nothing says which credentials use a proxy; the disable confirmation says the
opposite of what the gateway does; the whole URL is typed blind.

New:

- **Columns**: Name, Connection (`socks5://••••:••••@192.0.2.10:1080`), Used by (count with the
  names in a popover, or "Not assigned"), Status, Actions.
- **Disable confirmation**: "Requests routed through this proxy will fail. The n credentials
  assigned to it cannot serve traffic until you re-enable it or you assign another proxy. The
  gateway does not fall back to a direct connection."
- **Add dialog**: "Add proxy" as the primary button; the URL field has a reveal toggle and its
  error on the field.
- **Edit dialog**: shows the current masked connection as read-only; an empty URL keeps it.
- **Credential dialog**: assigning a disabled proxy shows a warning.
- **Policy note**: one info line above the table, not a footnote card.

### 5.10 Models & rates — admin

Now: the catalog shows no upstream cost or margin; the reference price dialog is a 26-row wall;
import step 2 lists 13 disabled rows before the one available model; a usage-only model is shown
as "Not priced" and saving it switches it to metered; "Needs pricing" is a dead end; the header
scrolls away; plurals read "Import 1 models".

New:

- **Toolbar**: All / Enabled / Needs pricing / Disabled tabs with counts; search over name, public
  ID and upstream ID; provider filter. The tabs replace the metric strip.
- **Columns**: Model (name, copyable public ID, upstream ID), Provider, Billing mode, Sales rates
  (input and output, with cached and cache write in a popover), Cost rates, Margin (input and
  output percentage), Status, Actions.
- **Needs pricing** filters the table. Enabling a metered model with no rates opens the Edit
  dialog with the rate fields focused and a message, instead of failing with a toast.
- **Edit dialog**: a usage-only model reads "Usage only" and stays usage-only unless the operator
  changes the billing mode. The gateway refuses to enable a usage-only model, so the dialog says
  to set rates and switch to Metered first. Rate fields carry the unit "USD per 1M tokens". The
  disable confirmation names the model.
- **Reference price dialog**: search, a "Changed only" switch, a summary line ("3 of 26 prices
  changed"), changed rows first, a sticky header, and the note that the preview expires in 15
  minutes.
- **Import wizard**:
  - already-configured models sit in a collapsed "Already configured (13)" section;
  - "Recheck" keeps the selection;
  - the review step shows rate inputs for a model with no rates;
  - focus moves to the step heading on every step change, and the step change is announced;
  - the credential select appears on the first step only;
  - disabled rows stay readable.

### 5.11 Routing

Now: the same sentence is printed twice; the strategies are one-liners that never say how to
choose; Save is always enabled and the form never resyncs after Refresh; one invalid value
produces two contradictory messages; the explainer column never reflects the selected strategy.

New:

- **Layout**: the page description appears once. Left: the form. Right: an explainer that
  describes the selected strategy.
- **Strategy**: radio cards; the selected card has an accent border and background. Each card
  says when to use it. "Highest remaining budget" says it is the local cap and that credentials
  without a cap always win.
- **Limits**: Requests / minute (1–100,000) and Concurrent requests (1–1,000) with their ranges
  under the fields, inline errors, and one message per field.
- **Dirty state**: Save is disabled until something changes; an "Unsaved changes" label and a
  Discard button appear; a Refresh while clean resyncs the form.
- **Backup note**: shown only when a backup route is configured.
- **Phone**: the Save bar is sticky at the bottom of the content area.

### 5.12 Workspaces

Now: the only action is a "+" that is 72px outside the visible table; the page shows no balance,
keys, spend or activity; status is raw lowercase text; search has no clear button or count.

New:

- **Columns**: Name (email beneath), Status chip, Requests, Spend, Last activity, Actions. The
  three activity columns are computed from the loaded requests and say so in the header tooltip.
- **Actions**: a text button "Add credit" that fits at 1440.
- **Toolbar**: search with a clear button, "Showing X of Y", and the cap note at 500.
- **Credit dialog**: the workspace name and email in the header; Amount (empty by default, two
  decimals, at least $0.01, at most $1,000); Reason (5–300 characters) with a counter; the
  idempotency key is kept until the request succeeds.

## 6. Cross-cutting behaviour

### 6.1 Object graph

The console's links between objects are one design, not five:

| From | To | Link |
| --- | --- | --- |
| API key row | that key's requests | `/app/usage?key=<id>` |
| Model row | that model's requests | `/app/usage?model=<id>` |
| Workspace row (admin) | that workspace's requests | `/app/usage?workspace=<id>` |
| Ledger charge | its request | `/app/usage?request=<id>` |
| Usage row | key and workspace | Key and Workspace columns |

Usage reads `status`, `key`, `model`, `workspace`, `q` and `request` from the URL and shows the
active filters as removable chips.

### 6.2 Write failures

Every failed write keeps the user's input and says what failed.

- **Dialog forms**: an error box at the top of the body with the server's message, focus moved to
  it, fields preserved, dialog open.
- **Row actions** (revoke, enable, disable): a toast with the server's message; the row is
  unchanged.
- **Page forms** (Routing): the error beside the Save bar.
- A dialog closed while its request is in flight reports the result through a toast.

### 6.3 Snapshot caps

| List | Cap | What the UI says |
| --- | --- | --- |
| Requests | 100 | "the 100 most recent requests in this snapshot" |
| Ledger | 100 | "the 100 most recent ledger entries" |
| API keys | 500 | "the 500 most recent keys" when full |
| Workspaces | 500 | "the first 500 workspaces" when full |

A search that finds nothing inside a capped list says it searched the loaded records only.

### 6.4 Secrets

- **Customer keys** are shown once. The secret dialog names the key, shows its scope and the base
  URLs, and confirms when closed without copying.
- **Credential secrets and proxy URLs** are write-only. A reveal toggle lets the operator check
  what they pasted. Replacing a credential secret affects new requests only.

## 7. Delivery

| Phase | Content | Commit |
| --- | --- | --- |
| 0 | Foundation: split the two page files into one file per page; shared table, toolbar, pager, dialog, status, metric strip, empty and error primitives; formatting helpers; shell fixes; control-border and focus tokens; remove the dead waitlist UI. Pages keep their behaviour apart from the fixes listed. | `fix(console): correct the shared table, dialog and shell defects` |
| 1 | Pages: sections 5.1 to 5.12, one commit per page. | `feat(console): rework <page>` |
| 2 | Languages: provider, toggle, Chinese dictionaries, CJK font fallbacks. | `feat(console): add the language switch` |
| 3 | Verification, fixes, release. | `chore(console): ...` |

Phase 0 is verified on its own before any page is reworked, so the fixes stand if a page redesign
is ever reverted.

## 8. Not in this release

These need gateway work and are not faked in the UI:

1. Requests and ledger entries beyond the snapshot caps (a paginated API).
2. Per-key last used and request count; per-workspace balance, keys and spend.
3. A ledger running balance, and a credit reason without the operator id prefix.
4. Deleting a proxy and testing a proxy connection.
5. An audit trail for operator actions.
6. API key rotation with an overlap window.
7. Customer keys visible to operators.
8. A link from Routing to the routing simulator.

## 9. Verification

- `yarn typecheck`, `yarn lint`, `yarn build` clean, with `.next` deleted first.
- **Seed**: add a disabled usage-only model, an image model and a DeepSeek model, and a fresh mix
  of failed, rerouted and canceled requests, so those states are rendered. (The gateway refuses
  to enable a usage-only model, so that state exists only as a disabled model. Flex and off-peak
  prices come only from the official pricing catalog and cannot be seeded through the admin API,
  so those two stay reviewed from code.)
- **Screenshots after**: every page on every surface at 1440, 1024, 768 and 390 in light and dark;
  every dialog; the phone request-detail tabs; a failed write; loading, load failure and 404.
- **Probes**:
  - no table overflow at 1440 or 1024, and no sideways scrolling at 390;
  - one vertical scroller per page and no blank right column;
  - Tab stays inside an open dialog, Escape closes it, focus returns to the trigger;
  - Refresh keeps focus; a required select cannot be emptied;
  - no raw status enum, and no cap presented as a total.
- **Review**: a second review pass over the diff and the new screenshots, with adversarial
  verification of every finding.
