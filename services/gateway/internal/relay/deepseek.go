package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
)

// DeepSeek's official API serves one model ID on its OpenAI format (Chat
// Completions and a stateless Responses API) and its Anthropic format
// (Messages and count_tokens), with one key. Rules for DeepSeek models
// (provider "deepseek") cover what a request may ask, its output limit, hold,
// deadline and price period. Rules for DeepSeek routes, which reach DeepSeek
// through a DeepSeek endpoint or a legacy endpoint at DeepSeek's host, cover
// what is sent and how replies, streams and errors settle.
// https://api-docs.deepseek.com/

const (
	// deepseekHoldToolLessOverride holds a Messages request to a DeepSeek model
	// at the model's output limit whenever thinking is not off. DeepSeek
	// documents raising the effective max_tokens of agent clients' thinking
	// requests; set it to false only once a probe shows that requests
	// without tools never exceed their max_tokens.
	deepseekHoldToolLessOverride = true
	// deepseekCountTokensBilled records count_tokens at the input cost rate.
	// DeepSeek documents count_tokens as free, so it is recorded at no cost
	// until DeepSeek's usage records show otherwise. It is never charged to
	// the customer either way.
	deepseekCountTokensBilled = false

	// The output DeepSeek allows a request that names no limit, by mode.
	deepseekNoThinkingOutput  = 8192
	deepseekThinkingOutput    = 65536
	deepseekMaxThinkingOutput = 131072

	// A DeepSeek request may run deepseekBaseTimeout plus a second per
	// deepseekTokensPerSecond tokens of the output it holds, between
	// deepseekMinTimeout and deepseekMaxTimeout.
	deepseekBaseTimeout     = 10 * time.Minute
	deepseekTokensPerSecond = 40
	deepseekMinTimeout      = 15 * time.Minute
	deepseekMaxTimeout      = 90 * time.Minute
	// deepseekStallTimeout ends a DeepSeek stream whose upstream sends
	// nothing, not even a keep-alive comment, for this long.
	deepseekStallTimeout = 3 * time.Minute

	// deepseekRateLimitPause pauses a model after a DeepSeek 429 without
	// Retry-After: DeepSeek refuses when an account's concurrent requests for
	// a model are full, which frees as soon as one of them finishes.
	deepseekRateLimitPause = 5 * time.Second
	// deepseekBalancePause pauses a key whose DeepSeek account cannot pay.
	deepseekBalancePause = 5 * time.Minute

	// A tenant whose requests DeepSeek's content review refused more than
	// deepseekReviewLimit times within deepseekReviewWindow is paused.
	deepseekReviewLimit  = 20
	deepseekReviewWindow = 10 * time.Minute

	// deepseekUnsupportedImage replaces an image sent to a DeepSeek model
	// without image input, as DeepSeek does on its Anthropic format.
	deepseekUnsupportedImage = "[Unsupported Image]"

	// The off-peak state is read at most once a minute, and again after ten
	// seconds when it could not be read.
	offPeakStateTTL   = time.Minute
	offPeakStateRetry = 10 * time.Second
)

// Refusals of DeepSeek model requests, sent before anything is reserved,
// recorded or sent.
var (
	errDeepSeekPreviousResponse = errors.New("previous_response_id is not supported for DeepSeek models: DeepSeek's Responses API is stateless and would silently ignore it. Send the earlier output items, including reasoning items, in input.")
	errDeepSeekWebSearch        = errors.New(`Live web search is not available for DeepSeek models through RelayPine: DeepSeek ignores max_tool_calls and bills search results as input, so the request's cost cannot be bounded. In Codex set web_search = "disabled" or "cached".`)
	errDeepSeekImageTool        = errors.New("The image generation tool is not supported for DeepSeek models: DeepSeek does not generate images.")
	errDeepSeekWebTools         = errors.New("DeepSeek's server-side web tools are not supported: the searches and the results they add to the input cannot be bounded. In Claude Code, deny the WebSearch tool in settings.json.")
	errDeepSeekToolSearch       = errors.New(`Server-side tool search is not supported for DeepSeek models: DeepSeek runs tool search only on the client. Send {"type":"tool_search","execution":"client"} and return the tools found in a tool_search_output item.`)
	errDeepSeekSafetyCheck      = errors.New(`safety_check is not supported for DeepSeek models: with it DeepSeek limits output per inference step, so the request's cost cannot be bounded. Omit it or send {"level":"low"}.`)
	errDeepSeekTitle            = errors.New(`title is not supported for DeepSeek models: with it DeepSeek limits output per inference step, so the request's cost cannot be bounded. Omit it or send {"enabled":false}.`)
	errDeepSeekFlex             = errors.New(`DeepSeek models have no Flex processing tier. Omit service_tier or send "default".`)
	errDeepSeekMetadata         = errors.New("metadata must be an object.")
	// errDeepSeekIsolation: the gateway has no key for DeepSeek end-user IDs,
	// so nothing is sent to DeepSeek (503 configuration_unavailable).
	errDeepSeekIsolation = errors.New("DeepSeek tenant isolation is not configured.")
)

