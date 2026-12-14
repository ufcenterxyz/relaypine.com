package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Vendors of the official APIs RelayPine routes to. A model's and an
// endpoint's Provider name one of them. OpenAI and Anthropic are also the two
// client protocols; DeepSeek serves both protocols with one key.
const (
	VendorOpenAI    = "openai"
	VendorAnthropic = "anthropic"
	VendorDeepSeek  = "deepseek"
)

// DeepSeek's official API. A DeepSeek endpoint reaches both of its formats at
// these fixed addresses, with Bearer authentication on both; the stored base
// URL is never used. https://api-docs.deepseek.com/
const (
	// DeepSeekEndpointID is the DeepSeek endpoint seeded on startup.
	DeepSeekEndpointID    = "deepseek-official"
	DeepSeekOpenAIBase    = "https://api.deepseek.com"
	DeepSeekAnthropicBase = "https://api.deepseek.com/anthropic"
	// DeepSeekOutputLimit is the most output a DeepSeek model produces: its
	// /models max_output_tokens and the price page's "MAXIMUM: 384K".
	DeepSeekOutputLimit = 393216
	// DeepSeekContextWindow is DeepSeek's limit on input plus output tokens:
	// its /models context_window and the price page's "1M".
	DeepSeekContextWindow = 1048576
	// DeepSeekImageTokens holds one input image: DeepSeek's documented cap of
	// 1,024 tokens per image, plus one for rounding.
	DeepSeekImageTokens = 1025
)

// Cost bases of a recorded upstream cost that is an upper bound, not a
// measurement (Usage.CostBasis).
const (
	// CostBasisReservation: the upstream never reported usage, and the
	// reconciliation sweep booked the upstream reservation as the cost.
	CostBasisReservation = "reservation_bound"
	// CostBasisContentReview: DeepSeek's content review refused the input,
	// which DeepSeek bills at the cache-hit price; the input bound is booked.
	CostBasisContentReview = "content_review_bound"
)

// DefaultThinkingDisabled is the one value of Model.DefaultThinking.
const DefaultThinkingDisabled = "disabled"

var (
	deepSeekModelID = regexp.MustCompile(`^deepseek-[a-z0-9][a-z0-9.-]{0,62}$`)
	vendorNamedID   = regexp.MustCompile(`(?i)^(claude|anthropic|gpt|chatgpt|codex|o[0-9])`)
)

// DeepSeekModelID reports whether id has the shape of a DeepSeek upstream
// model ID, such as deepseek-flash or deepseek-v4-pro. DeepSeek answers other
// vendors' model names (claude-*) with its own models, so only these IDs are
// ever sent to it.
func DeepSeekModelID(id string) bool { return deepSeekModelID.MatchString(id) }

// VendorNamedID reports whether a model ID or display name starts, in any
// case and after leading spaces, with the name of an OpenAI or Anthropic model
// family: claude, anthropic, gpt, chatgpt, codex, or "o" and a digit. A
// DeepSeek model must not be published under such a name.
func VendorNamedID(s string) bool { return vendorNamedID.MatchString(strings.TrimSpace(s)) }

// ThinkingOffByDefault reports whether a DeepSeek model runs a request that
// names no reasoning mode with thinking off.
func (m Model) ThinkingOffByDefault() bool {
	return m.IsDeepSeek() && m.DefaultThinking == DefaultThinkingDisabled
}

// CheckDefaultThinking validates Model.DefaultThinking: empty, or
// DefaultThinkingDisabled on a DeepSeek model.
func CheckDefaultThinking(m Model) error {
	switch {
	case m.DefaultThinking == "":
		return nil
	case m.DefaultThinking != DefaultThinkingDisabled:
		return errors.New(`default_thinking must be empty or "disabled"`)
	case !m.IsDeepSeek():
		return errors.New("only DeepSeek models have a default thinking mode")
	}
	return nil
}

// DeepSeekHost reports whether a base URL addresses DeepSeek's API host,
// whatever its scheme, port or path. The host is compared case-insensitively,
// with one trailing dot removed.
func DeepSeekHost(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") == "api.deepseek.com"
}

// IsDeepSeek reports whether DeepSeek's official API serves the model.
func (m Model) IsDeepSeek() bool { return m.Provider == VendorDeepSeek }

