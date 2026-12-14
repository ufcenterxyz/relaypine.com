package domain

import (
	"regexp"
	"time"
)

type User struct {
	ID           string `json:"id"`
	TenantID     string `json:"tenant_id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	Operator     bool   `json:"operator"`
	PasswordHash string `json:"-"`
}
type Tenant struct {
	Email     string    `json:"email,omitempty"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}
type Project struct {
	ID       string `json:"id"`
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
}
type Wallet struct {
	TenantID      string `json:"tenant_id"`
	BalanceMicros int64  `json:"balance_micros"`
	HeldMicros    int64  `json:"held_micros"`
	Currency      string `json:"currency"`
}
type AccessKey struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Prefix    string    `json:"prefix"`
	Hash      string    `json:"-"`
	Enabled   bool      `json:"enabled"`
	RPM       int       `json:"rpm"`
	Models    []string  `json:"models"`
	CreatedAt time.Time `json:"created_at"`
}
type Endpoint struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	BaseURL  string   `json:"base_url"`
	AuthMode string   `json:"auth_mode"`
	Enabled  bool     `json:"enabled"`
	Models   []string `json:"models"`
	// Role is empty for primary endpoints and RoleBackup for a vendor backup.
	Role   string `json:"role,omitempty"`
	Vendor string `json:"vendor,omitempty"`
	// ManagementKey reports that a backup has a saved vendor management key,
	// used only to read the account balance. The key itself is never exposed.
	ManagementKey bool `json:"management_key,omitempty"`
	// Official is the vendor whose official API this primary endpoint reaches:
	// "openai"/"anthropic" for their canonical origins, "deepseek" for a DeepSeek
	// endpoint, "" otherwise. Computed on read; never stored or accepted.
	Official string `json:"official,omitempty"`
}
type Credential struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	EndpointID  string `json:"endpoint_id"`
	WorkspaceID string `json:"workspace_id"`
	Secret      string `json:"-"`
	MaskedKey   string `json:"masked_key"`
	// BillingSource is operator metadata for an API key. Never use it to
	// choose authentication, infer an account balance, or price a request.
	BillingSource  string `json:"billing_source,omitempty"`
	PlanID         string `json:"plan_id,omitempty"`
	QuotaGroup     string `json:"quota_group"`
	ProxyID        string `json:"proxy_id"`
	Enabled        bool   `json:"enabled"`
	RPM            int    `json:"rpm"`
	TPM            int    `json:"tpm"`
	MaxConcurrency int    `json:"max_concurrency"`
	BudgetMicros   int64  `json:"budget_micros"`
	SpentMicros    int64  `json:"spent_micros"`
	HeldMicros     int64  `json:"held_micros"`
	Priority       int    `json:"priority"`
}

var anthropicWorkspaceIDPattern = regexp.MustCompile(`^wrkspc_[A-Za-z0-9]+$`)

// ValidAnthropicWorkspaceID validates an optional, already-trimmed workspace ID.
// Workspace selection is explicit; an API-key prefix does not require one.
func ValidAnthropicWorkspaceID(value string) bool {
	return value == "" || len(value) <= 128 && anthropicWorkspaceIDPattern.MatchString(value)
}

