package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const countPath = "/v1/messages/count_tokens"

// Validate a workspace key on the exact Messages origin it will use. Do not
// probe Anthropic organizations, DeepSeek balances or a separate OpenAI host.
func discoverBailian(ctx context.Context, e domain.Endpoint, c domain.Credential, client *http.Client, result DiscoveryResult) (DiscoveryResult, error) {
	if !e.IsBailianFlash() || e.ID == "" || e.ID != c.EndpointID || c.WorkspaceID != "" {
		return DiscoveryResult{}, discoveryError(400, "invalid_bailian_endpoint", "Select a Beijing workspace and its API key.")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body := `{"model":"` + domain.BailianFlashID + `","messages":[{"role":"user","content":"ping"}]}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.BaseURL+countPath, strings.NewReader(body))
	if err != nil {
		return DiscoveryResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	req.Header.Set("Anthropic-Version", "2023-06-01")
	resp, err := client.Do(req)
	if err != nil {
		return DiscoveryResult{}, discoveryError(502, "discovery_failed", "The Beijing token counter is unavailable.")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return DiscoveryResult{}, discoveryError(400, "upstream_key_rejected", "Check the Bailian API key and workspace permissions.")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if resp.StatusCode != 200 || err != nil || len(raw) > 8192 || !validTokenCount(object(raw)) {
		return DiscoveryResult{}, discoveryError(502, "discovery_failed", "Bailian could not verify the Flash token count.")
	}
	result.Models = []DiscoveredModel{{ID: domain.BailianFlashID, Name: domain.BailianFlashID}}
	return result, nil
}

func validTokenCount(obj map[string]json.RawMessage) bool {
	n, ok := integer(obj["input_tokens"])
	return ok && n > 0 && (obj["error"] == nil || string(obj["error"]) == "null")
}

// The canonical Messages fields already carry the validated prompt, cache
// controls and pseudonymous user. Only the top-level model changes per route.
func (p plan) bailianBody(c candidate) ([]byte, error) {
	if !p.deepseekBody || !domain.Routable(p.model, c.endpoint, p.provider) ||
		c.credential.EndpointID != c.endpoint.ID || c.credential.WorkspaceID != "" ||
		(p.path != "/v1/messages" && p.path != countPath) || c.model != domain.BailianFlashID || c.authMode != "bearer" {
		return nil, errors.New("invalid Bailian route")
	}
	fields := object(p.body)
	if str(fields["model"]) != domain.FlashID {
		return nil, errors.New("invalid Flash model")
	}
	fields["model"], _ = json.Marshal(c.model)
	return json.Marshal(fields)
}

// Reject an unexpected model and expose only the published ID to clients.
func flashReply(message map[string]json.RawMessage) ([]byte, error) {
	if message == nil || str(message["model"]) != domain.BailianFlashID {
		return nil, errors.New("unexpected Bailian response model")
	}
	message["model"], _ = json.Marshal(domain.FlashID)
	return json.Marshal(message)
}

// Bailian sends a provisional prompt size before the cache lookup. A complete
// delta replaces the estimate, including when the uncached input becomes zero.
func bailianUsage(raw json.RawMessage) bool {
	u := object(raw)
	if u["cache_read_input_tokens"] == nil || u["cache_creation_input_tokens"] == nil {
		return false
	}
	tokens, valid := parseRouteUsage(raw, domain.VendorAnthropic, true)
	return valid && (tokens.InputTokens > 0 || tokens.CachedTokens > 0 || tokens.CacheWriteTokens > 0)
}

func bailianFrame(frame, data []byte, failed bool) ([]byte, error) {
	if failed {
		return []byte("event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"upstream_error\",\"message\":\"The upstream request failed.\"}}\n"), nil
	}
	event := object(data)
	if str(event["type"]) != "message_start" {
		return frame, nil
	}
	message := object(event["message"])
	if raw := message["usage"]; !bailianUsage(raw) && len(raw) != 0 {
		// Some SDKs take the maximum over all events. Do not expose a
		// speculative input count that can dwarf the final uncached total.
		if usage := object(raw); usage != nil {
			usage["input_tokens"] = json.RawMessage("0")
			message["usage"], _ = json.Marshal(usage)
		}
	}
	msg, err := flashReply(message)
	if err != nil {
		return nil, err
	}
	event["message"] = msg
	encoded, err := json.Marshal(event)
	return append(append([]byte("event: message_start\ndata: "), encoded...), '\n'), err
}
