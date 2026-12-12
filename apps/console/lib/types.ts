export interface User {
  id: string;
  tenant_id: string;
  email: string;
  name: string;
  operator: boolean;
}
export interface Tenant {
  email?: string;
  id: string;
  name: string;
  status: string;
  created_at: string;
}
export interface Wallet {
  tenant_id: string;
  balance_micros: number;
  held_micros: number;
  currency: string;
}
export interface AccessKey {
  id: string;
  tenant_id: string;
  project_id: string;
  name: string;
  prefix: string;
  enabled: boolean;
  rpm: number;
  models: string[];
  created_at: string;
}
export type BackupVendor = "openrouter" | "zenmux";
// The vendor whose official API an endpoint reaches.
export type OfficialVendor = "openai" | "anthropic" | "deepseek";
// A client protocol: the OpenAI or the Anthropic API format.
export type ApiProtocol = "openai" | "anthropic";
export interface Endpoint {
  id: string;
  name: string;
  provider: string;
  base_url: string;
  auth_mode: string;
  enabled: boolean;
  models: string[];
  // Backup endpoints serve both protocols through a fixed vendor preset.
  role?: "backup";
  vendor?: BackupVendor;
  // A backup has a saved management key for reading the account balance.
  management_key?: boolean;
  // Computed by the gateway: the official API this primary endpoint reaches.
  // A DeepSeek endpoint serves both protocols at DeepSeek's fixed addresses.
  official?: OfficialVendor;
}
export interface BackupBalance {
  vendor: BackupVendor;
  balance_micros?: number;
  key_limit_remaining_micros?: number;
  management_key: boolean;
  checked_at: string;
  error?: string;
}
export interface BackupCoverage {
  id: string;
  name: string;
  provider: string;
  enabled: boolean;
  backup_model?: string;
  available: boolean;
}
export interface BackupCheck {
  vendor: BackupVendor;
  key_label?: string;
  balance: BackupBalance;
  models: BackupCoverage[];
  checked_at: string;
}
export type BillingSource = "metered" | "plan_credits" | "unclassified";
export interface UpstreamAccount {
  id: string;
  name: string;
  vendor: string;
  kind: "unknown" | "personal" | "organization";
  metered: boolean;
  discovered: boolean;
  plan_ids: string[];
  members: { credential_id: string; project_ref?: string }[];
}
export interface UpstreamPlan {
  id: string;
  name: string;
  archived?: boolean;
  kind: "monthly" | "pack";
  next_date: string;
  unit: "requests" | "tokens" | "usd" | "credits";
  allowance: number;
  remaining?: number;
  checked_at?: string;
}
export interface Credential {
  id: string;
  name: string;
  endpoint_id: string;
  workspace_id: string;
  masked_key: string;
  billing_source?: BillingSource;
  plan_id?: string;
  quota_group: string;
  proxy_id: string;
  enabled: boolean;
  rpm: number;
  tpm: number;
  max_concurrency: number;
  budget_micros: number;
  spent_micros: number;
  held_micros: number;
  priority: number;
}
export interface Proxy {
  id: string;
  name: string;
  masked_url: string;
  enabled: boolean;
}
// The price of requests whose prompt, cache reads and writes included, is
// longer than above_input_tokens. The whole request then pays these rates.
export interface LongContext {
  above_input_tokens: number;
  input_rate: number;
  output_rate: number;
  cached_rate: number;
  cache_write_rate: number;
  cost_input_rate: number;
  cost_output_rate: number;
  cost_cached_rate: number;
  cost_cache_write_rate: number;
}
// OpenAI's official price of Flex processing (service_tier "flex"). It comes
// only with the model's official reference price. long_context prices Flex
// prompts above the standard long context threshold.
export interface FlexPrice {
  input_rate: number;
  output_rate: number;
  cached_rate: number;
  cache_write_rate: number;
  cost_input_rate: number;
  cost_output_rate: number;
  cost_cached_rate: number;
  cost_cache_write_rate: number;
  long_context?: LongContext | null;
}
// DeepSeek's off-peak price. The model's standard rates are its peak rates
// and price every reservation; off-peak rates are never higher.
export interface OffPeakPrice {
  schedule: string;
  input_rate: number;
  output_rate: number;
  cached_rate: number;
  cache_write_rate: number;
  cost_input_rate: number;
  cost_output_rate: number;
  cost_cached_rate: number;
  cost_cache_write_rate: number;
}
// The gateway's latest check that DeepSeek still publishes the off-peak
// prices the models carry. While suspended, DeepSeek requests settle at peak.
export interface OffPeakState {
  suspended: boolean;
  reason?: string;
  checked_at: string;
}
export interface Model {
  pricing_reference?: { provider: string; model: string; source_url: string; source_name: string; checked_at: string; hash: string; scope: "standard_text" | "standard_image"; max_input_tokens?: number; all_prompt_lengths?: boolean };
  pricing_note?: string;
  id: string;
  name: string;
  provider: string;
  upstream_model: string;
  enabled: boolean;
  billing_mode?: "metered" | "usage_only";
  input_rate: number;
  output_rate: number;
  cached_rate: number;
  cache_write_rate: number;
  cost_input_rate: number;
  cost_output_rate: number;
  cost_cached_rate: number;
  cost_cache_write_rate: number;
  max_output_tokens: number;
  version: number;
  // Image generation models. Text rates then price text input and output.
  kind?: "image";
  image_input_rate?: number;
  image_output_rate?: number;
  cost_image_input_rate?: number;
  cost_image_output_rate?: number;
  long_context?: LongContext | null;
  flex?: FlexPrice | null;
  // DeepSeek models only.
  off_peak?: OffPeakPrice | null;
  context_window?: number;
  output_limit?: number;
  // Empty on a DeepSeek model means text only.
  input_modalities?: ("text" | "image")[];
  // "disabled" runs requests that name no reasoning mode with thinking off.
  default_thinking?: "" | "disabled";
  // Computed by the gateway: the client protocols that serve the model.
  protocols?: ApiProtocol[];
}
export interface RequestLog {
  id: string;
  tenant_id: string;
  project_id: string;
  access_key_id: string;
  credential_id?: string;
  provider: string;
  model: string;
  status: string;
  // "deepseek" when the request was priced with a DeepSeek model, which only
  // DeepSeek's official API serves; absent for every other request.
  vendor?: "deepseek";
  billing_mode?: "metered" | "usage_only";
  // "bounded": an upper bound named by usage.cost_basis was recorded as the cost.
  cost_status?: "untracked" | "recorded" | "pending" | "bounded";
  usage: {
    input_tokens: number;
    output_tokens: number;
    cached_tokens: number;
    cache_write_tokens: number;
    image_input_tokens?: number;
    image_output_tokens?: number;
    image_text_tokens?: number;
    // Searches of the Responses web_search tool and their price, which is
    // part of charge_micros.
    web_search_calls?: number;
    web_search_micros?: number;
    // The tier OpenAI ran a Flex request at, and priced it by.
    service_tier?: "flex" | "default";
    // The DeepSeek price period the request was priced at.
    price_period?: "peak" | "off_peak";
    // Already included in output_tokens.
    reasoning_tokens?: number;
    // Administrator only: the recorded cost is an upper bound, and why.
    cost_basis?: "reservation_bound" | "content_review_bound";
    // Administrator only: the priced charge above the reservation, not charged.
    overrun_micros?: number;
    // Image parts replaced by "[Unsupported Image]" for a DeepSeek model
    // without image input.
    images_removed?: number;
    // Cached-mode web search tools removed for a DeepSeek model.
    tools_removed?: number;
    known: boolean;
  };
  charge_micros: number;
  cost_micros?: number;
  reserved_micros: number;
  latency_ms: number;
  error_code?: string;
  created_at: string;
  // Set when the prompt was long enough to pay the model's long context rates.
  long_context?: boolean;
  // "flex" when the request asked for OpenAI Flex processing.
  service_tier?: "flex";
  // Administrator only: every upstream tried when the request was rerouted.
  attempts?: { credential_id: string; status: string; error_code?: string }[];
}
export interface CapturedRequest {
  method: string;
  path: string;
  headers?: Record<string, string>;
  body: string;
  bytes: number;
  truncated?: boolean;
}
export interface CapturedResponse {
  status: number;
  content_type?: string;
  body: string;
  bytes: number;
  truncated?: boolean;
}
export interface RequestPayload {
  request: CapturedRequest;
  response: CapturedResponse;
  /** The provider's reply when the client did not receive it. Administrator only. */
  upstream?: CapturedResponse;
  /** DeepSeek's x-ds-trace-id of the last attempt. Administrator only. */
  upstream_trace_id?: string;
}
/** Why a request detail has no payload; "stored" when it has one. */
export type PayloadStatus =
  | "stored"
  | "pending"
  | "not_recorded"
  | "disabled"
  | "expired"
  | "archived"
  | "unavailable";