// Serves reports whether a client protocol can call the model. A DeepSeek
// model is published under one ID on both the OpenAI and the Anthropic
// surfaces; any other model only on its provider's. Unknown protocols are
// never served.
func (m Model) Serves(protocol string) bool {
	if protocol != VendorOpenAI && protocol != VendorAnthropic {
		return false
	}
	return m.IsDeepSeek() || m.Provider == protocol
}

// ProtocolsServed lists the client protocols that serve the model, for the
// read-only Protocols field. It is nil for a provider no protocol serves, so
// that clients fall back to the provider itself.
func (m Model) ProtocolsServed() []string {
	switch {
	case m.IsDeepSeek():
		return []string{VendorOpenAI, VendorAnthropic}
	case m.Provider == VendorOpenAI || m.Provider == VendorAnthropic:
		return []string{m.Provider}
	}
	return nil
}

// AcceptsImages reports whether the model may receive image input. Models of
// other vendors keep the gateway's existing image rules. A DeepSeek model
// accepts images only when "image" is among its InputModalities: DeepSeek
// drops images sent to a text-only model and still bills the request.
func (m Model) AcceptsImages() bool {
	if !m.IsDeepSeek() {
		return true
	}
	for _, v := range m.InputModalities {
		if v == "image" {
			return true
		}
	}
	return false
}

// EffectiveOutputLimit is the most output the upstream can produce for the
// model, whatever a request asks. DeepSeek may raise a request's max_tokens up
// to its own limit, so for a DeepSeek model it is never below
// DeepSeekOutputLimit: an edit can raise this hold ceiling, never lower it.
// Other models use OutputLimit when it is set, and their cap otherwise.
func (m Model) EffectiveOutputLimit() int {
	if m.IsDeepSeek() {
		return max(m.OutputLimit, DeepSeekOutputLimit)
	}
	if m.OutputLimit > 0 {
		return m.OutputLimit
	}
	return m.MaxOutputTokens
}

// HoldContextWindow is the context window that clamps a DeepSeek model's
// hold. A known window never clamps below DeepSeekContextWindow, so a lowered
// context_window cannot shrink a hold. It is 0, no clamp, when the window is
// unknown and for every other model.
func (m Model) HoldContextWindow() int64 {
	if !m.IsDeepSeek() || m.ContextWindow <= 0 {
		return 0
	}
	return max(m.ContextWindow, DeepSeekContextWindow)
}

// RefVendor is the vendor that published a model's reference price: the
// reference's Provider, or the model's own provider for a reference saved
// without one. It is empty for a manually priced model.
func RefVendor(m Model) string {
	if m.PricingReference == nil {
		return ""
	}
	if m.PricingReference.Provider != "" {
		return m.PricingReference.Provider
	}
	return m.Provider
}

// OfficialVendor is the vendor whose official API a primary endpoint reaches:
// its provider at OpenAI's or Anthropic's canonical origin, "deepseek" for a
// DeepSeek endpoint, whose addresses are fixed, and "" for a backup or a
// compatible host. A legacy OpenAI- or Anthropic-provider endpoint at
// DeepSeek's host is a compatible host here.
func (e Endpoint) OfficialVendor() string {
	switch {
	case e.IsBackup():
		return ""
	case e.Provider == VendorDeepSeek:
		return VendorDeepSeek
	case OfficialEndpoint(e.Provider, e.BaseURL):
		return e.Provider
	}
	return ""
}

// IsDeepSeekRoute reports whether requests through the endpoint reach
// DeepSeek: a DeepSeek endpoint, or a legacy primary endpoint whose address is
// DeepSeek's host. Route-level DeepSeek protections apply to both.
func (e Endpoint) IsDeepSeekRoute() bool {
	return !e.IsBackup() && (e.Provider == VendorDeepSeek || DeepSeekHost(e.BaseURL))
}

// OfficialEndpoint reports whether base is OpenAI's or Anthropic's canonical
// HTTPS API origin for protocol: its host at the root or /v1 path, without
// user information, query, fragment or a port other than 443. DeepSeek is not
// recognised here; its endpoints are official by their provider.
func OfficialEndpoint(protocol, base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := "api.anthropic.com"
	if protocol == "openai" {
		host = "api.openai.com"
	} else if protocol != "anthropic" {
		return false
	}
	return strings.EqualFold(u.Hostname(), host) && (u.EscapedPath() == "" || u.EscapedPath() == "/" || u.EscapedPath() == "/v1" || u.EscapedPath() == "/v1/")
}

