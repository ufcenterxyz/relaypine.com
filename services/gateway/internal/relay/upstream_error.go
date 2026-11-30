package relay

import (
	"encoding/json"
	"regexp"
	"strings"
)

const upstreamRefused = "The selected upstream rejected or failed the request"

// Account, project, key and request identifiers an upstream message may name,
// such as org-…, proj_…, user-…, sk-… and req_…. A match without a digit or a
// mask character is an ordinary word like "user-supplied" and is kept.
var upstreamIdentifiers = regexp.MustCompile(`\b(?:org|proj|user|sk|req|acct)[-_][A-Za-z0-9_*.\-]{2,}`)

// DeepSeek quotes its request ID as "(request_id: <uuid>)" and masks a key as
// "****AbCd".
var (
	upstreamRequestID = regexp.MustCompile(`\(request_id:\s*[0-9A-Fa-f-]{8,64}\)`)
	upstreamKeyMask   = regexp.MustCompile(`\*{2,}[A-Za-z0-9]{2,8}`)
)

func redactIdentifiers(s string) string {
	s = upstreamIdentifiers.ReplaceAllStringFunc(s, func(m string) string {
		if !strings.ContainsAny(m, "0123456789*") {
			return m
		}
		id := strings.TrimRight(m, ".-")
		return "[redacted]" + m[len(id):]
	})
	s = upstreamRequestID.ReplaceAllString(s, "(request_id: [redacted])")
	return upstreamKeyMask.ReplaceAllString(s, "[redacted]")
}

// upstreamMessage is a provider's error message as a client may see it:
// identifiers of the upstream account removed, whitespace collapsed, and at
// most 500 characters. It is empty when nothing is left.
func upstreamMessage(message string) string {
	message = strings.Join(strings.Fields(redactIdentifiers(message)), " ")
	if runes := []rune(message); len(runes) > 500 {
		message = string(runes[:500]) + "…"
	}
	return message
}

// upstreamError keeps a provider's explanation of a request it refused as
// invalid, so the client can fix the request. OpenAI and Anthropic both put
// it in error.message. Identifiers of the upstream account are removed, and
// the message is bounded. Without a usable message the reply stays generic.
func upstreamError(raw []byte) string {
	var body struct {
		Error struct {
			Message string          `json:"message"`
			Param   json.RawMessage `json:"param"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return upstreamRefused
	}
	message := upstreamMessage(body.Error.Message)
	if message == "" {
		return upstreamRefused
	}
	var param string
	if json.Unmarshal(body.Error.Param, &param) == nil && param != "" && len(param) <= 64 && !strings.ContainsAny(param, " \n") {
		message += " (parameter: " + param + ")"
	}
	return "The upstream rejected the request: " + message
}

// redactedErrorBody is an upstream JSON error reply with its error.message
// passed through upstreamMessage, for a reply relayed after the client's
// status was already sent. A reply without a readable error object becomes
// the gateway's generic error.
func redactedErrorBody(raw []byte) []byte {
	obj := object(raw)
	e := object(obj["error"])
	if obj == nil || e == nil {
		body, _ := json.Marshal(map[string]any{"error": map[string]string{"type": "upstream_error", "code": "upstream_error", "message": "The selected upstream returned an error"}})
		return body
	}
	if message, ok := jsonString(e["message"]); ok {
		e["message"], _ = json.Marshal(upstreamMessage(message))
	}
	obj["error"], _ = json.Marshal(e)
	body, _ := json.Marshal(obj)
	return body
}
