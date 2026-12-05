package relay

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// modelScope is a route bucket that counts and pauses one model on a key or
// quota group. It has no limits of its own.
func modelScope(scope, model string) string { return scope + "|model:" + model }

type limitKind int

const (
	// limitUnknown pauses the whole key and its quota group, as for any
	// refusal the gateway cannot place.
	limitUnknown limitKind = iota
	// limitModel is a rate limit on one model or model class.
	limitModel
	// limitAccount is a billing, quota or spend refusal for the whole account.
	limitAccount
)

// rateLimitKind reads an upstream 429. OpenAI and Anthropic set rate limits
// per model (Anthropic per model class), so a burst on one model leaves the
// others usable. Billing, quota and spend refusals apply to every model.
// https://developers.openai.com/api/docs/guides/error-codes
// https://platform.claude.com/docs/en/api/rate-limits#reaching-your-spend-cap
func rateLimitKind(provider string, body []byte) limitKind {
	var reply struct {
		Error struct {
			Type    string          `json:"type"`
			Code    json.RawMessage `json:"code"`
			Details struct {
				ErrorCode string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &reply) != nil {
		return limitUnknown
	}
	var code string
	_ = json.Unmarshal(reply.Error.Code, &code)
	switch provider {
	case "openai":
		switch {
		case code == "rate_limit_exceeded" || code == "slow_down":
			return limitModel
		case reply.Error.Type == "insufficient_quota" || code == "insufficient_quota" || code == "credit_balance_exhausted" ||
			code == "organization_usage_limit_exceeded" || strings.HasSuffix(code, "_spend_limit_exceeded"):
			return limitAccount
		}
	case "anthropic":
		switch {
		case reply.Error.Details.ErrorCode == "enforced_spend_limit_reached":
			return limitAccount
		case reply.Error.Type == "rate_limit_error" && reply.Error.Details.ErrorCode == "":
			return limitModel
		}
	}
	return limitUnknown
}

// anthropicAccountRefusals are the whole messages of the HTTP 400
// invalid_request_error replies with which Anthropic refuses a key's whole
// organization rather than the request: no prepaid credit left, the
// organization's own monthly spend limit reached, or a disabled organization.
// A message must match from start to end. Anthropic's validation errors
// repeat request field names, such as "<field>: Extra inputs are not
// permitted", and a client chooses those names, so a phrase found inside a
// message would let any client pause every key.
var anthropicAccountRefusals = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^your credit balance is too low to access the (?:anthropic|claude) api\. please go to plans & billing to upgrade or purchase credits\.$`),
	regexp.MustCompile(`(?i)^you have reached your specified api usage limits\. you will regain access on \d{4}-\d{2}-\d{2} at \d{2}:\d{2} utc\.$`),
	regexp.MustCompile(`(?i)^this organization has been disabled\.$`),
}

// accountRefusal reports an upstream 400 that says the key's account cannot
// be used, not that the request is invalid. It ran no inference, so another
// route may serve the same request, and the key stays unusable until the
// account is fixed. Anthropic sends these as HTTP 400 invalid_request_error,
// not 402 or 429; billing_error is its type for billing problems.
// https://platform.claude.com/docs/en/api/errors
func accountRefusal(provider string, status int, body []byte) bool {
	if provider != "anthropic" || status != http.StatusBadRequest {
		return false
	}
	var reply struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &reply) != nil {
		return false
	}
	switch reply.Error.Type {
	case "billing_error":
		// The type is Anthropic's own; a client cannot set it.
		return true
	case "invalid_request_error":
		message := strings.TrimSpace(reply.Error.Message)
		for _, refusal := range anthropicAccountRefusals {
			if refusal.MatchString(message) {
				return true
			}
		}
	}
	return false
}

// accountRefusedCode records an attempt refused by accountRefusal.
const accountRefusedCode = "upstream_account_refused"

// anthropicOrgGroup starts the quota group that discovery gives the keys of
// one Anthropic organization. Other groups, such as the default
// "auto:<endpoint>" or a name an operator typed, may hold keys of several
// organizations.
const anthropicOrgGroup = "auto:anthropic:org:"