type Proxy struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"-"`
	MaskedURL string `json:"masked_url"`
	Enabled   bool   `json:"enabled"`
}

const (
	BillingMetered   = "metered"
	BillingUsageOnly = "usage_only"
)

// PriceReference is server-verified standard text pricing from an official
// provider. It also pins routing to that provider's canonical API origin.
// Provider is the vendor that published the price: "openai", "anthropic" or
// "deepseek" (RefVendor). Rows saved before DeepSeek already name their
// model's own vendor.
//
// MaxInputTokens is the longest prompt the standard price covers. A model
// with a published long context price carries it as LongContext above this
// threshold. AllPromptLengths marks a standard price that covers every prompt
// the model accepts. A reference saved before these were recorded has neither,
// and its model refuses requests whose input bound exceeds MaxInputTokens.
type PriceReference struct {
	Provider       string    `json:"provider"`
	Model          string    `json:"model"`
	SourceURL      string    `json:"source_url"`
	SourceName     string    `json:"source_name"`
	CheckedAt      time.Time `json:"checked_at"`
	Hash           string    `json:"hash"`
	Scope          string    `json:"scope"`
	MaxInputTokens int64     `json:"max_input_tokens"`
	// AllPromptLengths is set when the provider publishes no higher price
	// for long prompts on this model.
	AllPromptLengths bool `json:"all_prompt_lengths,omitempty"`
}

type Model struct {
	PricingReference   *PriceReference `json:"pricing_reference,omitempty"`
	PricingNote        string          `json:"pricing_note,omitempty"`
	ID                 string          `json:"id"`
	Name               string          `json:"name"`
	Provider           string          `json:"provider"`
	UpstreamModel      string          `json:"upstream_model"`
	Enabled            bool            `json:"enabled"`
	BillingMode        string          `json:"billing_mode"`
	InputRate          int64           `json:"input_rate"`
	OutputRate         int64           `json:"output_rate"`
	CachedRate         int64           `json:"cached_rate"`
	CacheWriteRate     int64           `json:"cache_write_rate"`
	CostInputRate      int64           `json:"cost_input_rate"`
	CostOutputRate     int64           `json:"cost_output_rate"`
	CostCachedRate     int64           `json:"cost_cached_rate"`
	CostCacheWriteRate int64           `json:"cost_cache_write_rate"`
	MaxOutputTokens    int             `json:"max_output_tokens"`
	Version            int             `json:"version"`
	// Kind is ModelKindImage for image generation models, which only the
	// Images API serves. The text rates above then price text input and text
	// output; the image rates price input images and generated image tokens.
	Kind                string `json:"kind,omitempty"`
	ImageInputRate      int64  `json:"image_input_rate,omitempty"`
	ImageOutputRate     int64  `json:"image_output_rate,omitempty"`
	CostImageInputRate  int64  `json:"cost_image_input_rate,omitempty"`
	CostImageOutputRate int64  `json:"cost_image_output_rate,omitempty"`
	// LongContext prices requests whose prompt is longer than its threshold.
	LongContext *LongContext `json:"long_context,omitempty"`
	// Flex is OpenAI's official price of Flex processing for the model. A
	// model without one refuses service_tier "flex".
	Flex *FlexPrice `json:"flex,omitempty"`
	// OffPeak is DeepSeek's published off-peak price. The standard rates are the
	// peak rates and price every hold. Set only with a DeepSeek reference.
	OffPeak *OffPeakPrice `json:"off_peak,omitempty"`
	// ContextWindow is the upstream's limit on input plus output tokens. DeepSeek
	// holds are clamped to max(ContextWindow, DeepSeekContextWindow); 0 means
	// unknown (no clamp).
	ContextWindow int64 `json:"context_window,omitempty"`
	// OutputLimit is the most output the upstream can produce whatever the request
	// asks (DeepSeek's max_output_tokens). DeepSeek models use
	// max(OutputLimit, DeepSeekOutputLimit); others use it only when set.
	OutputLimit int `json:"output_limit,omitempty"`
	// InputModalities lists accepted inputs ("text", "image"). For DeepSeek models
	// empty means text only.
	InputModalities []string `json:"input_modalities,omitempty"`
	// Protocols lists the client protocols that serve the model. Computed on read.
	Protocols []string `json:"protocols,omitempty"`
	// DefaultThinking is DefaultThinkingDisabled when a request that names no
	// reasoning mode runs with thinking off, as DeepSeek's legacy deepseek-chat
	// did; empty otherwise. Only DeepSeek models have it.
	DefaultThinking string `json:"default_thinking,omitempty"`
}

// ModelKindImage marks an image generation model.
const ModelKindImage = "image"

// IsImage reports whether the model generates images through the Images API.
func (m Model) IsImage() bool { return m.Kind == ModelKindImage }

// EffectiveBillingMode preserves the monetary policy of models and immutable
// request snapshots written before explicit billing modes were introduced.
func (m Model) EffectiveBillingMode() string {
	if m.BillingMode == "" {
		return BillingMetered
	}
	return m.BillingMode
}

// Rates are micro-USD per one million tokens. Amounts are micro-USD.
type Usage struct {
	// Preserve the provider of a Flash attempt independently of later edits
	// to the credential. The request reader moves it into Request.Vendor.
	UpstreamVendor   string `json:"upstream_vendor,omitempty"`
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	CachedTokens     int64  `json:"cached_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	// Image tokens are counted apart from text tokens because image models
	// price them separately. InputTokens and OutputTokens stay text-only.
	ImageInputTokens  int64 `json:"image_input_tokens,omitempty"`
	ImageOutputTokens int64 `json:"image_output_tokens,omitempty"`
	// ImageTextTokens is the text input of the image model that a Responses
	// image_generation tool called, priced at that image model's text rate.
	// The image tool's image tokens use the two fields above.
	ImageTextTokens int64 `json:"image_text_tokens,omitempty"`
	// WebSearchCalls counts the searches of a Responses web_search tool,
	// which OpenAI prices per call, and WebSearchMicros is their price, part
	// of the request's charge. The pages a search reads are input tokens.
	WebSearchCalls  int64 `json:"web_search_calls,omitempty"`
	WebSearchMicros int64 `json:"web_search_micros,omitempty"`
	// ServiceTier is the processing tier OpenAI reported for a request that
	// asked for Flex: ServiceTierFlex, priced at the Flex rates, or
	// ServiceTierDefault, priced at the standard ones. It is empty for every
	// other request.
	ServiceTier string `json:"service_tier,omitempty"`
	// PricePeriod is PricePeriodPeak or PricePeriodOffPeak for a model with an
	// off-peak price, and empty for every other model.
	PricePeriod string `json:"price_period,omitempty"`
	// ReasoningTokens is informational: already included in OutputTokens.
	ReasoningTokens int64 `json:"reasoning_tokens,omitempty"`
	// CostBasis marks a recorded cost that is an upper bound, not a measurement:
	// CostBasisReservation or CostBasisContentReview.
	CostBasis string `json:"cost_basis,omitempty"`
	// OverrunMicros is the priced charge above the customer reservation, which
	// the customer was not charged. Computed by Store.Settle; operators only.
	OverrunMicros int64 `json:"overrun_micros,omitempty"`
	// ImagesRemoved counts the image parts replaced by the text
	// "[Unsupported Image]" before a DeepSeek model without image input saw
	// them. Informational.
	ImagesRemoved int64 `json:"images_removed,omitempty"`
	// ToolsRemoved counts the cached-mode web search tools removed from a
	// Responses request to a DeepSeek model. Informational.
	ToolsRemoved int64 `json:"tools_removed,omitempty"`
	Known        bool  `json:"known"`
}
type Request struct {
	ID             string    `json:"id"`
	TenantID       string    `json:"tenant_id"`
	ProjectID      string    `json:"project_id"`
	AccessKeyID    string    `json:"access_key_id"`
	CredentialID   string    `json:"credential_id,omitempty"`
	Provider       string    `json:"provider"`
	Model          string    `json:"model"`
	Status         string    `json:"status"`
	Usage          Usage     `json:"usage"`
	BillingMode    string    `json:"billing_mode"`
	CostStatus     string    `json:"cost_status"` // "untracked", "recorded", "pending", or "bounded": an upper bound named by Usage.CostBasis was booked
	ChargeMicros   int64     `json:"charge_micros"`
	CostMicros     int64     `json:"cost_micros,omitempty"`
	ReservedMicros int64     `json:"reserved_micros"`
	LatencyMS      int64     `json:"latency_ms"`
	ErrorCode      string    `json:"error_code,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	// LongContext is set when the request's prompt was long enough to pay
	// its model's long context rates.
	LongContext bool `json:"long_context,omitempty"`
	// ServiceTier is ServiceTierFlex when the request asked for OpenAI Flex
	// processing. Usage.ServiceTier tells the tier it was priced at.
	ServiceTier string `json:"service_tier,omitempty"`
	// Vendor distinguishes DeepSeek official from Bailian for DeepSeek
	// models using the recorded price snapshot and final attempt's usage.
	// It is empty for every other request: an OpenAI or Anthropic model may be
	// served by a backup, so its row does not name a vendor.
	Vendor string `json:"vendor,omitempty"`
	// Attempts lists every upstream tried, oldest first. It is returned only to
	// the administrator, and only when the request was rerouted.
	Attempts []Attempt `json:"attempts,omitempty"`
}

// Attempt is one upstream call made for a request.
type Attempt struct {
	CredentialID string `json:"credential_id"`
	Status       string `json:"status"`
	ErrorCode    string `json:"error_code,omitempty"`
}

// Reroute moves an in-flight request to another upstream after its current
// attempt was definitively rejected before producing output. The rejected
// attempt carries no upstream cost; the customer reservation is unchanged.
type Reroute struct {
	FromCredentialID string
	ToCredentialID   string
	CostReserve      int64
	ErrorCode        string
}

// RequestPayload is a bounded copy of one relayed exchange for inspection: the
// client's original request and the response the client received. Credentials
// and cookies are never captured.
type RequestPayload struct {
	Request  CapturedRequest  `json:"request"`
	Response CapturedResponse `json:"response"`
	// Upstream is the upstream reply when the client did not receive it
	// unchanged, such as a provider error. Only the administrator can read it.
	Upstream *CapturedResponse `json:"upstream,omitempty"`
	// UpstreamTraceID is DeepSeek's x-ds-trace-id of the last attempt. Operators only.
	UpstreamTraceID string `json:"upstream_trace_id,omitempty"`
}

// Bytes is the full body size; Body holds at most the capture limit of it.
type CapturedRequest struct {
	Method    string            `json:"method"`
	Path      string            `json:"path"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body"`
	Bytes     int               `json:"bytes"`
	Truncated bool              `json:"truncated,omitempty"`
}
type CapturedResponse struct {
	Status      int    `json:"status"`
	ContentType string `json:"content_type,omitempty"`
	Body        string `json:"body"`
	Bytes       int    `json:"bytes"`
	Truncated   bool   `json:"truncated,omitempty"`
}