// Messages of DeepSeek failures the gateway reports itself.
const (
	deepseekOverloadedMessage = "DeepSeek could not start this request in time. Retry later."
	deepseekDeadlineMessage   = "The request exceeded the gateway's time limit."
)

// deepseekServerTool reports a DeepSeek server-side web tool: deepseek_* on
// every format, and Anthropic's dated web search tools, which DeepSeek runs
// on its Anthropic format.
func deepseekServerTool(kind string) bool {
	return strings.HasPrefix(kind, "deepseek_") || anthropicWebSearchTool.MatchString(kind)
}

var anthropicWebSearchTool = regexp.MustCompile(`^web_search_[0-9]{8}$`)

// SetIdentityKey sets the key of the end-user IDs the gateway sends DeepSeek
// (domain.DeepSeekUserID). Without one, no request but count_tokens is sent
// to a DeepSeek route. Call it before serving.
func (h *Handler) SetIdentityKey(key []byte) {
	h.identityKey = append([]byte(nil), key...)
}

// SetOffPeakState sets how the handler reads whether DeepSeek's off-peak
// prices are suspended. Without it, or while a read fails, DeepSeek models
// settle at their peak rates.
func (h *Handler) SetOffPeakState(read func(context.Context) (domain.OffPeakState, error)) {
	s := &h.offPeak
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read, s.until, s.open, s.refreshing = read, time.Time{}, false, false
	s.generation++
}

// UseClock makes the handler read the time that decides DeepSeek's price
// periods from now. It panics outside `go test`.
func (h *Handler) UseClock(now func() time.Time) {
	if !testing.Testing() {
		panic("relay: UseClock is available only in tests")
	}
	h.now = now
}

// UseCountTokensBilling decides whether DeepSeek count_tokens requests record
// an upstream cost, in place of deepseekCountTokensBilled. It panics outside
// `go test`.
func (h *Handler) UseCountTokensBilling(billed bool) {
	if !testing.Testing() {
		panic("relay: UseCountTokensBilling is available only in tests")
	}
	h.countBilled = &billed
}

func (h *Handler) clock() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now()
}

func (h *Handler) countTokensBilled() bool {
	if h.countBilled != nil {
		return *h.countBilled
	}
	return deepseekCountTokensBilled
}

func (h *Handler) holdsToolLess() bool {
	if h.toolLess != nil {
		return *h.toolLess
	}
	return deepseekHoldToolLessOverride
}

func (h *Handler) stallTimeout() time.Duration {
	if h.stallAfter > 0 {
		return h.stallAfter
	}
	return deepseekStallTimeout
}

// offPeakState caches whether DeepSeek's off-peak prices are suspended. mu
// guards the fields and is never held during a read.
type offPeakState struct {
	mu   sync.Mutex
	read func(context.Context) (domain.OffPeakState, error)
	// until is when the cached verdict expires. open is the verdict: off-peak
	// prices in force; false, the zero value, until a read succeeds.
	until time.Time
	open  bool
	// refreshing marks a read in flight, of the reader that generation counts.
	refreshing bool
	generation int
}