export interface RequestDetail {
  request: RequestLog;
  payload?: RequestPayload;
  payload_status: PayloadStatus;
  /** 0 when bodies are kept indefinitely. */
  retention_days: number;
}
export interface LedgerEntry {
  id: string;
  tenant_id: string;
  kind: string;
  amount_micros: number;
  reference: string;
  reason: string;
  created_at: string;
}
export interface RouteConfig {
  strategy: string;
  tenant_rpm: number;
  tenant_concurrency: number;
}
// The per-minute rate limit an official upstream stated for a key and model
// in its latest response.
export interface ReportedLimit {
  model: string;
  requests?: number;
  tokens?: number;
  input_tokens?: number;
  output_tokens?: number;
  observed_at: string;
}
// An upstream account balance, as DeepSeek reports it: exact decimal strings
// per currency, never converted.
export interface UpstreamBalanceCurrency {
  currency: string;
  total_balance: string;
  granted_balance: string;
  topped_up_balance: string;
}
export interface UpstreamBalance {
  credential_id?: string;
  vendor: "deepseek";
  available?: boolean;
  currencies: UpstreamBalanceCurrency[];
  checked_at: string;
  error?: string;
}
// A model an upstream key can call, as credential discovery reads it.
export interface DiscoveredModel {
  id: string;
  name: string;
  max_output_tokens?: number;
  context_window?: number;
  input_modalities?: string[];
  reasoning_efforts?: string[];
}
export interface Snapshot {
  surface: "admin" | "customer";
  app_url: string;
  admin_app_url: string;
  user: User;
  tenant: Tenant;
  project: { id: string; tenant_id: string; name: string };
  wallet: Wallet;
  keys: AccessKey[];
  models: Model[];
  requests: RequestLog[];
  ledger: LedgerEntry[];
  endpoints?: Endpoint[];
  credentials?: Credential[];
  upstream_plans?: UpstreamPlan[];
  upstream_accounts?: UpstreamAccount[];
  proxies?: Proxy[];
  customers?: Tenant[];
  routing: RouteConfig;
  // Administrator only: reported limits by credential ID.
  reported_limits?: Record<string, ReportedLimit[]>;
  // Administrator only: the last date (YYYY-MM-DD) with verified Chinese
  // holiday data for DeepSeek's price periods.
  deepseek_calendar_through?: string;
  // Administrator only: the off-peak check's latest verdict.
  deepseek_offpeak?: OffPeakState;
}
