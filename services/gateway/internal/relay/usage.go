package relay

import (
	"encoding/json"
	"errors"
	"math/big"
	"strings"

	"relaypine.com/gateway/internal/domain"
)

// rateCard holds micro-USD per one million tokens for each kind of token.
type rateCard struct{ input, output, cached, write, imageInput, imageOutput int64 }

func sales(m domain.Model) rateCard {
	return rateCard{m.InputRate, m.OutputRate, m.CachedRate, m.CacheWriteRate, m.ImageInputRate, m.ImageOutputRate}
}
func costs(m domain.Model) rateCard {
	return rateCard{m.CostInputRate, m.CostOutputRate, m.CostCachedRate, m.CostCacheWriteRate, m.CostImageInputRate, m.CostImageOutputRate}
}

func amount(u domain.Usage, r rateCard) (int64, error) {
	if !u.Known {
		return 0, errors.New("usage unknown")
	}
	sum := new(big.Int)
	for _, p := range [][2]int64{{u.InputTokens, r.input}, {u.OutputTokens, r.output}, {u.CachedTokens, r.cached}, {u.CacheWriteTokens, r.write}, {u.ImageInputTokens, r.imageInput}, {u.ImageOutputTokens, r.imageOutput}} {
		if p[0] < 0 || p[1] < 0 {
			return 0, errors.New("negative price or usage")
		}
		sum.Add(sum, new(big.Int).Mul(big.NewInt(p[0]), big.NewInt(p[1])))
	}
	sum.Add(sum, big.NewInt(999999))
	sum.Div(sum, big.NewInt(1000000))
	if !sum.IsInt64() {
		return 0, errors.New("price overflow")
	}
	return sum.Int64(), nil
}

// charges prices reported usage. A prompt above the model's long context
// threshold moves the whole request to the long context rates.
func charges(u domain.Usage, m domain.Model) (int64, int64, error) {
	if m.EffectiveBillingMode() == domain.BillingUsageOnly {
		return 0, 0, nil
	}
	m = m.PricedFor(u.PromptTokens())
	sell, err := amount(u, sales(m))
	if err != nil {
		return 0, 0, err
	}
	cost, err := amount(u, costs(m))
	return sell, cost, err
}

// estimate reserves for a text request: every input token at the highest
// input-side rate and the output cap at the output rate. When the input bound
// is above the long context threshold the prompt may pay either tier, so the
// hold is the higher of the two.
func estimate(input, output int64, m domain.Model) (int64, int64, error) {
	if m.EffectiveBillingMode() == domain.BillingUsageOnly {
		return 0, 0, nil
	}
	sell, cost, err := hold(input, output, m)
	if err != nil || !m.LongPrompt(input) {
		return sell, cost, err
	}
	longSell, longCost, err := hold(input, output, m.PricedFor(input))
	return max(sell, longSell), max(cost, longCost), err
}
func hold(input, output int64, m domain.Model) (int64, int64, error) {
	u := domain.Usage{InputTokens: input, OutputTokens: output, Known: true}
	sell, err := amount(u, rateCard{input: max(m.InputRate, m.CachedRate, m.CacheWriteRate), output: m.OutputRate})
	if err != nil {
		return 0, 0, err
	}
	cost, err := amount(u, rateCard{input: max(m.CostInputRate, m.CostCachedRate, m.CostCacheWriteRate), output: m.CostOutputRate})
	return sell, cost, err
}

// estimateImage reserves for an image request. Every output token is priced
// at the higher of the image and text output rates, because a streamed
// completion does not say how its output splits between the two.
func estimateImage(textInput, imageInput, output int64, m domain.Model) (int64, int64, error) {
	u := domain.Usage{InputTokens: textInput, ImageInputTokens: imageInput, ImageOutputTokens: output, Known: true}
	sell, err := amount(u, rateCard{input: max(m.InputRate, m.CachedRate), imageInput: m.ImageInputRate, imageOutput: max(m.ImageOutputRate, m.OutputRate)})
	if err != nil {
		return 0, 0, err
	}
	cost, err := amount(u, rateCard{input: max(m.CostInputRate, m.CostCachedRate), imageInput: m.CostImageInputRate, imageOutput: max(m.CostImageOutputRate, m.CostOutputRate)})
	return sell, cost, err
}

func validAccounting(m domain.Model) bool {
	return m.EffectiveBillingMode() == domain.BillingMetered && m.InputRate > 0 && m.OutputRate > 0 && m.CostInputRate > 0 && m.CostOutputRate > 0 && m.CachedRate >= 0 && m.CacheWriteRate >= 0 && m.CostCachedRate >= 0 && m.CostCacheWriteRate >= 0
}