// offPeakSuspended reports whether DeepSeek models settle at peak whatever the
// time, because the off-peak check suspended DeepSeek's off-peak prices or
// its verdict cannot be read. One caller at a time reads an expired verdict
// again, without holding the lock; the others meanwhile use the cached one.
func (h *Handler) offPeakSuspended() bool {
	s := &h.offPeak
	s.mu.Lock()
	read, generation, now := s.read, s.generation, time.Now()
	if read == nil || s.refreshing || now.Before(s.until) {
		defer s.mu.Unlock()
		return read == nil || !s.open
	}
	s.refreshing = true
	s.mu.Unlock()
	// The verdict is stored even if read panics: suspended, read again soon.
	open, readable := false, false
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.generation != generation {
			// SetOffPeakState replaced the reader during the read.
			return
		}
		s.refreshing, s.open, s.until = false, open, now.Add(offPeakStateTTL)
		if !readable {
			s.until = now.Add(offPeakStateRetry)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	state, err := read(ctx)
	if err != nil {
		slog.Warn("DeepSeek's off-peak state could not be read; DeepSeek requests settle at peak rates")
		return true
	}
	open, readable = !state.Suspended, true
	return !open
}

// pricePeriod is the DeepSeek price period a request settles in. Off-peak
// needs a model with a valid off-peak price, off-peak prices that are not
// suspended, and a request that lay wholly outside DeepSeek's peak hours, from
// when the gateway received it to now.
func (h *Handler) pricePeriod(p plan) string {
	if p.model.OffPeak == nil || domain.CheckOffPeak(p.model) != nil || h.offPeakSuspended() {
		return domain.PricePeriodPeak
	}
	return domain.DeepSeekPricePeriod(p.received, h.clock())
}

// periodPriced records a DeepSeek model's price period in usage and returns
// the model priced for it. A model without an off-peak price records none.
func (h *Handler) periodPriced(p plan, u *domain.Usage) domain.Model {
	if p.model.OffPeak == nil {
		return p.model
	}
	u.PricePeriod = h.pricePeriod(p)
	if u.PricePeriod == domain.PricePeriodOffPeak {
		return p.model.OffPeakPriced()
	}
	return p.model
}

// deepseekMode is a request's reasoning mode on DeepSeek. It sets the output
// DeepSeek allows a request that names no limit.
type deepseekMode int

const (
	deepseekThinking deepseekMode = iota
	deepseekNoThinking
	deepseekMaxThinking
)

func deepseekDefaultOutput(mode deepseekMode) int64 {
	switch mode {
	case deepseekNoThinking:
		return deepseekNoThinkingOutput
	case deepseekMaxThinking:
		return deepseekMaxThinkingOutput
	}
	return deepseekThinkingOutput
}

// deepseekModeOf reads a request's reasoning mode as DeepSeek does, and
// whether the request names one. Chat and Messages turn thinking off with a
// thinking object of type "disabled"; any other thinking object turns it on,
// at max effort with Chat reasoning_effort or Messages output_config.effort
// "max" or "ultra". Without a thinking object, effort "none" turns it off,
// "max" or "ultra" sets max, and anything else leaves it on. Responses reads
// reasoning.effort the same way. Malformed values are left to DeepSeek, which
// refuses them without charge.
func deepseekModeOf(path string, m map[string]json.RawMessage) (deepseekMode, bool) {
	present := func(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }
	byEffort := func(effort string) deepseekMode {
		switch effort {
		case "none":
			return deepseekNoThinking
		case "max", "ultra":
			return deepseekMaxThinking
		}
		return deepseekThinking
	}
	if path == "/v1/responses" {
		reasoning := m["reasoning"]
		effort := object(reasoning)["effort"]
		return byEffort(str(effort)), present(effort) || present(reasoning) && object(reasoning) == nil
	}
	thinking, effort := m["thinking"], m["reasoning_effort"]
	if path != "/v1/chat/completions" {
		effort = object(m["output_config"])["effort"]
	}
	named := present(thinking) || present(effort)
	if t := object(thinking); t != nil {
		switch {
		case str(t["type"]) == "disabled":
			return deepseekNoThinking, named
		case str(effort) == "max" || str(effort) == "ultra":
			return deepseekMaxThinking, named
		}
		return deepseekThinking, named
	}
	return byEffort(str(effort)), named
}

// turnThinkingOff makes a request that names no reasoning mode run with
// thinking off, for a model published with default_thinking "disabled".
func turnThinkingOff(path string, m map[string]json.RawMessage) {
	if path == "/v1/responses" {
		reasoning := object(m["reasoning"])
		if reasoning == nil {
			reasoning = map[string]json.RawMessage{}
		}
		reasoning["effort"] = json.RawMessage(`"none"`)
		m["reasoning"], _ = json.Marshal(reasoning)
		return
	}
	m["thinking"] = json.RawMessage(`{"type":"disabled"}`)
}

// deepseekOutput sets a DeepSeek model request's output limit: the client's,
// within the model's max_output_tokens, or the default of its reasoning mode
// capped by it. Chat sends it as max_tokens, the one limit DeepSeek enforces
// there. Every limit DeepSeek enforces includes reasoning. toolLess is
// deepseekHoldToolLessOverride (messagesHoldOutput).
func (p *plan) deepseekOutput(m map[string]json.RawMessage, toolLess bool) error {
	field, chat := "max_tokens", p.path == "/v1/chat/completions"
	if p.path == "/v1/responses" {
		field = "max_output_tokens"
	}
	if _, completion := m["max_completion_tokens"]; chat && completion {
		if _, both := m["max_tokens"]; both {
			return errors.New("specify only one maximum output parameter")
		}
		field = "max_completion_tokens"
	}
	limit := int64(p.model.MaxOutputTokens)
	p.output = min(limit, deepseekDefaultOutput(p.mode))
	if raw, ok := m[field]; ok {
		n, valid := integer(raw)
		if !valid || n <= 0 || n > limit {
			return errors.New("maximum output tokens must be within the model limit")
		}
		p.output = n
	}
	if chat {
		delete(m, "max_completion_tokens")
		field = "max_tokens"
	}
	m[field] = json.RawMessage(strconv.FormatInt(p.output, 10))
	p.holdOutput = p.output
	if p.path == "/v1/messages" {
		p.holdOutput = messagesHoldOutput(p.output, int64(p.model.EffectiveOutputLimit()), p.mode, p.tools, toolLess)
	}
	return nil
}

// messagesHoldOutput is the output a Messages request to DeepSeek is held at.
// DeepSeek may raise a thinking request's max_tokens within the model's
// limits for agent clients, so unless thinking is off the hold covers the
// model's output limit, ceiling. With toolLess false, only a request that
// offers tools is held at the ceiling.
func messagesHoldOutput(output, ceiling int64, mode deepseekMode, tools, toolLess bool) int64 {
	if mode == deepseekNoThinking || !toolLess && !tools {
		return output
	}
	return max(output, ceiling)
}

// deepseekHold reports whether a request is held by DeepSeek's rules, and the
// context window that clamps its hold (0: none). A DeepSeek model always is,
// at its own window. A request for another model with a legacy route at
// DeepSeek's host is held at DeepSeek's window too, and a Messages request
// there at DeepSeek's output limit unless thinking is off, so that DeepSeek's
// raise of its output limit stays within the hold. toolLess is
// deepseekHoldToolLessOverride (messagesHoldOutput).
func (p *plan) deepseekHold(candidates []candidate, toolLess bool) (int64, bool) {
	if p.model.IsDeepSeek() {
		return p.model.HoldContextWindow(), true
	}
	for _, c := range candidates {
		if !c.deepseek {
			continue
		}
		p.holdOutput = p.output
		if p.path == "/v1/messages" {
			p.holdOutput = messagesHoldOutput(p.output, int64(max(p.model.OutputLimit, domain.DeepSeekOutputLimit)), p.mode, p.tools, toolLess)
		}
		return max(p.model.ContextWindow, domain.DeepSeekContextWindow), true
	}
	return 0, false
}

// deepseekEstimate holds a request on a DeepSeek route: its input bound and
// output at the standard rates, which for a DeepSeek model are its peak rates,
// so the off-peak price always fits. Held input plus output stays within
// window, filled with the pricier side first; a window of 0 clamps nothing.
// As estimate does, an input bound above a long context threshold holds the
// higher tier.
func deepseekEstimate(input, output, window int64, m domain.Model) (int64, int64, error) {
	if m.EffectiveBillingMode() == domain.BillingUsageOnly {
		return 0, 0, nil
	}
	sell, cost, err := clampedHold(input, output, window, m)
	if err != nil || !m.LongPrompt(input) {
		return sell, cost, err
	}
	longSell, longCost, err := clampedHold(input, output, window, m.PricedFor(input))
	return max(sell, longSell), max(cost, longCost), err
}

func clampedHold(input, output, window int64, m domain.Model) (int64, int64, error) {
	side := func(in, cached, write, out int64) (int64, error) {
		a := max(in, cached, write)
		i, o := clampTokens(input, output, window, a, out)
		return amount(domain.Usage{InputTokens: i, OutputTokens: o, Known: true}, rateCard{input: a, output: out})
	}
	sell, err := side(m.InputRate, m.CachedRate, m.CacheWriteRate, m.OutputRate)
	if err != nil {
		return 0, 0, err
	}
	cost, err := side(m.CostInputRate, m.CostCachedRate, m.CostCacheWriteRate, m.CostOutputRate)
	return sell, cost, err
}

// clampTokens fits input and output into a context window, the side with the
// higher rate first.
func clampTokens(input, output, window, inputRate, outputRate int64) (int64, int64) {
	if window <= 0 {
		return input, output
	}
	if outputRate >= inputRate {
		out := min(output, window)
		return min(input, window-out), out
	}
	in := min(input, window)
	return in, min(output, window-in)
}

// deepseekTimeout is how long a DeepSeek request may run: ten minutes, plus a
// second per 40 tokens of the output it holds, between 15 and 90 minutes.
func deepseekTimeout(holdOutput int64) time.Duration {
	d := deepseekBaseTimeout + time.Duration((max(holdOutput, 0)+deepseekTokensPerSecond-1)/deepseekTokensPerSecond)*time.Second
	return min(max(d, deepseekMinTimeout), deepseekMaxTimeout)
}

// checkDeepSeek refuses what a DeepSeek model cannot serve within the request's
// bounds, and removes the Responses web search tools that Codex sends in its
// cached mode (external_web_access false), which ask for no live search.
func (p *plan) checkDeepSeek(m map[string]json.RawMessage) error {
	if p.path == "/v1/responses" {
		if raw, ok := m["previous_response_id"]; ok && string(raw) != "null" {
			return errDeepSeekPreviousResponse
		}
		var tools []json.RawMessage
		if raw, ok := m["tools"]; ok && json.Unmarshal(raw, &tools) == nil {
			kept := make([]json.RawMessage, 0, len(tools))
			for _, raw := range tools {
				tool := object(raw)
				switch kind := str(tool["type"]); {
				case webSearchType.MatchString(kind):
					if string(tool["external_web_access"]) != "false" {
						return errDeepSeekWebSearch
					}
					p.toolsRemoved++
					continue
				case kind == "image_generation":
					return errDeepSeekImageTool
				}
				kept = append(kept, raw)
			}
			switch {
			case p.toolsRemoved > 0 && len(kept) == 0:
				delete(m, "tools")
			case p.toolsRemoved > 0:
				m["tools"], _ = json.Marshal(kept)
			}
		}
	}
	if !absentOr(m["safety_check"], `{"level":"low"}`) {
		return errDeepSeekSafetyCheck
	}
	if !absentOr(m["title"], `{"enabled":false}`) {
		return errDeepSeekTitle
	}
	if str(m["service_tier"]) == domain.ServiceTierFlex {
		return errDeepSeekFlex
	}
	if raw, ok := m["metadata"]; ok && strings.HasPrefix(p.path, "/v1/messages") && string(raw) != "null" && object(raw) == nil {
		return errDeepSeekMetadata
	}
	user, err := deepseekClientUser(p.path, m, true)
	p.clientUser = user
	return err
}

// absentOr reports whether a field is absent, null, or equal to want as JSON.
func absentOr(raw json.RawMessage, want string) bool {
	if len(raw) == 0 || string(raw) == "null" {
		return true
	}
	var got, expected any
	return json.Unmarshal(raw, &got) == nil && json.Unmarshal([]byte(want), &expected) == nil && reflect.DeepEqual(got, expected)
}

// deepseekClientUser is the client's own end-user value: the first non-empty
// string of Chat user_id, safety_identifier and user, Responses user,
// safety_identifier and user_id, or Messages metadata.user_id and user_id.
// Strictly, a field present with another type than string or null refuses
// the request.
func deepseekClientUser(path string, m map[string]json.RawMessage, strict bool) (string, error) {
	// A field is key in source, named name in a refusal.
	type field struct {
		source    map[string]json.RawMessage
		name, key string
	}
	top := func(keys ...string) []field {
		fields := make([]field, len(keys))
		for i, key := range keys {
			fields[i] = field{m, key, key}
		}
		return fields
	}
	var fields []field
	switch {
	case path == "/v1/chat/completions":
		fields = top("user_id", "safety_identifier", "user")
	case path == "/v1/responses":
		fields = top("user", "safety_identifier", "user_id")
	case strings.HasPrefix(path, "/v1/messages"):
		fields = append([]field{{object(m["metadata"]), "metadata.user_id", "user_id"}}, top("user_id")...)
	}
	value := ""
	for _, f := range fields {
		raw, ok := f.source[f.key]
		if !ok || string(raw) == "null" {
			continue
		}
		s, valid := jsonString(raw)
		if !valid {
			if strict {
				return "", fmt.Errorf("%s must be a string", f.name)
			}
			continue
		}
		if value == "" {
			value = s
		}
	}
	return value, nil
}

// buildDeepSeekBody writes a DeepSeek model's upstream body once. Every route
// of a DeepSeek model is a DeepSeek route, so the routes' rewrite applies to
// all of them, and no other copy of the request is kept.
func (p *plan) buildDeepSeekBody(m map[string]json.RawMessage, key []byte) error {
	if !p.model.AcceptsImages() {
		p.imagesRemoved = replaceDeepSeekImages(m, p.path)
	}
	userID := ""
	if !p.count {
		if len(key) == 0 {
			return errDeepSeekIsolation
		}
		userID = domain.DeepSeekUserID(key, p.key.TenantID, p.key.ProjectID, p.clientUser)
	}
	deepseekRewrite(m, p.path, p.stream, userID)
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	p.body, p.fields, p.deepseekBody = body, nil, true
	return nil
}

// legacyDeepSeekBody is the body of another vendor's model for a legacy route
// at DeepSeek's host, rewritten for that route alone.
func (p plan) legacyDeepSeekBody(key []byte) ([]byte, error) {
	fields := maps.Clone(p.fields)
	userID := ""
	if !p.count {
		if len(key) == 0 {
			return nil, errDeepSeekIsolation
		}
		client, _ := deepseekClientUser(p.path, fields, false)
		userID = domain.DeepSeekUserID(key, p.key.TenantID, p.key.ProjectID, client)
	}
	deepseekRewrite(fields, p.path, p.stream, userID)
	return json.Marshal(fields)
}

// deepseekRewrite puts a request into the form DeepSeek receives. Content is
// sent without encrypted_content, which DeepSeek ignores, such as that of
// reasoning items Responses clients replay. Chat sends its limit as
// max_tokens, the one DeepSeek enforces, drops stream_options from a request
// that is not streamed, which DeepSeek refuses there, and carries the
// gateway's end-user ID as user_id. Responses carries it as user. Messages
// carries it as metadata.user_id, keeping the other metadata, and drops
// context_management. Every end-user field of the client is removed, a
// top-level user_id on every format included, so DeepSeek never sees the
// client's own value; count_tokens, which needs no ID, sends no metadata.
func deepseekRewrite(fields map[string]json.RawMessage, path string, stream bool, userID string) {
	for _, field := range contentFields {
		if content, ok := withoutEncryptedContent(fields[field]); ok {
			fields[field] = content
		}
	}
	id, _ := json.Marshal(userID)
	switch path {
	case "/v1/chat/completions":
		if v, ok := fields["max_completion_tokens"]; ok {
			fields["max_tokens"] = v
			delete(fields, "max_completion_tokens")
		}
		if !stream {
			delete(fields, "stream_options")
		}
		delete(fields, "user")
		delete(fields, "safety_identifier")
		fields["user_id"] = id
	case "/v1/responses":
		delete(fields, "safety_identifier")
		delete(fields, "user_id")
		fields["user"] = id
	case "/v1/messages":
		metadata := object(fields["metadata"])
		if metadata == nil {
			metadata = map[string]json.RawMessage{}
		}
		metadata["user_id"] = id
		fields["metadata"], _ = json.Marshal(metadata)
		delete(fields, "user_id")
		delete(fields, "context_management")
	case "/v1/messages/count_tokens":
		delete(fields, "metadata")
		delete(fields, "user_id")
		delete(fields, "context_management")
	}
}

// withoutEncryptedContent removes from a content field (contentFields) every
// encrypted_content key that the content policy accepts for a DeepSeek model:
// anywhere in the content but in the values it leaves uninspected
// (opaqueContent, cache_control). It reports whether it removed any. Of a
// list, only the items that held one are rewritten.
func withoutEncryptedContent(raw json.RawMessage) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return withoutEncryptedContentIn(raw)
	}
	var items []json.RawMessage
	if json.Unmarshal(trimmed, &items) != nil {
		return raw, false
	}
	changed := false
	for i, item := range items {
		if out, ok := withoutEncryptedContentIn(item); ok {
			items[i], changed = out, true
		}
	}
	if !changed {
		return raw, false
	}
	out, err := json.Marshal(items)
	if err != nil {
		return raw, false
	}
	return out, true
}