// RequestDetail carries the payload only when PayloadStatus is PayloadStored.
// RetentionDays is zero when bodies are kept indefinitely.
type RequestDetail struct {
	Request       Request         `json:"request"`
	Payload       *RequestPayload `json:"payload,omitempty"`
	PayloadStatus string          `json:"payload_status"`
	RetentionDays int             `json:"retention_days"`
}

// Payload statuses tell the console why a request has no payload.
const (
	PayloadStored = "stored"
	// The request is running, or finished moments ago and is still being saved.
	PayloadPending = "pending"
	// Made before recording started or while it was off, or the save failed.
	PayloadNotRecorded = "not_recorded"
	// Recording is off and nothing was stored for this request.
	PayloadDisabled = "disabled"
	// Deleted after the retention period.
	PayloadExpired = "expired"
	// In an archive storage class; it must be restored before it can be read.
	PayloadArchived = "archived"
	// Stored, but storage could not return or decrypt it.
	PayloadUnavailable = "unavailable"
)

type LedgerEntry struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	Kind         string    `json:"kind"`
	AmountMicros int64     `json:"amount_micros"`
	Reference    string    `json:"reference"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}
type WaitlistEntry struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}
type RouteConfig struct {
	Strategy          string `json:"strategy"`
	TenantRPM         int    `json:"tenant_rpm"`
	TenantConcurrency int    `json:"tenant_concurrency"`
}
type Snapshot struct {
	User        User            `json:"user"`
	Tenant      Tenant          `json:"tenant"`
	Project     Project         `json:"project"`
	Wallet      Wallet          `json:"wallet"`
	Keys        []AccessKey     `json:"keys"`
	Models      []Model         `json:"models"`
	Requests    []Request       `json:"requests"`
	Ledger      []LedgerEntry   `json:"ledger"`
	Waitlist    []WaitlistEntry `json:"waitlist"`
	Endpoints   []Endpoint      `json:"endpoints,omitempty"`
	Credentials []Credential    `json:"credentials,omitempty"`
	Proxies     []Proxy         `json:"proxies,omitempty"`
	Customers   []Tenant        `json:"customers,omitempty"`
	Routing     RouteConfig     `json:"routing"`
	// Only admin snapshots load plans and accounts. An empty list means none are registered.
	UpstreamPlans    []UpstreamPlan    `json:"upstream_plans,omitzero"`
	UpstreamAccounts []UpstreamAccount `json:"upstream_accounts,omitzero"`
	// ReportedLimits holds, per credential ID, the rate limits official
	// upstreams stated in their latest responses. Operators only.
	ReportedLimits map[string][]ReportedLimit `json:"reported_limits,omitempty"`
	// DeepSeekCalendarThrough is the last date (YYYY-MM-DD) with verified Chinese
	// holiday data for DeepSeek's price periods; empty when none. Operators only.
	DeepSeekCalendarThrough string `json:"deepseek_calendar_through,omitempty"`
	// DeepSeekOffPeak is the off-peak verifier's latest verdict; nil before its
	// first one. Operators only.
	DeepSeekOffPeak *OffPeakState `json:"deepseek_offpeak,omitempty"`
}

// ReportedLimit is the per-minute rate limit an official upstream stated for
// one key and model in its latest response headers. OpenAI reports requests
// and tokens; Anthropic also reports input and output tokens apart.
type ReportedLimit struct {
	Model        string    `json:"model"`
	Requests     int64     `json:"requests,omitempty"`
	Tokens       int64     `json:"tokens,omitempty"`
	InputTokens  int64     `json:"input_tokens,omitempty"`
	OutputTokens int64     `json:"output_tokens,omitempty"`
	ObservedAt   time.Time `json:"observed_at"`
}
type Reservation struct {
	Request      Request
	Model        Model
	CredentialID string
	CostReserve  int64
}
type Settlement struct {
	Status       string
	Usage        Usage
	ChargeMicros int64
	CostMicros   int64
	LatencyMS    int64
	ErrorCode    string
}
type Resource struct {
	ID           string
	TenantID     string
	ProjectID    string
	CredentialID string
	EndpointID   string
	Model        string
	InputTokens  int64
}