// validImageAccounting needs positive text input and image input/output rates.
// GPT Image 2 and 2.5 publish no text output price, so that rate may be zero.
func validImageAccounting(m domain.Model) bool {
	return m.IsImage() && m.EffectiveBillingMode() == domain.BillingMetered && m.InputRate > 0 && m.ImageInputRate > 0 && m.ImageOutputRate > 0 && m.CostInputRate > 0 && m.CostImageInputRate > 0 && m.CostImageOutputRate > 0 && m.OutputRate >= 0 && m.CachedRate >= 0 && m.CostOutputRate >= 0 && m.CostCachedRate >= 0
}
func integer(raw json.RawMessage) (int64, bool) {
	var n int64
	if len(raw) == 0 || json.Unmarshal(raw, &n) != nil || n < 0 || n > 1<<40 {
		return 0, false
	}
	return n, true
}
func object(raw json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	return m
}
func str(raw json.RawMessage) string { var s string; _ = json.Unmarshal(raw, &s); return s }

// Internal usage always records uncached input separately. OpenAI includes cache
// reads in input_tokens/prompt_tokens; Anthropic excludes cache reads and writes.
func parseUsage(raw json.RawMessage, provider string) (domain.Usage, bool) {
	return parseRouteUsage(raw, provider, false)
}

// parseRouteUsage is parseUsage for a route. A Chat Completions usage without
// prompt_tokens_details.cached_tokens takes its cache reads from
// prompt_cache_hit_tokens, which DeepSeek reports, when that count is within
// the prompt. On a DeepSeek route the usage also records the reasoning tokens
// already counted in its output, and an Anthropic cache_creation detail does
// not invalidate it: DeepSeek prices every cache write at its cache-miss rate,
// whatever the write's lifetime.
func parseRouteUsage(raw json.RawMessage, provider string, deepseek bool) (domain.Usage, bool) {
	m := object(raw)
	var u domain.Usage
	var ok bool
	if provider == "anthropic" {
		u.InputTokens, ok = integer(m["input_tokens"])
		if !ok {
			return u, false
		}
		u.OutputTokens, ok = integer(m["output_tokens"])
		if !ok {
			return u, false
		}
		if v, exists := m["cache_read_input_tokens"]; exists {
			u.CachedTokens, ok = integer(v)
			if !ok {
				return u, false
			}
		}
		if raw, exists := m["cache_creation"]; exists && !deepseek {
			detail := object(raw)
			if v, present := detail["ephemeral_1h_input_tokens"]; present {
				n, valid := integer(v)
				if !valid || n != 0 {
					return u, false
				}
			}
		}
		if v, exists := m["cache_creation_input_tokens"]; exists {
			u.CacheWriteTokens, ok = integer(v)
			if !ok {
				return u, false
			}
		}
		if deepseek {
			u.ReasoningTokens = reasoningTokens(object(m["output_tokens_details"])["thinking_tokens"], u.OutputTokens)
		}
	} else {
		in, out, details, outDetails := "input_tokens", "output_tokens", "input_tokens_details", "output_tokens_details"
		chat := false
		if _, exists := m["prompt_tokens"]; exists {
			in, out, details, outDetails, chat = "prompt_tokens", "completion_tokens", "prompt_tokens_details", "completion_tokens_details", true
		}
		u.InputTokens, ok = integer(m[in])
		if !ok {
			return u, false
		}
		u.OutputTokens, ok = integer(m[out])
		if !ok {
			return u, false
		}
		if v, exists := object(m[details])["cached_tokens"]; exists {
			u.CachedTokens, ok = integer(v)
			if !ok || u.CachedTokens > u.InputTokens {
				return u, false
			}
			u.InputTokens -= u.CachedTokens
		} else if hit, valid := integer(m["prompt_cache_hit_tokens"]); chat && valid && hit <= u.InputTokens {
			u.CachedTokens = hit
			u.InputTokens -= hit
		}
		detail := object(m[details])
		if v, exists := detail["cache_write_tokens"]; exists {
			u.CacheWriteTokens, ok = integer(v)
			if !ok || u.CacheWriteTokens > u.InputTokens {
				return u, false
			}
			u.InputTokens -= u.CacheWriteTokens
		}
		if raw, exists := detail["cache_write_tokens_details"]; exists {
			writes := object(raw)
			short, valid := integer(writes["ttl_30m_tokens"])
			long, validLong := integer(writes["ttl_12h_tokens"])
			if !valid || !validLong || long != 0 || short != u.CacheWriteTokens {
				return u, false
			}
		}
		if deepseek {
			u.ReasoningTokens = reasoningTokens(object(m[outDetails])["reasoning_tokens"], u.OutputTokens)
		}
	}
	u.Known = true
	return u, true
}