// withoutEncryptedContentIn is withoutEncryptedContent for one value, which
// is decoded and written again only when it may hold such a key: spelled
// out, or with a \u escape, the only escape that yields a letter or an
// underscore.
func withoutEncryptedContentIn(raw json.RawMessage) (json.RawMessage, bool) {
	if !bytes.Contains(raw, []byte("encrypted_content")) && !bytes.Contains(raw, []byte(`\u`)) {
		return raw, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil || !dropEncryptedContent(v, "") {
		return raw, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return raw, false
	}
	return out, true
}

// dropEncryptedContent removes the encrypted_content keys of a decoded content
// value where contentPolicy.validate accepts them, and reports whether it
// removed any.
func dropEncryptedContent(v any, parent string) bool {
	removed := false
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			removed = dropEncryptedContent(item, parent) || removed
		}
	case map[string]any:
		if parent == "cache_control" || parent == "prompt_cache_breakpoint" {
			return false
		}
		typ, _ := x["type"].(string)
		for k, item := range x {
			switch {
			case k == "encrypted_content":
				delete(x, k)
				removed = true
			case !opaqueContent(k, typ):
				removed = dropEncryptedContent(item, k) || removed
			}
		}
	}
	return removed
}

// eachObject rewrites the objects of a JSON array that change returns, and
// reports whether any did.
func eachObject(raw json.RawMessage, change func(map[string]json.RawMessage) (json.RawMessage, bool)) (json.RawMessage, bool) {
	var items []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return raw, false
	}
	changed := false
	for i, item := range items {
		if obj := object(item); obj != nil {
			if out, ok := change(obj); ok {
				items[i], changed = out, true
			}
		}
	}
	if !changed {
		return raw, false
	}
	out, err := json.Marshal(items)
	if err != nil {
		return raw, false
	}
	return out, true
}

