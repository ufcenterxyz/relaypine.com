package relay

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

// responsesUsage is the usage of a Responses reply or stream, parsed
// independently of the relay.
func responsesUsage(body string, stream bool) (vendorUsage, bool) {
	read := func(raw json.RawMessage) (vendorUsage, bool) {
		m := object(raw)
		input, ok := integer(m["input_tokens"])
		output, valid := integer(m["output_tokens"])
		cached, _ := integer(object(m["input_tokens_details"])["cached_tokens"])
		return vendorUsage{prompt: input, output: output, cacheRead: cached}, ok && valid
	}
	if !stream {
		return read(object(json.RawMessage(body))["usage"])
	}
	for _, line := range strings.Split(body, "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if event := object(json.RawMessage(data)); ok && str(event["type"]) == "response.completed" {
			return read(object(event["response"])["usage"])
		}
	}
	return vendorUsage{}, false
}

// TestLiveDeepSeekOfficial sends small real requests to DeepSeek's official
// API at its fixed addresses, through the request path production uses: one
// DeepSeek model on both formats, streamed and not. Each reply must keep its
// protocol's shape, and the usage the gateway settles must equal the usage
// DeepSeek reports. It runs only with RELAYPINE_LIVE_DEEPSEEK_KEY set (behind
// a proxy that resolves to private addresses, also ALLOW_PRIVATE_UPSTREAMS=true)
// and costs well under CNY 0.2. The key is never logged.
func TestLiveDeepSeekOfficial(t *testing.T) {
	key := os.Getenv("RELAYPINE_LIVE_DEEPSEEK_KEY")
	if key == "" {
		t.Skip("set RELAYPINE_LIVE_DEEPSEEK_KEY to call DeepSeek's official API")
	}
	png := base64.StdEncoding.EncodeToString(fixtureImage(t, "png", 64, 64))
	long, _ := json.Marshal(strings.Repeat("RelayPine keeps DeepSeek's accounting exact across both of its API formats. ", 120) + "Reply with the single word pong.")
	tool := `"tools":[{"type":"function","function":{"name":"get_weather","description":"Current weather for a city","parameters":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}}]`
	off := `"thinking":{"type":"disabled"}`
	cases := []struct {
		name, path, model, body string
		repeat                  int
		check                   func(t *testing.T, body string, s domain.Settlement)
	}{
		{name: "chat", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":16,` + off + `,"messages":[{"role":"user","content":"Reply with the single word pong."}]}`},
		{name: "chat stream without include_usage", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":16,"stream":true,"stream_options":{"include_usage":false},` + off + `,"messages":[{"role":"user","content":"Reply with the single word pong."}]}`},
		{name: "chat max_completion_tokens is enforced", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_completion_tokens":8,"messages":[{"role":"user","content":"List the integers from 1 to 40, separated by commas."}]}`,
			check: func(t *testing.T, _ string, s domain.Settlement) {
				if s.Usage.OutputTokens > 8 {
					t.Fatalf("max_completion_tokens 8 produced %d output tokens", s.Usage.OutputTokens)
				}
			}},
		{name: "chat stream_options without streaming", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":16,"stream":false,"stream_options":{"include_usage":true},` + off + `,"messages":[{"role":"user","content":"Reply with the single word pong."}]}`},
		{name: "chat cache repeat", path: "/openai/v1/chat/completions", model: dsFlash, repeat: 2, body: `{"model":"deepseek-flash","max_tokens":8,` + off + `,"messages":[{"role":"system","content":` + string(long) + `},{"role":"user","content":"pong?"}]}`},
		{name: "chat image on flash", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":8,` + off + `,"messages":[{"role":"user","content":[{"type":"text","text":"What colour dominates? One word."},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + png + `"}}]}]}`},
		{name: "chat tool call", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":128,` + off + `,"messages":[{"role":"user","content":"What is the weather in Paris? Use the tool."}],` + tool + `}`,
			check: func(t *testing.T, body string, _ domain.Settlement) {
				if !strings.Contains(body, `"tool_calls"`) {
					t.Fatalf("no tool call: %s", body)
				}
			}},
		{name: "chat tool result", path: "/openai/v1/chat/completions", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":64,` + off + `,` + tool + `,"messages":[{"role":"user","content":"What is the weather in Paris? Use the tool."},{"role":"assistant","content":"","tool_calls":[{"id":"call_00_live","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"Paris\"}"}}]},{"role":"tool","tool_call_id":"call_00_live","content":"{\"temp_c\":12}"}]}`},
		{name: "responses", path: "/openai/v1/responses", model: dsFlash, body: `{"model":"deepseek-flash","max_output_tokens":16,"reasoning":{"effort":"none"},"input":"Reply with the single word pong."}`},
		{name: "responses stream", path: "/openai/v1/responses", model: dsFlash, body: `{"model":"deepseek-flash","max_output_tokens":64,"stream":true,"input":"Reply with the single word pong."}`},
		{name: "responses reasoning replay", path: "/openai/v1/responses", model: dsFlash, body: `{"model":"deepseek-flash","max_output_tokens":64,"reasoning":{"effort":"low"},"input":[{"role":"user","content":"Pick a fruit; reply with one word."},{"type":"reasoning","summary":[],"content":[{"type":"reasoning_text","text":"Choose Mango."}],"encrypted_content":"opaque"},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Mango"}]},{"role":"user","content":"Which fruit did you pick? One word."}]}`},
		{name: "messages", path: "/anthropic/v1/messages", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":16,` + off + `,"messages":[{"role":"user","content":"Reply with the single word pong."}]}`},
		{name: "messages stream", path: "/anthropic/v1/messages", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":16,"stream":true,` + off + `,"messages":[{"role":"user","content":"Reply with the single word pong."}]}`},
		{name: "messages thinking stream", path: "/anthropic/v1/messages", model: dsPro, body: `{"model":"deepseek-v4-pro","max_tokens":256,"stream":true,"thinking":{"type":"enabled","budget_tokens":128},"messages":[{"role":"user","content":"Is 1001 prime? Answer yes or no."}]}`},
		{name: "messages tool", path: "/anthropic/v1/messages", model: dsFlash, body: `{"model":"deepseek-flash","max_tokens":128,` + off + `,"tools":[{"name":"get_weather","description":"Current weather for a city","input_schema":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}],"messages":[{"role":"user","content":"What is the weather in Lille? Use the tool."}]}`},
		{name: "count_tokens", path: "/anthropic/v1/messages/count_tokens", model: dsFlash, body: `{"model":"deepseek-flash","messages":[{"role":"user","content":"Reply with the single word pong."}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for round := 1; round <= max(tc.repeat, 1); round++ {
				h, f, _ := deepseekFixture(t, nil)
				h.target, h.allowPrivate = nil, os.Getenv("ALLOW_PRIVATE_UPSTREAMS") == "true"
				h.limiter = &fakeLimiter{}
				f.credentials[0].Secret = key
				r := newRequest(tc.path, tc.body)
				w := serveRequest(h, r)
				body := w.Body.String()
				if w.Code != http.StatusOK {
					t.Fatalf("round %d: HTTP %d: %s", round, w.Code, body)
				}
				s := f.settlements[0]
				if s.Status != "completed" || !s.Usage.Known {
					t.Fatalf("round %d: settlement %+v\nbody: %s", round, s, body)
				}
				stream := strings.Contains(tc.body, `"stream":true`)
				var reported vendorUsage
				var ok bool
				switch {
				case tc.path == "/anthropic/v1/messages/count_tokens":
					n, valid := integer(object(json.RawMessage(body))["input_tokens"])
					reported, ok = vendorUsage{prompt: n}, valid
				case strings.HasSuffix(tc.path, "/responses"):
					reported, ok = responsesUsage(body, stream)
				case strings.HasPrefix(tc.path, "/anthropic"):
					reported, ok = reportedUsage("anthropic", body, stream)
				default:
					reported, ok = reportedUsage("openai", body, stream)
				}
				got := s.Usage
				prompt := got.InputTokens
				if strings.HasPrefix(tc.path, "/openai") {
					prompt += got.CachedTokens
				}
				if !ok || reported.prompt != prompt || reported.output != got.OutputTokens || reported.cacheRead != got.CachedTokens {
					t.Fatalf("round %d: settled usage %+v differs from DeepSeek's %+v", round, got, reported)
				}
				if tc.check != nil {
					tc.check(t, body, s)
				}
				if tc.repeat > 1 && round == tc.repeat && got.CachedTokens == 0 {
					t.Logf("round %d: no cache hit this time", round)
				}
				t.Logf("round %d ok: input=%d cached=%d output=%d reasoning=%d", round, got.InputTokens, got.CachedTokens, got.OutputTokens, got.ReasoningTokens)
			}
		})
	}
}
