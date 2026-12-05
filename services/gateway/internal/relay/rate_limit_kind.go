package relay

import (
	"encoding/json"
	"net/http"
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

// anthropicAccountRefusals are the messages of the HTTP 400
// invalid_request_error replies with which Anthropic refuses a key's whole
// organization rather than the request: no prepaid credit left, the
// organization's own monthly spend limit reached, or a disabled organization.
var anthropicAccountRefusals = []string{
	"credit balance is too low",
	"reached your specified api usage limits",
	"organization has been disabled",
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
		return true
	case "invalid_request_error":
		message := strings.ToLower(reply.Error.Message)
		for _, refusal := range anthropicAccountRefusals {
			if strings.Contains(message, refusal) {
				return true
			}
		}
	}
	return false
}