// inField rewrites one field of an object with change, and returns the
// object when the field changed.
func inField(obj map[string]json.RawMessage, key string, change func(json.RawMessage) (json.RawMessage, bool)) (json.RawMessage, bool) {
	raw, ok := obj[key]
	if !ok {
		return nil, false
	}
	out, changed := change(raw)
	if !changed {
		return nil, false
	}
	obj[key] = out
	b, err := json.Marshal(obj)
	return b, err == nil
}

// replaceDeepSeekImages replaces each image of a request to a DeepSeek model
// without image input by the text "[Unsupported Image]", which DeepSeek itself
// does on its Anthropic format, so that a client whose history holds an image
// keeps working: Chat image_url parts, Responses input_image parts in messages
// and function call outputs, and Messages image blocks, also in tool results.
// The images were validated and stay in the hold. It returns how many it
// replaced.
func replaceDeepSeekImages(fields map[string]json.RawMessage, path string) int64 {
	var n int64
	parts := func(imageType, textType string) func(json.RawMessage) (json.RawMessage, bool) {
		return func(raw json.RawMessage) (json.RawMessage, bool) {
			return eachObject(raw, func(part map[string]json.RawMessage) (json.RawMessage, bool) {
				if str(part["type"]) != imageType {
					return nil, false
				}
				n++
				return unsupportedImage(textType, part), true
			})
		}
	}
	switch {
	case path == "/v1/chat/completions":
		chat := parts("image_url", "text")
		if out, ok := eachObject(fields["messages"], func(message map[string]json.RawMessage) (json.RawMessage, bool) {
			return inField(message, "content", chat)
		}); ok {
			fields["messages"] = out
		}
	case path == "/v1/responses":
		input := parts("input_image", "input_text")
		if out, ok := eachObject(fields["input"], func(item map[string]json.RawMessage) (json.RawMessage, bool) {
			switch kind := str(item["type"]); {
			case kind == "message" || kind == "" && item["role"] != nil:
				return inField(item, "content", input)
			case kind == "function_call_output" || kind == "custom_tool_call_output":
				return inField(item, "output", input)
			}
			return nil, false
		}); ok {
			fields["input"] = out
		}
	case strings.HasPrefix(path, "/v1/messages"):
		var blocks func(json.RawMessage) (json.RawMessage, bool)
		blocks = func(raw json.RawMessage) (json.RawMessage, bool) {
			return eachObject(raw, func(block map[string]json.RawMessage) (json.RawMessage, bool) {
				switch str(block["type"]) {
				case "image":
					n++
					return unsupportedImage("text", block), true
				case "tool_result":
					return inField(block, "content", blocks)
				}
				return nil, false
			})
		}
		if out, ok := eachObject(fields["messages"], func(message map[string]json.RawMessage) (json.RawMessage, bool) {
			return inField(message, "content", blocks)
		}); ok {
			fields["messages"] = out
		}
	}
	return n
}

