package relay

import (
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

// Every live DeepSeek capture, replayed through the gateway: the client
// receives DeepSeek's reply byte for byte, and the request settles at the
// usage it reports, priced at the model's peak rates. Error captures reach the
// client as the gateway's errors, without DeepSeek's identifiers.
func TestDeepSeekLiveShapes(t *testing.T) {
	const chat, responses, messages, count = "/openai/v1/chat/completions", "/openai/v1/responses", "/anthropic/v1/messages", "/anthropic/v1/messages/count_tokens"
	type tokens struct{ input, cached, output, reasoning int64 }
	for _, tc := range []struct {
		file, path, model string
		stream            bool
		usage             tokens
	}{
		{"cc_flash.out", chat, dsFlash, false, tokens{38, 0, 13, 10}},
		{"cc_pro.out", chat, dsPro, false, tokens{91, 0, 16, 13}},
		{"cc_legacy_chat.out", chat, dsFlash, false, tokens{12, 0, 2, 0}},
		{"r2_C1_cc_maxcompletion24.out", chat, dsFlash, false, tokens{44, 0, 138, 19}},
		{"r2_C2_cc_maxtokens24.out", chat, dsFlash, false, tokens{44, 0, 24, 16}},
		{"r2_C9b_cc_tool_call1_reasoned.out", chat, dsFlash, false, tokens{193, 128, 106, 66}},
		{"r2_C12_cc_flash_image_dataurl.out", chat, dsFlash, false, tokens{199, 0, 1, 0}},
		{"r2_C14_cc_pro_image_dataurl.out", chat, dsPro, false, tokens{20, 0, 16, 0}},
		{"r2_K1b_cc_cache_second.out", chat, dsFlash, false, tokens{160, 3456, 1, 0}},
		{"r3_T1.out", chat, dsFlash, false, tokens{62, 0, 1912, 1910}},
		{"cc_flash_stream_nousage.out", chat, dsFlash, true, tokens{38, 0, 15, 12}},
		{"cc_pro_stream.out", chat, dsPro, true, tokens{91, 0, 14, 11}},
		{"r2_C6_cc_stream_includeusage_false.out", chat, dsFlash, true, tokens{38, 0, 15, 12}},
		{"resp.out", responses, dsFlash, false, tokens{38, 0, 22, 19}},
		{"r2_R5_resp_previous_response_id.out", responses, dsFlash, false, tokens{60, 0, 82, 77}},
		{"r2_R6_resp_function_plus_hosted_tools_flash.out", responses, dsFlash, false, tokens{178, 128, 49, 0}},
		{"r2_R9_resp_web_search_pro.out", responses, dsPro, false, tokens{2066, 512, 56, 0}},
		{"r2_R11_resp_max_output_tokens24.out", responses, dsFlash, false, tokens{44, 0, 24, 17}},
		{"r3_R1.out", responses, dsFlash, false, tokens{42, 0, 23, 20}},
		{"r3_R2.out", responses, dsFlash, false, tokens{71, 0, 70, 67}},
		{"r2_R1_resp_stream.out", responses, dsFlash, true, tokens{38, 0, 14, 11}},
		{"am_flash.out", messages, dsFlash, false, tokens{38, 0, 13, 10}},
		{"r2_K2b_am_cache_second.out", messages, dsFlash, false, tokens{160, 3456, 1, 0}},
		{"r2_A5_am_tool_use1_budget1024_max512.out", messages, dsFlash, false, tokens{193, 128, 87, 47}},
		{"r2_A6_am_tool_use2_with_thinking.out", messages, dsFlash, false, tokens{180, 256, 41, 19}},
		{"r2_A12_am_max_tokens24.out", messages, dsFlash, false, tokens{44, 0, 24, 22}},
		{"am_pro_stream.out", messages, dsPro, true, tokens{91, 0, 11, 8}},
		{"r2_K3b_am_cachecontrol_second_stream.out", messages, dsFlash, true, tokens{161, 3456, 1, 0}},
		{"r2_A1_am_count_tokens.out", count, dsFlash, false, tokens{38, 0, 0, 0}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			reply := deepseekFile(t, tc.file)
			contentType := "application/json"
			if tc.stream {
				contentType = "text/event-stream; charset=utf-8"
			}
			d := newFakeDeepSeek(t, replyWith(200, contentType, reply))
			h, f, _ := deepseekFixture(t, d)
			body := `{"model":"` + tc.model + `","max_tokens":256,"messages":[{"role":"user","content":"Reply with the single word: pong"}]}`
			switch tc.path {
			case responses:
				body = `{"model":"` + tc.model + `","input":"Reply with the single word: pong","max_output_tokens":256}`
			case count:
				body = `{"model":"` + tc.model + `","messages":[{"role":"user","content":"Reply with the single word: pong"}]}`
			}
			if tc.stream {
				body = strings.Replace(body, `"model"`, `"stream":true,"model"`, 1)
			}
			w := serve(h, tc.path, body)
			if w.Code != 200 || w.Body.String() != reply {
				t.Fatalf("HTTP %d, the client's reply differs from DeepSeek's", w.Code)
			}
			s := f.settlements[0]
			u := s.Usage
			period := domain.PricePeriodPeak
			if tc.path == count {
				// Recorded at no cost, so at no price period.
				period = ""
			}
			if s.Status != "completed" || s.ErrorCode != "" || !u.Known || u.InputTokens != tc.usage.input || u.CachedTokens != tc.usage.cached || u.OutputTokens != tc.usage.output || u.ReasoningTokens != tc.usage.reasoning || u.PricePeriod != period {
				t.Fatalf("settlement %+v", s)
			}
			want, _, _ := charges(domain.Usage{InputTokens: u.InputTokens, CachedTokens: u.CachedTokens, OutputTokens: u.OutputTokens, Known: true}, deepseekModel(tc.model))
			if tc.path == count {
				want = 0
			}
			if s.ChargeMicros != want || s.CostMicros != want {
				t.Fatalf("charge %d cost %d, want %d", s.ChargeMicros, s.CostMicros, want)
			}
			if len(f.resources) != 0 {
				t.Fatal("a DeepSeek response was bound")
			}
		})
	}
	for _, tc := range []struct {
		file, path string
		status     int
		code       string
		client     string
	}{
		{"cc_badmodel.out", chat, 400, "upstream_400", "The upstream rejected the request: The supported API model names are deepseek-flash, deepseek-v4-pro, but you passed deepseek-nope. (request_id: [redacted])"},
		{"r2_A9a_am_bad_model.out", messages, 400, "upstream_400", "The upstream rejected the request: The supported API model names are deepseek-flash, deepseek-v4-pro, but you passed deepseek-nope. (request_id: [redacted])"},
		{"r3_P6.out", chat, 400, "upstream_400", "The upstream rejected the request: stream_options should be set along with stream = true (request_id: [redacted])"},
		{"r2_R3_resp_get_by_id.out", responses, 404, "upstream_404", "The upstream rejected the request: Not Found (request_id: [redacted])"},
		{"badkey.out", chat, 401, "upstream_401", upstreamRefused},
	} {
		t.Run(tc.file, func(t *testing.T) {
			d := newFakeDeepSeek(t, replyWith(tc.status, "application/json", deepseekFile(t, tc.file)))
			h, f, _ := deepseekFixture(t, d)
			body := `{"model":"deepseek-flash","max_tokens":16,"messages":[{"role":"user","content":"hi"}],"input":"hi"}`
			if tc.path == responses {
				body = `{"model":"deepseek-flash","input":"hi"}`
			}
			w := serve(h, tc.path, body)
			if !strings.Contains(w.Body.String(), tc.client) || strings.Contains(w.Body.String(), "request_id: ") && !strings.Contains(w.Body.String(), "request_id: [redacted]") || strings.Contains(w.Body.String(), "0000") {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			if s := f.settlements[0]; s.Status != "failed" || s.ErrorCode != tc.code || !s.Usage.Known || s.CostMicros != 0 || s.ChargeMicros != 0 {
				t.Fatalf("settlement %+v", s)
			}
			// The operator's copy keeps DeepSeek's reply.
			if p := f.payloads[w.Header().Get("X-Request-Id")]; p.Upstream == nil || p.Upstream.Body != deepseekFile(t, tc.file) {
				t.Fatalf("upstream capture %+v", p.Upstream)
			}
		})
	}
}