// AllowedModel reports whether an allowlist admits a model ID. An empty list
// or "*" admits every model.
func AllowedModel(list []string, id string) bool {
	if len(list) == 0 {
		return true
	}
	for _, v := range list {
		if v == id || v == "*" {
			return true
		}
	}
	return false
}

// Routable reports whether a primary endpoint may carry the model for a
// client protocol. It does not check Enabled; callers do. A backup is never
// routable here: its vendor's catalog mapping decides, and DeepSeek models
// have none. The rules, in order:
//  1. Apart from the explicit Bailian Flash mapping on Messages, a
//     DeepSeek model routes only to a DeepSeek endpoint, with a deepseek-*
//     upstream ID and no other vendor's reference price.
//  2. A DeepSeek endpoint carries nothing else.
//  3. A legacy endpoint at DeepSeek's host carries only deepseek-* upstream
//     IDs, so DeepSeek never answers for a Claude- or GPT-priced model.
//  4. A model with a reference price routes only to its reference vendor's
//     official endpoint (unchanged for OpenAI and Anthropic).
//  5. A deepseek-* upstream ID never goes to OpenAI's or Anthropic's official
//     endpoints.
//
// The endpoint's allowlist must then admit the model ID or its upstream ID.
func Routable(m Model, e Endpoint, protocol string) bool {
	if e.IsBackup() || !m.Serves(protocol) || !e.Serves(protocol) {
		return false
	}
	if e.Provider == VendorBailian {
		return m.IsDeepSeekFlash() && e.IsBailianFlash() && protocol == VendorAnthropic
	}
	ev := e.OfficialVendor()
	switch {
	case m.IsDeepSeek():
		// The reference check goes beyond the design's listing of rule 1: a
		// DeepSeek model carrying another vendor's reference price is
		// inconsistent, and is refused rather than routed.
		if ev != VendorDeepSeek || !DeepSeekModelID(m.UpstreamModel) || m.PricingReference != nil && RefVendor(m) != VendorDeepSeek {
			return false
		}
	case ev == VendorDeepSeek:
		return false
	case DeepSeekHost(e.BaseURL) && !DeepSeekModelID(m.UpstreamModel):
		return false
	case m.PricingReference != nil && ev != RefVendor(m):
		return false
	case (ev == VendorOpenAI || ev == VendorAnthropic) && DeepSeekModelID(m.UpstreamModel):
		return false
	}
	return AllowedModel(e.Models, m.ID) || AllowedModel(e.Models, m.UpstreamModel)
}

// ReferenceEligible reports whether an endpoint makes a model eligible for its
// vendor's official reference price: an enabled official endpoint of the
// model's own vendor that serves a protocol the model is published on and
// whose allowlist admits it. That protocol is the provider itself for OpenAI
// and Anthropic models, and either one for a DeepSeek model.
func ReferenceEligible(m Model, e Endpoint) bool {
	ev := e.OfficialVendor()
	if !e.Enabled || e.IsBackup() || ev == "" || ev != m.Provider {
		return false
	}
	served := false
	for _, protocol := range m.ProtocolsServed() {
		if e.Serves(protocol) {
			served = true
			break
		}
	}
	return served && (AllowedModel(e.Models, m.ID) || AllowedModel(e.Models, m.UpstreamModel))
}

// DeepSeekUserID is the end-user ID the gateway sends DeepSeek for a request:
// "rp_" and the first 40 hex digits of HMAC-SHA256 under key of the tenant,
// the project and the client's own user value, 43 ASCII characters in all.
// DeepSeek uses it for KV-cache and scheduling isolation, so tenants never
// share cached prompt prefixes, and it never sees the client's raw value. The
// IDs cannot contain NUL, so the two separators keep the fields apart. It
// panics on an empty key; callers check first.
func DeepSeekUserID(key []byte, tenantID, projectID, clientValue string) string {
	if len(key) == 0 {
		panic("domain: DeepSeekUserID needs an identity key")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(tenantID + "\x00" + projectID + "\x00" + clientValue))
	return "rp_" + hex.EncodeToString(mac.Sum(nil))[:40]
}