// unsupportedImage is the text part that replaces an image part, keeping the
// image's cache breakpoint.
func unsupportedImage(textType string, part map[string]json.RawMessage) json.RawMessage {
	text := map[string]json.RawMessage{"type": json.RawMessage(strconv.Quote(textType)), "text": json.RawMessage(strconv.Quote(deepseekUnsupportedImage))}
	if cache, ok := part["cache_control"]; ok {
		text["cache_control"] = cache
	}
	out, _ := json.Marshal(text)
	return out
}

// deepseekRetryDelay is how long a DeepSeek 429 pauses the model: DeepSeek's
// Retry-After, bounded as retryDelay bounds it, or 5 seconds without one.
func deepseekRetryDelay(value string) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return retryDelay(value)
	}
	if t, err := http.ParseTime(value); err == nil && time.Until(t) > 0 {
		return retryDelay(value)
	}
	return deepseekRateLimitPause
}

// knownZeroStatus reports a DeepSeek refusal of an invalid request, which
// runs no inference and costs nothing.
func knownZeroStatus(status int) bool {
	switch status {
	case 400, 404, 409, 413, 415, 422:
		return true
	}
	return false
}

// deepseekContentReview reports DeepSeek's content review refusing a
// request's input, which DeepSeek answers with HTTP 400 "Content Exists Risk".
func deepseekContentReview(raw []byte) bool {
	return strings.Contains(strings.ToLower(str(object(object(raw)["error"])["message"])), "content exists risk")
}