// reasoningTokens reads an informational reasoning count, which is already
// part of the output. A malformed count is left out rather than invalidating
// the usage, and it never exceeds the output.
func reasoningTokens(raw json.RawMessage, output int64) int64 {
	n, ok := integer(raw)
	if !ok {
		return 0
	}
	return min(n, output)
}

// cachedHitDisagrees reports a Chat Completions usage whose cached_tokens and
// prompt_cache_hit_tokens are both valid and differ. The usage keeps
// cached_tokens; the difference is worth an operator's look.
func cachedHitDisagrees(raw json.RawMessage) bool {
	m := object(raw)
	cached, ok := integer(object(m["prompt_tokens_details"])["cached_tokens"])
	hit, valid := integer(m["prompt_cache_hit_tokens"])
	return ok && valid && cached != hit
}

func validatePayload(m map[string]json.RawMessage, path string) error {
	_, err := validatePayloadWithImages(m, path, "")
	return err
}

// validatePayloadWithImages checks a request and summarizes its images. The
// upstream model ID selects OpenAI's per-image token bound.
func validatePayloadWithImages(m map[string]json.RawMessage, path, upstream string) (imageInputSummary, error) {
	return contentPolicy{}.validatePayload(m, path, upstream)
}

// contentPolicy widens request validation for one vendor's models. The zero
// value is the rule every OpenAI and Anthropic model follows.
//
// DeepSeek models also accept what DeepSeek bills as ordinary input: reasoning
// items replayed by stateless Responses clients (encrypted_content, here or
// anywhere else in content, is removed before forwarding:
// withoutEncryptedContent), one-hour cache writes, which DeepSeek prices as
// any other input, context_management on Messages (removed before forwarding),
// and the loading records of client-side tool search. DeepSeek's own
// server-side web tools are refused with their own reason.
type contentPolicy struct{ deepseek, large, flashImages bool }

// deepseekContentTypes are the content types DeepSeek models accept besides
// every model's.
var deepseekContentTypes = map[string]bool{"reasoning": true, "reasoning_text": true, "summary_text": true, "tool_reference": true, "tool_addition": true, "tool_search_call": true, "tool_search_output": true}

// deepseekEncryptedContentBytes bounds the encrypted_content of a replayed
// reasoning item, which the gateway removes before forwarding.
const deepseekEncryptedContentBytes = 65536

// contentFields are the fields of a request that hold its content.
var contentFields = []string{"input", "messages", "system"}

func (c contentPolicy) validatePayload(m map[string]json.RawMessage, path, upstream string) (imageInputSummary, error) {
	images := imageInputSummary{policy: c}
	if err := c.capabilities(m, path); err != nil {
		return images, err
	}
	for _, field := range contentFields {
		raw, ok := m[field]
		if !ok {
			continue
		}
		var err error
		switch {
		case field == "messages" && (path == "/v1/messages" || path == "/v1/messages/count_tokens"):
			images, err = c.inspectAnthropic(raw)
		case field == "messages" && path == "/v1/chat/completions":
			images, err = c.inspectChat(raw, upstream)
		case field == "input" && path == "/v1/responses":
			images, err = c.inspectResponses(raw, upstream)
		default:
			var v any
			if json.Unmarshal(raw, &v) != nil {
				return imageInputSummary{}, errors.New("invalid " + field)
			}
			err = c.validate(v, "")
		}
		if err != nil {
			return imageInputSummary{}, err
		}
	}
	return images, nil
}

func validatePayloadCapabilities(m map[string]json.RawMessage, path string) error {
	return contentPolicy{}.capabilities(m, path)
}