// settleContentReview settles a request DeepSeek's content review refused.
// DeepSeek bills refused input at its cache-hit price and reports no usage,
// so the gateway books the request's input bound, at most the context window,
// at the cache-hit rates of its price period: the upstream cost at the cost
// rate, and a customer charge, at most the reservation, at the sales rate.
func (h *Handler) settleContentReview(s *domain.Settlement, p plan) {
	*s = domain.Settlement{Status: "failed", ErrorCode: "upstream_400", Usage: domain.Usage{Known: true, CostBasis: domain.CostBasisContentReview}}
	if p.model.EffectiveBillingMode() == domain.BillingUsageOnly {
		return
	}
	m := h.periodPriced(p, &s.Usage)
	tokens := p.input
	if p.window > 0 {
		tokens = min(tokens, p.window)
	}
	refused := domain.Usage{CachedTokens: tokens, Known: true}
	charge, err := amount(refused, rateCard{cached: m.CachedRate})
	cost, costErr := amount(refused, rateCard{cached: m.CostCachedRate})
	if err != nil || costErr != nil {
		s.Usage = domain.Usage{}
		return
	}
	s.ChargeMicros, s.CostMicros = min(charge, p.reserved), cost
}

// priceCountTokens settles a DeepSeek count_tokens request. It is never
// charged to the customer, and its upstream cost is recorded only when billed,
// at the input cost rate of its price period.
func (h *Handler) priceCountTokens(s *domain.Settlement, p plan, billed bool) {
	s.ChargeMicros, s.CostMicros = 0, 0
	if !billed || !s.Usage.Known || p.model.EffectiveBillingMode() == domain.BillingUsageOnly {
		return
	}
	m := h.periodPriced(p, &s.Usage)
	if cost, err := amount(domain.Usage{InputTokens: s.Usage.InputTokens, Known: true}, rateCard{input: m.CostInputRate}); err == nil {
		s.CostMicros = cost
	} else {
		s.Usage.Known = false
		s.ErrorCode = "invalid_usage"
	}
}

// reviewCounter counts the requests of each tenant that DeepSeek's content
// review refused. Each such refusal costs the tenant, and the operator, the
// refused input at DeepSeek's cache-hit price, so a tenant that keeps sending
// refused input is paused.
type reviewCounter interface {
	note(ctx context.Context, tenant string) error
	// pause is how long the tenant's DeepSeek requests stay refused; zero
	// when they are not.
	pause(ctx context.Context, tenant string) (time.Duration, error)
}

type redisReviews struct{ client *redis.Client }

func reviewKey(tenant string) string { return "rp:ds-review:" + tenant }