func (c contentPolicy) capabilities(m map[string]json.RawMessage, path string) error {
	// A server-side retry can run another model with different permissions,
	// limits and prices. The current reservation and settlement cover one model.
	if _, exists := m["fallbacks"]; exists {
		return errors.New("server-side model fallbacks are not supported; send a separate request for each authorized model")
	}
	if v, ok := m["web_search_options"]; ok && string(v) != "null" && string(v) != "false" {
		return errors.New("web_search_options is not supported yet; use the Responses API with the web_search tool")
	}
	messages := strings.HasPrefix(path, "/v1/messages")
	for _, field := range []string{"background", "conversation", "file_ids", "attachments", "audio", "modalities", "prediction", "prompt", "mcp_servers", "container", "context_management", "skills"} {
		if field == "context_management" && c.deepseek && messages {
			// DeepSeek manages its own context; the field is removed upstream.
			continue
		}
		if v, ok := m[field]; ok && string(v) != "null" && string(v) != "false" {
			return errors.New("unsupported unmetered capability: " + field)
		}
	}
	if n, ok := m["n"]; ok && string(n) != "1" {
		return errors.New("only n=1 is supported")
	}
	tierName := "default"
	if messages {
		tierName = "standard_only"
	}
	tier, hasTier := m["service_tier"]
	// OpenAI's Flex processing is priced by the model's Flex rates, which the
	// caller checks before anything is reserved.
	flex := hasTier && flexPath(path) && str(tier) == domain.ServiceTierFlex
	if hasTier && !flex && str(tier) != tierName && str(tier) != "auto" {
		if flexPath(path) {
			return errors.New(`only the standard service tier ("default" or "auto") and "flex" are supported`)
		}
		return errors.New("only standard service tier is supported")
	}
	// Omitting this parameter permits upstream account defaults to select premium
	// processing. Force the tier represented by the model's configured rates.
	if flex {
		m["service_tier"], _ = json.Marshal(domain.ServiceTierFlex)
	} else if !strings.HasSuffix(path, "/count_tokens") {
		m["service_tier"], _ = json.Marshal(tierName)
	}
	if speed, ok := m["speed"]; ok && str(speed) != "standard" {
		return errors.New("premium inference speed is not supported")
	}
	if geo, ok := m["inference_geo"]; ok && str(geo) != "global" {
		return errors.New("regional premium inference is not supported")
	}
	if cache, ok := m["prompt_cache_retention"]; ok && str(cache) != "in-memory" && str(cache) != "in_memory" {
		return errors.New("extended prompt caching is not supported")
	}
	if raw, exists := m["prompt_cache_options"]; exists {
		options := object(raw)
		if options == nil {
			return errors.New("invalid prompt cache options")
		}
		for key, value := range options {
			switch key {
			case "ttl":
				if str(value) != "30m" {
					return errors.New("only 30-minute OpenAI cache writes are priced")
				}
			case "mode":
				if str(value) != "implicit" && str(value) != "explicit" {
					return errors.New("invalid prompt cache mode")
				}
			default:
				return errors.New("unsupported prompt cache option")
			}
		}
	}
	if _, ok := m["previous_response_id"]; ok && !strings.HasSuffix(path, "/responses") {
		return errors.New("resource references are supported only by Responses")
	}
	var tools []map[string]json.RawMessage
	if raw, ok := m["tools"]; ok {
		if json.Unmarshal(raw, &tools) != nil {
			return errors.New("invalid tools")
		}
		for _, t := range tools {
			kind := str(t["type"])
			if kind == "image_generation" {
				if !strings.HasSuffix(path, "/responses") {
					return errors.New("the image generation tool is supported only by the Responses API")
				}
				// Validated with its image model by prepareImageTool.
				continue
			}
			if webSearchType.MatchString(kind) {
				if !strings.HasSuffix(path, "/responses") {
					return errors.New("the web search tool is supported only by the Responses API")
				}
				// Validated and priced by prepareWebSearch.
				continue
			}
			if c.deepseek && deepseekServerTool(kind) {
				return errDeepSeekWebTools
			}
			if c.deepseek && kind == "tool_search" && strings.HasSuffix(path, "/responses") {
				// The client runs the search and sends the definitions it found
				// as input, so nothing runs that the request does not bound.
				if str(t["execution"]) != "client" {
					return errDeepSeekToolSearch
				}
				continue
			}
			if kind == "namespace" && strings.HasSuffix(path, "/responses") {
				// Codex sends its sub-agent tools as a namespace of function
				// tools, which the client runs like any other function tool.
				if err := c.namespaceTools(t["tools"]); err != nil {
					return err
				}
			} else if kind != "" && kind != "function" && kind != "custom" {
				return errors.New("built-in tools are not supported")
			}
			if err := c.clientTool(t); err != nil {
				return err
			}
		}
	}
	if cache := object(m["cache_control"]); str(cache["ttl"]) == "1h" && !c.deepseek {
		return errors.New("one-hour cache writes require separate pricing")
	}
	return nil
}

// clientTool checks a tool that the client runs: one of a remote server is
// refused, and a one-hour cache write is priced for DeepSeek models alone.
func (c contentPolicy) clientTool(t map[string]json.RawMessage) error {
	if _, ok := t["server_label"]; ok {
		return errors.New("remote tools are not supported")
	}
	if cache := object(t["cache_control"]); str(cache["ttl"]) == "1h" && !c.deepseek {
		return errors.New("one-hour cache writes require separate pricing")
	}
	return nil
}

// namespaceTools checks the tools of a Responses namespace tool, which groups
// tools under one name. Every one must be a function tool, checked as a
// function tool at the top level is, and its definition is not inspected; a
// namespace with any other tool is refused as a built-in tool.
func (c contentPolicy) namespaceTools(raw json.RawMessage) error {
	var tools []json.RawMessage
	if json.Unmarshal(raw, &tools) != nil || tools == nil {
		return errors.New("built-in tools are not supported")
	}
	for _, item := range tools {
		t := object(item)
		if str(t["type"]) != "function" {
			return errors.New("built-in tools are not supported")
		}
		if err := c.clientTool(t); err != nil {
			return err
		}
	}
	return nil
}

// validateContent checks content under the rule every OpenAI and Anthropic
// model follows.
func validateContent(v any, parent string) error { return contentPolicy{}.validate(v, parent) }

// validate checks one content value. Ordinary text and user-defined tool
// input/output remain opaque, and so do tool definitions: a JSON schema
// (input_schema, parameters) and the tools a tool_addition or
// tool_search_output loads. A tool call in an assistant message
// (tool_calls[].type "function" or "custom") is content. Image blocks are
// allowed only through the message-position parsers, which supply an
// independently bounded input-cost summary. All other references to external
// input or hosted computation remain unsupported.
func (c contentPolicy) validate(v any, parent string) error {
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if err := c.validate(item, parent); err != nil {
				return err
			}
		}
	case map[string]any:
		if parent == "prompt_cache_breakpoint" {
			for key, value := range x {
				if key == "ttl" && value != "30m" || key == "mode" && value != "explicit" || key != "ttl" && key != "mode" {
					return errors.New("only standard 30-minute cache breakpoints are supported")
				}
			}
			return nil
		}
		if parent == "cache_control" {
			if x["ttl"] == "1h" && !c.deepseek {
				return errors.New("one-hour cache writes require separate pricing")
			}
			return nil
		}
		typ, _ := x["type"].(string)
		if typ != "" && !webSearchPart(parent, typ) && !toolCallPart(parent, typ) {
			switch typ {
			// An earlier web search answer may be sent back as context: its
			// search calls and the citations in its text cost nothing more.
			case "text", "input_text", "output_text", "message", "tool_use", "tool_result", "function_call", "function_call_output", "custom_tool_call", "custom_tool_call_output", "refusal", "thinking", "web_search_call", "url_citation":
			default:
				if !c.deepseek || !deepseekContentTypes[typ] {
					return errors.New("unsupported content type: " + typ)
				}
			}
		}
		for k, item := range x {
			if k == "encrypted_content" && c.deepseek {
				// Removed before forwarding: DeepSeek ignores it.
				if s, ok := item.(string); !ok || len(s) > deepseekEncryptedContentBytes {
					return errors.New("encrypted_content must be a string of at most 65,536 bytes")
				}
				continue
			}
			if k == "file_id" || k == "image_url" || k == "encrypted_content" || k == "cache_key" {
				return errors.New("unsupported content reference")
			}
			if k == "ttl" && item == "1h" && !c.deepseek {
				return errors.New("one-hour cache writes require separate pricing")
			}
			if opaqueContent(k, typ) {
				continue
			}
			if err := c.validate(item, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// opaqueContent reports a value inside content that validate leaves
// uninspected: tool call arguments and inputs, JSON schemas, and the tools
// that a tool_addition or tool_search_output of type typ loads.
func opaqueContent(key, typ string) bool {
	return key == "arguments" || key == "input" || key == "input_schema" || key == "parameters" || key == "tools" && (typ == "tool_addition" || typ == "tool_search_output")
}

// toolCallPart reports a tool call in an assistant message's tool_calls.
func toolCallPart(parent, typ string) bool {
	return parent == "tool_calls" && (typ == "function" || typ == "custom")
}

// webSearchPart reports the action of a web search call sent back as
// context, or a URL that action found.
func webSearchPart(parent, typ string) bool {
	return parent == "action" && (typ == "search" || typ == "open_page" || typ == "find_in_page") || parent == "sources" && typ == "url"
}