// reviewScript counts a refusal in the tenant's window, which starts with
// its first refusal.
var reviewScript = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 or redis.call('PTTL',KEYS[1])<0 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end; return n`)

func (r redisReviews) note(ctx context.Context, tenant string) error {
	if r.client == nil {
		return errors.New("review counter unavailable")
	}
	return reviewScript.Run(ctx, r.client, []string{reviewKey(tenant)}, deepseekReviewWindow.Milliseconds()).Err()
}

func (r redisReviews) pause(ctx context.Context, tenant string) (time.Duration, error) {
	if r.client == nil {
		return 0, errors.New("review counter unavailable")
	}
	pipe := r.client.Pipeline()
	count, ttl := pipe.Get(ctx, reviewKey(tenant)), pipe.PTTL(ctx, reviewKey(tenant))
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
		return 0, err
	}
	n, err := count.Int64()
	if errors.Is(err, redis.Nil) || err == nil && n <= deepseekReviewLimit {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if wait := ttl.Val(); wait > 0 {
		return wait, nil
	}
	return deepseekReviewWindow, nil
}

// noteContentReview counts a content review refusal for the tenant. A
// counter that cannot be written only logs: the refusal is already settled.
func (h *Handler) noteContentReview(tenant string) {
	if h.reviews == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.reviews.note(ctx, tenant); err != nil {
		slog.Warn("A DeepSeek content review refusal was not counted", "tenant_id", tenant)
	}
}

// refuseReviewedTenant answers 429 content_review_limited when the tenant's
// DeepSeek requests are paused. A counter that cannot be read pauses nothing;
// the route limiter, which needs the same Redis, then refuses the request.
func (h *Handler) refuseReviewedTenant(ctx context.Context, w http.ResponseWriter, tenant string) bool {
	if h.reviews == nil {
		return false
	}
	wait, err := h.reviews.pause(ctx, tenant)
	if err != nil || wait <= 0 {
		return false
	}
	seconds := retryAfter(wait)
	w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
	fail(w, http.StatusTooManyRequests, "content_review_limited", fmt.Sprintf("DeepSeek's content review refused more than %d of this workspace's requests in %d minutes, so DeepSeek models are paused for this workspace. Retry in %s.", deepseekReviewLimit, int(deepseekReviewWindow/time.Minute), quantity(seconds, "second")))
	return true
}

var deepseekTraceIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,128}$`)

// deepseekTraceID is DeepSeek's trace ID of a reply, for operators.
func deepseekTraceID(header http.Header) string {
	if id := header.Get("X-Ds-Trace-Id"); deepseekTraceIDPattern.MatchString(id) {
		return id
	}
	return ""
}

// deepseekInterrupted reports a Chat reply DeepSeek cut short for lack of
// resources or aborted: it is relayed, and its usage is cost, never charged.
func deepseekInterrupted(obj map[string]json.RawMessage) bool {
	var choices []struct {
		FinishReason string `json:"finish_reason"`
	}
	_ = json.Unmarshal(obj["choices"], &choices)
	for _, c := range choices {
		if c.FinishReason == "insufficient_system_resource" || c.FinishReason == "aborted" {
			return true
		}
	}
	return false
}

// unnamedDeepSeekError reports DeepSeek's frame for a request it could not
// start in time: data with an error object and no type, without an event
// line.
func unnamedDeepSeekError(obj map[string]json.RawMessage) bool {
	_, typed := obj["type"]
	return !typed && object(obj["error"]) != nil
}

// deepseekErrorEvent is that frame as the Anthropic error event clients
// expect, its message redacted.
func deepseekErrorEvent(obj map[string]json.RawMessage) []byte {
	message := ""
	if m, ok := jsonString(object(obj["error"])["message"]); ok {
		message = upstreamMessage(m)
	}
	if message == "" {
		message = "DeepSeek could not start this request in time."
	}
	data, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": "overloaded_error", "message": message}})
	return append(append([]byte("event: error\ndata: "), data...), '\n', '\n')
}

// deepseekTerminator ends a stream that delivered its final usage but whose
// upstream closed without the terminal event.
func deepseekTerminator(provider string) []byte {
	if provider == "anthropic" {
		return []byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}
	return []byte("data: [DONE]\n\n")
}

// errUpstreamStalled ends a stream whose upstream sent nothing for too long.
var errUpstreamStalled = errors.New("the upstream stream stalled")

// stallWatch cancels an upstream request that sends nothing for a while.
type stallWatch struct {
	timer   *time.Timer
	after   time.Duration
	stalled atomic.Bool
}

func watchStall(after time.Duration, cancel context.CancelCauseFunc) *stallWatch {
	s := &stallWatch{after: after}
	s.timer = time.AfterFunc(after, func() {
		s.stalled.Store(true)
		cancel(errUpstreamStalled)
	})
	return s
}

func (s *stallWatch) touch() {
	if s != nil {
		s.timer.Reset(s.after)
	}
}

func (s *stallWatch) stop() {
	if s != nil {
		s.timer.Stop()
	}
}

func (s *stallWatch) fired() bool { return s != nil && s.stalled.Load() }

// stallReader restarts a stallWatch whenever the upstream sends bytes.
type stallReader struct {
	io.Reader
	watch *stallWatch
}

func (r stallReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if n > 0 {
		r.watch.touch()
	}
	return n, err
}
