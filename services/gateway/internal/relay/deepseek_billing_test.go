package relay

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// The hold examples of the design (E2 to E8, E13), at DeepSeek's peak rates
// within its 1,048,576-token window. A 61-byte body bounds 4,218 input tokens.
func TestDeepSeekHoldExamples(t *testing.T) {
	flash, pro := deepseekModel(dsFlash), deepseekModel(dsPro)
	for _, tc := range []struct {
		name          string
		input, output int64
		model         domain.Model
		want          int64
	}{
		{"E2 Chat flash, thinking", 4218, 65536, flash, 79_909},
		{"E3 Chat pro, thinking", 4218, 65536, pro, 265_091},
		{"E4 Chat pro, max effort", 4218, 131072, pro, 524_613},
		{"E5 Chat flash, thinking off", 4218, 8192, flash, 11_096},
		{"E6 Messages pro, thinking", 4218, 393216, pro, 1_562_704},
		{"E6 Messages pro, thinking off", 4218, 1024, pro, 9_623},
		{"E6b Messages flash, thinking", 4218, 393216, flash, 473_125},
		{"E7 Claude Code turn", 413_696, 393216, pro, 2_103_215},
		{"E8 2 MiB Messages on pro", 4_198_400, 393216, pro, 2_422_211},
		{"E8 2 MiB Messages on flash", 4_198_400, 393216, flash, 668_468},
		{"E9 Chat pro", 244_096, 16384, pro, 387_088},
		{"E12 Chat flash", 8096, 4096, flash, 7_344},
		{"E13 flash Responses image", 25_121, 65536, flash, 86_180},
	} {
		sell, cost, err := deepseekEstimate(tc.input, tc.output, domain.DeepSeekContextWindow, tc.model)
		if err != nil || sell != tc.want || cost != tc.want {
			t.Errorf("%s: hold %d, cost %d, want %d (%v)", tc.name, sell, cost, tc.want, err)
		}
	}
	// Unclamped, E8 would hold 7,099,024.
	if sell, _, _ := deepseekEstimate(4_198_400, 393216, 0, pro); sell != 7_099_024 {
		t.Errorf("unclamped E8 %d", sell)
	}
	// A pricier input side fills the window first.
	if in, out := clampTokens(900, 900, 1000, 5, 1); in != 900 || out != 100 {
		t.Errorf("input first: %d %d", in, out)
	}
	if in, out := clampTokens(900, 900, 1000, 1, 5); in != 100 || out != 900 {
		t.Errorf("output first: %d %d", in, out)
	}
}

// bodyOf pads a request to exactly n bytes inside its first message.
func bodyOf(t *testing.T, n int, format string) string {
	t.Helper()
	empty := fmt.Sprintf(format, "")
	if n < len(empty) {
		t.Fatalf("a %d-byte body cannot hold %s", n, empty)
	}
	return fmt.Sprintf(format, strings.Repeat("a", n-len(empty)))
}

// Requests are held at DeepSeek's bound: the output limit sent (the mode's
// default when the client names none), and on Messages DeepSeek's output
// limit unless thinking is off, within the context window; images at 1,025
// tokens each on every format. Token admission adds the output limit on both
// formats.
func TestDeepSeekHoldsThroughTheGateway(t *testing.T) {
	png := base64.StdEncoding.EncodeToString(fixtureImage(t, "png", 900, 700))
	for _, tc := range []struct {
		name, path, body string
		sent, held       int64
		images           int
	}{
		{"Chat, thinking", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","messages":[{"role":"user","content":"%s"}]}`, 65536, 65536, 0},
		{"Chat, thinking off", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","thinking":{"type":"disabled"},"messages":[{"role":"user","content":"%s"}]}`, 8192, 8192, 0},
		{"Chat, effort none", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","reasoning_effort":"none","messages":[{"role":"user","content":"%s"}]}`, 8192, 8192, 0},
		{"Chat, max effort", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","reasoning_effort":"max","messages":[{"role":"user","content":"%s"}]}`, 131072, 131072, 0},
		{"Chat, thinking with ultra effort", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","thinking":{"type":"enabled"},"reasoning_effort":"ultra","messages":[{"role":"user","content":"%s"}]}`, 131072, 131072, 0},
		{"Chat, disabled thinking wins over effort", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","thinking":{"type":"disabled"},"reasoning_effort":"max","messages":[{"role":"user","content":"%s"}]}`, 8192, 8192, 0},
		{"Chat, client limit", "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","max_completion_tokens":16384,"messages":[{"role":"user","content":"%s"}]}`, 16384, 16384, 0},
		{"Responses, effort none", "/openai/v1/responses", `{"model":"deepseek-v4-pro","reasoning":{"effort":"none"},"input":"%s"}`, 8192, 8192, 0},
		{"Responses, max effort", "/openai/v1/responses", `{"model":"deepseek-v4-pro","reasoning":{"effort":"max"},"input":"%s"}`, 131072, 131072, 0},
		{"Messages, thinking", "/anthropic/v1/messages", `{"model":"deepseek-v4-pro","max_tokens":1024,"messages":[{"role":"user","content":"%s"}]}`, 1024, domain.DeepSeekOutputLimit, 0},
		{"Messages, thinking off", "/anthropic/v1/messages", `{"model":"deepseek-v4-pro","max_tokens":1024,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"%s"}]}`, 1024, 1024, 0},
		{"Messages, effort none", "/anthropic/v1/messages", `{"model":"deepseek-v4-pro","max_tokens":1024,"output_config":{"effort":"none"},"messages":[{"role":"user","content":"%s"}]}`, 1024, 1024, 0},
		{"Messages, no limit", "/anthropic/v1/messages", `{"model":"deepseek-v4-pro","messages":[{"role":"user","content":"%s"}]}`, 65536, domain.DeepSeekOutputLimit, 0},
		{"Messages image", "/anthropic/v1/messages", `{"model":"deepseek-flash","max_tokens":100,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":[{"type":"text","text":"%s"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + png + `"}}]}]}`, 100, 100, 1},
		{"Chat image", "/openai/v1/chat/completions", `{"model":"deepseek-flash","max_tokens":100,"messages":[{"role":"user","content":[{"type":"text","text":"%s"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + png + `","detail":"high"}},{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`, 100, 100, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := deepseekChatReply(10, 0, 1)
			switch {
			case strings.HasSuffix(tc.path, "/responses"):
				reply = deepseekFile(t, "resp.out")
			case strings.HasPrefix(tc.path, "/anthropic"):
				reply = deepseekFile(t, "am_flash.out")
			}
			d := newFakeDeepSeek(t, replyWith(200, "application/json", reply))
			h, f, l := deepseekFixture(t, d)
			body := bodyOf(t, max(3000, len(tc.body)+100), tc.body)
			if w := serve(h, tc.path, body); w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			call := d.last(t)
			field := "max_tokens"
			if strings.HasSuffix(tc.path, "/responses") {
				field = "max_output_tokens"
			}
			if string(call.body[field]) != fmt.Sprint(tc.sent) || call.body["max_completion_tokens"] != nil {
				t.Fatalf("sent %s=%s: %s", field, call.body[field], call.raw)
			}
			var base64Bytes int64
			if tc.images > 0 {
				base64Bytes = int64(len(png))
			}
			input := 2*(int64(len(body))-base64Bytes) + 4096 + int64(tc.images)*domain.DeepSeekImageTokens
			r := f.reservations[0]
			want, _, _ := deepseekEstimate(input, tc.held, domain.DeepSeekContextWindow, r.Model)
			if r.Request.ReservedMicros != want || r.CostReserve != want {
				t.Fatalf("hold %d cost %d, want %d (input %d, output %d)", r.Request.ReservedMicros, r.CostReserve, want, input, tc.held)
			}
			text := int64(len(body)) - base64Bytes
			if admitted := l.charged["credential:ds-key"]; admitted != (text+3)/4+int64(tc.images)*domain.DeepSeekImageTokens+tc.sent {
				t.Fatalf("admitted %d tokens", admitted)
			}
		})
	}
}

// A Messages request is held at DeepSeek's output limit unless thinking is
// off. With deepseekHoldToolLessOverride false, only one that offers tools is;
// a limit above the ceiling holds the limit either way.
func TestDeepSeekMessagesHoldOutput(t *testing.T) {
	const ceiling = domain.DeepSeekOutputLimit
	for _, tc := range []struct {
		mode            deepseekMode
		tools, toolLess bool
		output, want    int64
	}{
		{deepseekThinking, false, true, 1024, ceiling},
		{deepseekThinking, true, true, 1024, ceiling},
		{deepseekMaxThinking, false, true, 1024, ceiling},
		{deepseekNoThinking, false, true, 1024, 1024},
		{deepseekNoThinking, true, true, 1024, 1024},
		{deepseekThinking, true, false, 1024, ceiling},
		{deepseekMaxThinking, true, false, 1024, ceiling},
		{deepseekThinking, false, false, 1024, 1024},
		{deepseekMaxThinking, false, false, 1024, 1024},
		{deepseekNoThinking, true, false, 1024, 1024},
		{deepseekNoThinking, false, false, 1024, 1024},
		{deepseekThinking, true, true, ceiling + 1, ceiling + 1},
		{deepseekThinking, true, false, ceiling + 1, ceiling + 1},
	} {
		if got := messagesHoldOutput(tc.output, ceiling, tc.mode, tc.tools, tc.toolLess); got != tc.want {
			t.Errorf("mode %d, tools %v, toolLess %v, output %d: held %d, want %d", tc.mode, tc.tools, tc.toolLess, tc.output, got, tc.want)
		}
	}
}

// Through the gateway, with deepseekHoldToolLessOverride at each value: a
// Messages request offers tools only with a non-empty tools array, and with
// the override off only such a request is held at DeepSeek's output limit,
// on a DeepSeek model and on a legacy route at DeepSeek's host alike. Thinking
// off holds the limit sent either way.
func TestDeepSeekToolLessOverride(t *testing.T) {
	const tool = `{"name":"get_weather","input_schema":{"type":"object","properties":{"city":{"type":"string"}}}}`
	for _, toolLess := range []bool{true, false} {
		for _, tc := range []struct {
			name, fields        string
			offersTools, thinks bool
		}{
			{"tools", `"tools":[` + tool + `],`, true, true},
			{"empty tools", `"tools":[],`, false, true},
			{"null tools", `"tools":null,`, false, true},
			{"no tools", ``, false, true},
			{"tools, thinking off", `"tools":[` + tool + `],"thinking":{"type":"disabled"},`, true, false},
		} {
			for _, legacy := range []bool{false, true} {
				route := "DeepSeek model"
				if legacy {
					route = "legacy route"
				}
				t.Run(fmt.Sprintf("%s/%s/toolLess=%v", route, tc.name, toolLess), func(t *testing.T) {
					d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "am_flash.out")))
					h, f, _ := deepseekFixture(t, d)
					model := "deepseek-v4-pro"
					if legacy {
						h, f = legacyFixture(t, d)
						model = "ds-legacy"
					}
					h.toolLess = &toolLess
					body := bodyOf(t, 3000, `{"model":"`+model+`","max_tokens":1024,`+tc.fields+`"messages":[{"role":"user","content":"%s"}]}`)
					p := plan{provider: "anthropic", path: "/v1/messages", key: f.key}
					if err := h.prepare(newRequest("/anthropic/v1/messages", body), &p, f.models); err != nil || p.tools != tc.offersTools {
						t.Fatalf("offers tools %v, want %v (%v)", p.tools, tc.offersTools, err)
					}
					if w := serve(h, "/anthropic/v1/messages", body); w.Code != 200 {
						t.Fatalf("HTTP %d %s", w.Code, w.Body)
					}
					if sent := string(d.last(t).body["max_tokens"]); sent != "1024" {
						t.Fatalf("sent max_tokens %s", sent)
					}
					held := int64(1024)
					if tc.thinks && (toolLess || tc.offersTools) {
						held = domain.DeepSeekOutputLimit
					}
					input, r := int64(2*len(body)+4096), f.reservations[0]
					want, _, _ := deepseekEstimate(input, held, domain.DeepSeekContextWindow, r.Model)
					if legacy {
						// Another vendor's model holds the larger of its own bound
						// and DeepSeek's.
						own, _, _ := estimate(input, 1024, r.Model)
						want = max(want, own)
					}
					if r.Request.ReservedMicros != want || r.CostReserve != want {
						t.Fatalf("hold %d cost %d, want %d (output %d)", r.Request.ReservedMicros, r.CostReserve, want, held)
					}
				})
			}
		}
	}
}

// The design's E9 end to end: a 120,000-byte Chat request to v4-pro with a
// client max_completion_tokens is held at 387,088 µUSD and sends max_tokens;
// its usage settles at 46,640 at peak and 23,320 off-peak.
func TestDeepSeekChatE9(t *testing.T) {
	for _, tc := range []struct {
		at     time.Time
		period string
		charge int64
	}{{deepseekPeak, domain.PricePeriodPeak, 46_640}, {deepseekOffPeak, domain.PricePeriodOffPeak, 23_320}} {
		d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekChatReply(50_000, 40_000, 8_000)))
		h, f, _ := deepseekFixture(t, d)
		at := tc.at
		h.now = func() time.Time { return at }
		body := bodyOf(t, 120_000, `{"model":"deepseek-v4-pro","max_completion_tokens":16384,"messages":[{"role":"user","content":"%s"}]}`)
		if w := serve(h, "/openai/v1/chat/completions", body); w.Code != 200 {
			t.Fatalf("HTTP %d %s", w.Code, w.Body)
		}
		if string(d.last(t).body["max_tokens"]) != "16384" {
			t.Fatalf("body %s", d.last(t).raw[:200])
		}
		if hold := f.reservations[0].Request.ReservedMicros; hold != 387_088 {
			t.Fatalf("hold %d", hold)
		}
		s := f.settlements[0]
		if s.Status != "completed" || s.ChargeMicros != tc.charge || s.CostMicros != tc.charge || s.Usage.PricePeriod != tc.period || s.Usage.InputTokens != 10_000 || s.Usage.CachedTokens != 40_000 {
			t.Fatalf("%s: settlement %+v", tc.period, s)
		}
	}
}

// A request is off-peak only when the time from its arrival to its pricing,
// widened by a minute on each side, misses every peak window, and only while
// DeepSeek's off-peak prices are not suspended and can be read. A model
// without an off-peak price records no period.
func TestDeepSeekPricePeriods(t *testing.T) {
	k1b := deepseekFile(t, "r2_K1b_cc_cache_second.out")
	for _, tc := range []struct {
		name             string
		received, priced time.Time
		state            func(context.Context) (domain.OffPeakState, error)
		noOffPeak        bool
		period           string
		charge           int64
	}{
		// E1: 160 uncached, 3,456 cached and 1 output token on flash.
		{"peak", deepseekPeak, deepseekPeak, nil, false, domain.PricePeriodPeak, 70},
		{"off-peak", deepseekOffPeak, deepseekOffPeak, nil, false, domain.PricePeriodOffPeak, 35},
		{"ends a minute before peak", time.Date(2026, 12, 7, 0, 58, 0, 0, time.UTC), time.Date(2026, 12, 7, 0, 58, 59, 0, time.UTC), nil, false, domain.PricePeriodOffPeak, 35},
		{"ends within a minute of peak", time.Date(2026, 12, 7, 0, 59, 30, 0, time.UTC), time.Date(2026, 12, 7, 0, 59, 30, 0, time.UTC), nil, false, domain.PricePeriodPeak, 70},
		{"runs into peak", time.Date(2026, 12, 7, 0, 30, 0, 0, time.UTC), time.Date(2026, 12, 7, 1, 30, 0, 0, time.UTC), nil, false, domain.PricePeriodPeak, 70},
		{"suspended", deepseekOffPeak, deepseekOffPeak, func(context.Context) (domain.OffPeakState, error) {
			return domain.OffPeakState{Suspended: true, Reason: "changed"}, nil
		}, false, domain.PricePeriodPeak, 70},
		{"state unreadable", deepseekOffPeak, deepseekOffPeak, func(context.Context) (domain.OffPeakState, error) {
			return domain.OffPeakState{}, errors.New("database down")
		}, false, domain.PricePeriodPeak, 70},
		{"no off-peak price", deepseekOffPeak, deepseekOffPeak, nil, true, "", 70},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDeepSeek(t, replyWith(200, "application/json", k1b))
			h, f, _ := deepseekFixture(t, d)
			if tc.state != nil {
				h.SetOffPeakState(tc.state)
			}
			if tc.noOffPeak {
				f.models[0].OffPeak = nil
			}
			calls := 0
			h.now = func() time.Time {
				if calls++; calls == 1 {
					return tc.received
				}
				return tc.priced
			}
			if w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			s := f.settlements[0]
			if s.Usage.PricePeriod != tc.period || s.ChargeMicros != tc.charge || s.CostMicros != tc.charge || s.Usage.InputTokens != 160 || s.Usage.CachedTokens != 3456 || s.Usage.OutputTokens != 1 {
				t.Fatalf("settlement %+v", s)
			}
		})
	}
	// Without a reader, or with an off-peak price that fails its checks, every
	// request settles at peak.
	h, f, _ := deepseekFixture(t, nil)
	h.SetOffPeakState(nil)
	h.now = func() time.Time { return deepseekOffPeak }
	p := plan{model: f.models[0], received: deepseekOffPeak}
	if got := h.pricePeriod(p); got != domain.PricePeriodPeak {
		t.Fatalf("no reader: %s", got)
	}
	h.SetOffPeakState(func(context.Context) (domain.OffPeakState, error) { return domain.OffPeakState{}, nil })
	p.model.OffPeak.Schedule = "unknown"
	if got := h.pricePeriod(p); got != domain.PricePeriodPeak {
		t.Fatalf("invalid off-peak price: %s", got)
	}
}

// The off-peak state is read at most once a minute; a read that failed is
// retried sooner.
func TestDeepSeekOffPeakStateIsCached(t *testing.T) {
	h, _, _ := deepseekFixture(t, nil)
	var reads int
	fail := true
	h.SetOffPeakState(func(context.Context) (domain.OffPeakState, error) {
		reads++
		if fail {
			return domain.OffPeakState{}, errors.New("unavailable")
		}
		return domain.OffPeakState{}, nil
	})
	if !h.offPeakSuspended() || !h.offPeakSuspended() || reads != 1 {
		t.Fatalf("an unreadable state: %d reads", reads)
	}
	h.offPeak.until = time.Now()
	fail = false
	if h.offPeakSuspended() || h.offPeakSuspended() || reads != 2 {
		t.Fatalf("after the retry: %d reads", reads)
	}
	if until := time.Until(h.offPeak.until); until > offPeakStateTTL || until < offPeakStateTTL-5*time.Second {
		t.Fatalf("cached for %s", until)
	}
}

// One caller at a time reads the off-peak state, without holding the lock
// that other callers need: while its read waits on the database, they answer
// at once from the cached verdict, which is suspended until a read succeeds.
// A failed read stores suspended.
func TestDeepSeekOffPeakStateIsReadByOneCaller(t *testing.T) {
	h, _, _ := deepseekFixture(t, nil)
	type outcome struct {
		state domain.OffPeakState
		err   error
	}
	var mu sync.Mutex
	reads := 0
	entered, outcomes := make(chan struct{}, 8), make(chan outcome)
	h.SetOffPeakState(func(ctx context.Context) (domain.OffPeakState, error) {
		mu.Lock()
		reads++
		mu.Unlock()
		entered <- struct{}{}
		select {
		case o := <-outcomes:
			return o.state, o.err
		case <-ctx.Done():
			return domain.OffPeakState{}, ctx.Err()
		}
	})
	// answers fails unless a caller that finds a read in flight answers want
	// without waiting for it.
	answers := func(want bool, who string) {
		t.Helper()
		got := make(chan bool, 1)
		go func() { got <- h.offPeakSuspended() }()
		select {
		case suspended := <-got:
			if suspended != want {
				t.Fatalf("%s: suspended %v, want %v", who, suspended, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s waited for another caller's read", who)
		}
	}
	// refresh starts a read, checks the callers meanwhile, then completes the
	// read with o and checks its caller's answer.
	refresh := func(o outcome, during, after bool) {
		t.Helper()
		first := make(chan bool, 1)
		go func() { first <- h.offPeakSuspended() }()
		<-entered
		answers(during, "a caller during the read")
		answers(during, "another caller during the read")
		outcomes <- o
		if suspended := <-first; suspended != after {
			t.Fatalf("the reading caller: suspended %v, want %v", suspended, after)
		}
		answers(after, "a caller after the read")
	}
	expire := func() {
		h.offPeak.mu.Lock()
		h.offPeak.until = time.Now().Add(-time.Second)
		h.offPeak.mu.Unlock()
	}
	refresh(outcome{}, true, false)
	expire()
	refresh(outcome{state: domain.OffPeakState{Suspended: true}}, false, true)
	expire()
	refresh(outcome{}, true, false)
	expire()
	refresh(outcome{err: errors.New("database down")}, false, true)
	mu.Lock()
	defer mu.Unlock()
	if reads != 4 {
		t.Fatalf("%d reads, want 4", reads)
	}
}

// How each upstream outcome settles on a DeepSeek route that is not streamed.
func TestDeepSeekReplySettlements(t *testing.T) {
	const chat = `{"model":"deepseek-v4-pro","messages":[{"role":"user","content":"hi"}]}`
	for _, tc := range []struct {
		name               string
		reply              func(http.ResponseWriter, *http.Request)
		status             int
		settled, code      string
		known              bool
		charge, cost       int64
		reaches, notReach  string
		input, cached, out int64
	}{
		{name: "completed", reply: replyWith(200, "application/json", deepseekFile(t, "cc_pro.out")), status: 200, settled: "completed", known: true, charge: 184, cost: 184, input: 91, out: 16},
		{name: "invalid model", reply: replyWith(400, "application/json", deepseekFile(t, "cc_badmodel.out")), status: 400, settled: "failed", code: "upstream_400", known: true, reaches: "(request_id: [redacted])", notReach: "10b27aac"},
		{name: "404", reply: replyWith(404, "application/json", deepseekFile(t, "r2_R3_resp_get_by_id.out")), status: 404, settled: "failed", code: "upstream_404", known: true},
		{name: "409", reply: replyWith(409, "application/json", `{"error":{"message":"conflict"}}`), status: 409, settled: "failed", code: "upstream_409", known: true},
		{name: "413", reply: replyWith(413, "application/json", `{"error":{"message":"too large"}}`), status: 413, settled: "failed", code: "upstream_413", known: true},
		{name: "415", reply: replyWith(415, "application/json", `{"error":{"message":"type"}}`), status: 415, settled: "failed", code: "upstream_415", known: true},
		{name: "422", reply: replyWith(422, "application/json", `{"error":{"message":"invalid"}}`), status: 422, settled: "failed", code: "upstream_422", known: true},
		// Another 4xx says nothing about the run: its cost stays pending.
		{name: "408", reply: replyWith(408, "application/json", `{"error":{"message":"timeout"}}`), status: 408, settled: "failed", code: "upstream_408"},
		// E11 at peak: a 50,000-byte body bounds 104,096 tokens at the cache-hit rate.
		{name: "content review", reply: replyWith(400, "application/json", `{"error":{"message":"Content Exists Risk (request_id: 1e7ea2b0-9b8d-4f0e-a8a8-4f0e9b8d1e7e)","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`), status: 400, settled: "failed", code: "upstream_400", known: true, charge: 4_581, cost: 4_581},
		{name: "error with usage after 200", reply: replyWith(200, "application/json", `{"error":{"message":"generation failed"},"usage":{"prompt_tokens":91,"completion_tokens":5}}`), status: 503, settled: "failed", code: "upstream_error", known: true, cost: 140, input: 91, out: 5},
		{name: "interrupted", reply: replyWith(200, "application/json", strings.Replace(deepseekFile(t, "cc_pro.out"), `"finish_reason":"stop"`, `"finish_reason":"insufficient_system_resource"`, 1)), status: 200, settled: "failed", code: "upstream_interrupted", known: true, cost: 184, reaches: "insufficient_system_resource", input: 91, out: 16},
		{name: "only keep-alive lines", reply: replyWith(200, "application/json", "\n\n\n"), status: 503, settled: "failed", code: "upstream_queue_timeout", reaches: deepseekOverloadedMessage},
		{name: "leading keep-alive lines", reply: replyWith(200, "application/json", "\n\n\n"+deepseekFile(t, "cc_pro.out")), status: 200, settled: "completed", known: true, charge: 184, cost: 184, input: 91, out: 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDeepSeek(t, tc.reply)
			h, f, _ := deepseekFixture(t, d)
			reviews := &fakeReviews{}
			h.reviews = reviews
			body := chat
			if tc.name == "content review" {
				body = bodyOf(t, 50_000, `{"model":"deepseek-v4-pro","messages":[{"role":"user","content":"%s"}]}`)
			}
			w := serve(h, "/openai/v1/chat/completions", body)
			if w.Code != tc.status || tc.reaches != "" && !strings.Contains(w.Body.String(), tc.reaches) || tc.notReach != "" && strings.Contains(w.Body.String(), tc.notReach) {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			s := f.settlements[0]
			if s.Status != tc.settled || s.ErrorCode != tc.code || s.Usage.Known != tc.known || s.ChargeMicros != tc.charge || s.CostMicros != tc.cost || s.Usage.InputTokens != tc.input || s.Usage.OutputTokens != tc.out || s.Usage.CachedTokens != tc.cached {
				t.Fatalf("settlement %+v", s)
			}
			if review := tc.name == "content review"; review != (s.Usage.CostBasis == domain.CostBasisContentReview) || review != (reviews.noted == 1) || review && s.Usage.PricePeriod != domain.PricePeriodPeak {
				t.Fatalf("content review %+v, noted %d", s.Usage, reviews.noted)
			}
			if s.Usage.Known && s.Status == "completed" && s.Usage.ReasoningTokens != 13 {
				t.Fatalf("reasoning tokens %d", s.Usage.ReasoningTokens)
			}
		})
	}
	// E11 off-peak: half the cache-hit rate.
	d := newFakeDeepSeek(t, replyWith(400, "application/json", `{"error":{"message":"content exists risk"}}`))
	h, f, _ := deepseekFixture(t, d)
	h.now = func() time.Time { return deepseekOffPeak }
	serve(h, "/openai/v1/chat/completions", bodyOf(t, 50_000, `{"model":"deepseek-v4-pro","messages":[{"role":"user","content":"%s"}]}`))
	if s := f.settlements[0]; s.CostMicros != 2_291 || s.ChargeMicros != 2_291 || s.Usage.PricePeriod != domain.PricePeriodOffPeak || s.Usage.CostBasis != domain.CostBasisContentReview {
		t.Fatalf("off-peak content review %+v", s)
	}
	// The charge never exceeds the reservation.
	p := plan{model: deepseekModel(dsPro), input: 1_000_000, reserved: 10}
	var s domain.Settlement
	h.settleContentReview(&s, p)
	if s.ChargeMicros != 10 || s.CostMicros != 44_000 {
		t.Fatalf("bounded charge %+v", s)
	}
	// The input bound stops at the context window.
	p.input, p.window, p.reserved = 4_198_400, domain.DeepSeekContextWindow, 1<<40
	h.settleContentReview(&s, p)
	if s.CostMicros != 46_138 {
		t.Fatalf("clamped content review cost %d", s.CostMicros)
	}
}

// logBuffer collects log output written from any goroutine.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// captureLogs sends the default logger's output to a buffer until the test
// ends.
func captureLogs(t *testing.T) *logBuffer {
	t.Helper()
	logs := &logBuffer{}
	previous, writer, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(writer)
		log.SetFlags(flags)
	})
	return logs
}

// A settlement the store refuses is logged with the request's ID and outcome:
// the client has its answer, but the request keeps its holds until recovery.
// Here the store refuses the bounded settlement of a content review refusal
// on a legacy route at DeepSeek's host.
func TestRefusedSettlementIsLogged(t *testing.T) {
	logs := captureLogs(t)
	d := newFakeDeepSeek(t, replyWith(400, "application/json", `{"error":{"message":"Content Exists Risk","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`))
	h, f := legacyFixture(t, d)
	f.settleError = errors.New("invalid content review settlement")
	w := serve(h, "/anthropic/v1/messages", `{"model":"ds-legacy","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`)
	if w.Code != 400 || len(f.settlements) != 0 {
		t.Fatalf("HTTP %d %s, %d settlements", w.Code, w.Body, len(f.settlements))
	}
	for _, want := range []string{"level=ERROR", `msg="Request settlement was not stored"`, "request_id=" + w.Header().Get("X-Request-Id"), "status=failed", "error_code=upstream_400", `error="invalid content review settlement"`} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log %q lacks %s", logs.String(), want)
		}
	}
}

// fakeReviews counts content review refusals in memory.
type fakeReviews struct {
	mu    sync.Mutex
	noted int
	wait  time.Duration
}

func (r *fakeReviews) note(context.Context, string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.noted++
	return nil
}

func (r *fakeReviews) pause(context.Context, string) (time.Duration, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.wait, nil
}

// A tenant whose requests DeepSeek's content review keeps refusing is paused
// on DeepSeek models before anything is reserved; other models still serve.
func TestDeepSeekContentReviewPausesTheTenant(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekChatReply(10, 0, 1)))
	h, f, _ := deepseekFixture(t, d)
	h.reviews = &fakeReviews{wait: 90*time.Second + time.Millisecond}
	w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`)
	var reply struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &reply)
	if w.Code != 429 || w.Header().Get("Retry-After") != "91" || reply.Error.Code != "content_review_limited" ||
		reply.Error.Message != "DeepSeek's content review refused more than 20 of this workspace's requests in 10 minutes, so DeepSeek models are paused for this workspace. Retry in 91 seconds." {
		t.Fatalf("HTTP %d %v %s", w.Code, w.Header(), w.Body)
	}
	if len(f.reservations) != 0 || len(d.requests()) != 0 {
		t.Fatal("a paused tenant's request was reserved or sent")
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, deepseekChatReply(3, 0, 1)) }))
	defer up.Close()
	oh, _ := fixture("openai", up.URL)
	oh.reviews = &fakeReviews{wait: time.Minute}
	if w := serve(oh, "/openai/v1/chat/completions", `{"model":"model","messages":[]}`); w.Code != 200 {
		t.Fatalf("another vendor's model: HTTP %d", w.Code)
	}
}

// The counter behind the pause, in Redis: refusals count in a window that
// starts with the first, and only more than 20 pause the tenant.
func TestRedisContentReviewCounter(t *testing.T) {
	client := testRedis(t)
	r := redisReviews{client}
	tenant := "test-" + requestID()
	t.Cleanup(func() { client.Del(context.Background(), reviewKey(tenant)) })
	ctx := context.Background()
	for i := 0; i < deepseekReviewLimit; i++ {
		if err := r.note(ctx, tenant); err != nil {
			t.Fatal(err)
		}
	}
	if wait, err := r.pause(ctx, tenant); err != nil || wait != 0 {
		t.Fatalf("paused after %d refusals: %s %v", deepseekReviewLimit, wait, err)
	}
	if err := r.note(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	if wait, err := r.pause(ctx, tenant); err != nil || wait <= 9*time.Minute || wait > deepseekReviewWindow {
		t.Fatalf("pause %s %v", wait, err)
	}
	if wait, err := r.pause(ctx, "test-"+requestID()); err != nil || wait != 0 {
		t.Fatalf("an unknown tenant is paused: %s %v", wait, err)
	}
}

// count_tokens is never charged to the customer. Its usage is recorded, and
// its upstream cost only if DeepSeek is found to bill it.
func TestDeepSeekCountTokens(t *testing.T) {
	for _, billed := range []bool{false, true} {
		for _, at := range []time.Time{deepseekPeak, deepseekOffPeak} {
			d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "r2_A1_am_count_tokens.out")))
			h, f, _ := deepseekFixture(t, d)
			h.UseCountTokensBilling(billed)
			when := at
			h.now = func() time.Time { return when }
			w := serve(h, "/anthropic/v1/messages/count_tokens", `{"model":"deepseek-v4-pro","messages":[{"role":"user","content":"Reply with the single word: pong"}]}`)
			if w.Code != 200 || w.Body.String() != `{"input_tokens":38}` {
				t.Fatalf("HTTP %d %s", w.Code, w.Body)
			}
			r, s := f.reservations[0], f.settlements[0]
			if r.Request.ReservedMicros != 0 || r.CostReserve != 0 || s.Status != "completed" || !s.Usage.Known || s.Usage.InputTokens != 38 || s.ChargeMicros != 0 {
				t.Fatalf("billed=%v: %+v %+v", billed, r, s)
			}
			// 38 tokens at $1.32 per million, or half off-peak.
			cost, period := int64(0), ""
			if billed {
				cost, period = 51, domain.PricePeriodPeak
				if at == deepseekOffPeak {
					cost, period = 26, domain.PricePeriodOffPeak
				}
			}
			if s.CostMicros != cost || s.Usage.PricePeriod != period {
				t.Fatalf("billed=%v at %s: %+v", billed, at, s)
			}
		}
	}
	if deepseekCountTokensBilled {
		t.Fatal("count_tokens is recorded as billed before DeepSeek is found to bill it")
	}
}

// On DeepSeek routes a 429, DeepSeek's account concurrency, pauses only the
// model on the key and its quota group, for Retry-After or 5 seconds, and
// the client gets Retry-After 5 when no route is left. A 402 pauses only the
// key, for at least 5 minutes, so a key of another funded account in the
// same group serves the request at once. 401, 403 and 5xx keep their rules.
func TestDeepSeekCooldowns(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		retryAfter string
		clientWait string
		cooled     map[string]time.Duration
	}{
		{"429", 429, "", "5", map[string]time.Duration{"credential:ds-key|model:deepseek-flash": 5 * time.Second, "group:ds-account|model:deepseek-flash": 5 * time.Second}},
		{"429 with Retry-After", 429, "12", "12", map[string]time.Duration{"credential:ds-key|model:deepseek-flash": 12 * time.Second, "group:ds-account|model:deepseek-flash": 12 * time.Second}},
		{"402", 402, "", "", map[string]time.Duration{"credential:ds-key": 5 * time.Minute}},
		{"402 with a longer Retry-After", 402, "600", "", map[string]time.Duration{"credential:ds-key": 10 * time.Minute}},
		{"401", 401, "", "", map[string]time.Duration{"credential:ds-key": 5 * time.Minute}},
		{"503", 503, "", "", map[string]time.Duration{"credential:ds-key": 30 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := []string{}
			if tc.retryAfter != "" {
				headers = append(headers, "Retry-After", tc.retryAfter)
			}
			d := newFakeDeepSeek(t, replyWith(tc.status, "application/json", deepseekFile(t, "badkey.out"), headers...))
			h, f, l := deepseekFixture(t, d)
			w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`)
			if w.Header().Get("Retry-After") != tc.clientWait || strings.Contains(w.Body.String(), "0000") {
				t.Fatalf("HTTP %d Retry-After %q %s", w.Code, w.Header().Get("Retry-After"), w.Body)
			}
			if fmt.Sprint(l.cooled) != fmt.Sprint(tc.cooled) {
				t.Fatalf("cooled %v, want %v", l.cooled, tc.cooled)
			}
			if s := f.settlements[0]; s.Status != "failed" || !s.Usage.Known || s.CostMicros != 0 {
				t.Fatalf("settlement %+v", s)
			}
		})
	}
	// Two keys of different DeepSeek accounts left in one group: the unfunded
	// one's 402 moves the request to the other, which is not paused.
	d := newFakeDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer upstream-secret" {
			replyWith(402, "application/json", `{"error":{"message":"Insufficient Balance"}}`)(w, r)
			return
		}
		replyWith(200, "application/json", deepseekChatReply(10, 0, 1))(w, r)
	})
	h, f, l := deepseekFixture(t, d)
	f.credentials = append(f.credentials, domain.Credential{ID: "ds-key-2", EndpointID: domain.DeepSeekEndpointID, Secret: "funded-secret", Enabled: true, QuotaGroup: "ds-account", RPM: 10000, TPM: 100000000, MaxConcurrency: 20, BudgetMicros: 1_000_000_000, Priority: -1})
	if w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"hi"}]}`); w.Code != 200 {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	if len(f.reroutes) != 1 || f.reroutes[0].ToCredentialID != "ds-key-2" || fmt.Sprint(l.cooled) != fmt.Sprint(map[string]time.Duration{"credential:ds-key": 5 * time.Minute}) {
		t.Fatalf("reroutes %+v cooled %v", f.reroutes, l.cooled)
	}
}

// DeepSeek quotes request IDs and masks keys in its messages; neither reaches
// a client, whatever the vendor.
func TestUpstreamMessagesHideDeepSeekIdentifiers(t *testing.T) {
	for raw, want := range map[string]string{
		deepseekFile(t, "cc_badmodel.out"):         "The upstream rejected the request: The supported API model names are deepseek-flash, deepseek-v4-pro, but you passed deepseek-nope. (request_id: [redacted])",
		deepseekFile(t, "r2_A9a_am_bad_model.out"): "The upstream rejected the request: The supported API model names are deepseek-flash, deepseek-v4-pro, but you passed deepseek-nope. (request_id: [redacted])",
		deepseekFile(t, "badkey.out"):              "The upstream rejected the request: Authentication Fails, Your api key: [redacted] is invalid (request_id: [redacted])",
		deepseekFile(t, "r3_P6.out"):               "The upstream rejected the request: stream_options should be set along with stream = true (request_id: [redacted])",
	} {
		if got := upstreamError([]byte(raw)); got != want {
			t.Errorf("got %q\nwant %q", got, want)
		}
	}
	body := redactedErrorBody([]byte(`{"error":{"message":"Busy (request_id: 1e7ea2b0-9b8d-4f0e-a8a8-4f0e9b8d1e7e) for ****AbCd","type":"server_error"},"usage":{"prompt_tokens":3,"completion_tokens":0}}`))
	if strings.Contains(string(body), "1e7ea2b0") || strings.Contains(string(body), "AbCd") || !strings.Contains(string(body), `"usage"`) || !strings.Contains(string(body), `"type":"server_error"`) {
		t.Fatalf("relayed error body %s", body)
	}
}

// A DeepSeek reply that is not streamed sends its status at once and its body
// when done. While the body is pending, the client gets "\n" every interval,
// which JSON parsers skip, after a 200 with Content-Type application/json; an
// error then arrives as DeepSeek's own JSON error body, redacted. A quick
// reply keeps its status.
func TestDeepSeekJSONKeepAlive(t *testing.T) {
	slow := func(reply string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			time.Sleep(250 * time.Millisecond)
			_, _ = io.WriteString(w, reply)
		}
	}
	d := newFakeDeepSeek(t, slow(deepseekFile(t, "r3_T1.out")))
	h, f, _ := deepseekFixture(t, d)
	h.beatEvery = 50 * time.Millisecond
	w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[{"role":"user","content":"count primes"}]}`)
	body := w.Body.String()
	trimmed := strings.TrimLeft(body, "\n")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || len(body)-len(trimmed) < 2 || trimmed != deepseekFile(t, "r3_T1.out") {
		t.Fatalf("HTTP %d %v %q", w.Code, w.Header(), body[:min(len(body), 80)])
	}
	if s := f.settlements[0]; s.Status != "completed" || !s.Usage.Known || s.Usage.OutputTokens != 1912 || s.Usage.ReasoningTokens != 1910 {
		t.Fatalf("settlement %+v", s)
	}
	if strings.Contains(body, "keepalive") {
		t.Fatal("an SSE comment reached a JSON reply")
	}
	// An error after the first beat is DeepSeek's error body with HTTP 200.
	d.answer(slow(`{"error":{"message":"Model busy (request_id: 1e7ea2b0-9b8d-4f0e-a8a8-4f0e9b8d1e7e)","type":"server_error"}}`))
	h, f, _ = deepseekFixture(t, d)
	h.beatEvery = 50 * time.Millisecond
	w = serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[]}`)
	var reply struct {
		Error struct{ Message, Type string } `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != 200 || reply.Error.Message != "Model busy (request_id: [redacted])" || reply.Error.Type != "server_error" || !strings.HasPrefix(w.Body.String(), "\n") {
		t.Fatalf("HTTP %d %q", w.Code, w.Body)
	}
	if s := f.settlements[0]; s.Status != "failed" || s.ErrorCode != "upstream_error" {
		t.Fatalf("settlement %+v", s)
	}
	// Before any beat, the same error is the gateway's 503.
	d.answer(replyWith(200, "application/json", `{"error":{"message":"Model busy"}}`))
	h, _, _ = deepseekFixture(t, d)
	h.beatEvery = time.Minute
	if w = serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[]}`); w.Code != 503 || !strings.Contains(w.Body.String(), "The selected upstream returned an error") || strings.HasPrefix(w.Body.String(), "\n") {
		t.Fatalf("quick error: HTTP %d %q", w.Code, w.Body)
	}
	// A quick reply keeps the upstream's status and body exactly.
	d.answer(replyWith(200, "application/json", deepseekFile(t, "cc_flash.out")))
	if w = serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[]}`); w.Code != 200 || w.Body.String() != deepseekFile(t, "cc_flash.out") {
		t.Fatalf("quick reply: HTTP %d %q", w.Code, w.Body)
	}
}

// The deadline of a DeepSeek request follows the output it holds; its
// concurrency lease stays at seven minutes and is renewed.
func TestDeepSeekDeadlines(t *testing.T) {
	for _, tc := range []struct {
		holdOutput int64
		want       time.Duration
	}{
		{8192, 15 * time.Minute},
		{65536, 10*time.Minute + 1639*time.Second},
		{131072, 10*time.Minute + 3277*time.Second},
		{domain.DeepSeekOutputLimit, 90 * time.Minute},
	} {
		p := plan{model: deepseekModel(dsPro), holdOutput: tc.holdOutput}
		if got := p.timeout(); got != tc.want {
			t.Errorf("hold %d: deadline %s, want %s", tc.holdOutput, got, tc.want)
		}
		if got := p.lease(); got != requestTimeout+leaseMargin {
			t.Errorf("hold %d: lease %s", tc.holdOutput, got)
		}
	}
	if got := (plan{model: deepseekModel(dsPro), count: true}).timeout(); got != requestTimeout {
		t.Errorf("count_tokens deadline %s", got)
	}
	// Through the gateway: a Chat request with the thinking default runs up
	// to 37.3 minutes.
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekChatReply(10, 0, 1)))
	h, f, l := deepseekFixture(t, d)
	started := time.Now()
	if w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[]}`); w.Code != 200 {
		t.Fatalf("HTTP %d", w.Code)
	}
	if left := f.deadline.Sub(started); left < 37*time.Minute || left > 37*time.Minute+20*time.Second {
		t.Fatalf("deadline in %s", left)
	}
	if l.leases[0] != requestTimeout+leaseMargin {
		t.Fatalf("lease %s", l.leases[0])
	}
}

// Chat usage without prompt_tokens_details takes its cache reads from
// DeepSeek's prompt_cache_hit_tokens, for every vendor, when they fit the
// prompt; cached_tokens wins when both are present.
func TestUsageCacheHitFallback(t *testing.T) {
	for _, tc := range []struct {
		raw                   string
		input, cached         int64
		known, disagree, note bool
	}{
		{`{"prompt_tokens":3616,"completion_tokens":1,"prompt_cache_hit_tokens":3456,"prompt_cache_miss_tokens":160}`, 160, 3456, true, false, false},
		{`{"prompt_tokens":100,"completion_tokens":1,"prompt_cache_hit_tokens":101}`, 100, 0, true, false, false},
		{`{"prompt_tokens":100,"completion_tokens":1,"prompt_cache_hit_tokens":-1}`, 100, 0, true, false, false},
		{`{"prompt_tokens":100,"completion_tokens":1,"prompt_cache_hit_tokens":"5"}`, 100, 0, true, false, false},
		{`{"prompt_tokens":100,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":30},"prompt_cache_hit_tokens":40}`, 70, 30, true, true, false},
		{`{"prompt_tokens":100,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":30},"prompt_cache_hit_tokens":30}`, 70, 30, true, false, false},
		{`{"prompt_tokens":100,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":30}}`, 70, 30, true, false, false},
		{`{"input_tokens":100,"output_tokens":1,"prompt_cache_hit_tokens":40}`, 100, 0, true, false, false},
	} {
		u, ok := parseUsage(json.RawMessage(tc.raw), "openai")
		if ok != tc.known || u.InputTokens != tc.input || u.CachedTokens != tc.cached || cachedHitDisagrees(json.RawMessage(tc.raw)) != tc.disagree {
			t.Errorf("%s: %+v %v", tc.raw, u, ok)
		}
	}
	// Reasoning tokens are recorded on DeepSeek routes, bounded by the output.
	for raw, want := range map[string]int64{
		`{"prompt_tokens":10,"completion_tokens":5,"completion_tokens_details":{"reasoning_tokens":3}}`:   3,
		`{"prompt_tokens":10,"completion_tokens":5,"completion_tokens_details":{"reasoning_tokens":9}}`:   5,
		`{"prompt_tokens":10,"completion_tokens":5,"completion_tokens_details":{"reasoning_tokens":"x"}}`: 0,
		`{"input_tokens":10,"output_tokens":5,"output_tokens_details":{"reasoning_tokens":4}}`:            4,
	} {
		u, ok := parseRouteUsage(json.RawMessage(raw), "openai", true)
		if !ok || u.ReasoningTokens != want {
			t.Errorf("%s: %+v", raw, u)
		}
		if u, _ := parseUsage(json.RawMessage(raw), "openai"); u.ReasoningTokens != 0 {
			t.Errorf("reasoning recorded off DeepSeek routes: %s", raw)
		}
	}
	u, ok := parseRouteUsage(json.RawMessage(`{"input_tokens":5,"output_tokens":4,"cache_creation":{"ephemeral_1h_input_tokens":7},"cache_creation_input_tokens":7,"output_tokens_details":{"thinking_tokens":3}}`), "anthropic", true)
	if !ok || u.CacheWriteTokens != 7 || u.ReasoningTokens != 3 {
		t.Fatalf("DeepSeek one-hour cache write: %+v %v", u, ok)
	}
	if _, ok := parseUsage(json.RawMessage(`{"input_tokens":5,"output_tokens":4,"cache_creation":{"ephemeral_1h_input_tokens":7},"cache_creation_input_tokens":7}`), "anthropic"); ok {
		t.Fatal("Anthropic one-hour cache writes became priced")
	}
}

// DeepSeek's trace ID of the last attempt is kept for operators.
func TestDeepSeekTraceIDIsRecorded(t *testing.T) {
	for id, want := range map[string]string{"43568cb2fd04e423946b2ae0a9b92e8c": "43568cb2fd04e423946b2ae0a9b92e8c", "bad id;": "", strings.Repeat("a", 129): ""} {
		d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "cc_flash.out"), "X-Ds-Trace-Id", id))
		h, f, _ := deepseekFixture(t, d)
		w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","messages":[]}`)
		if got := f.payloads[w.Header().Get("X-Request-Id")].UpstreamTraceID; got != want {
			t.Fatalf("trace ID %q, want %q", got, want)
		}
	}
}

// DeepSeek keeps no responses: its replies are never bound, retrieving one
// by ID answers 404 locally, and a stateless replay of reasoning items is
// served.
func TestDeepSeekResponsesAreNotBound(t *testing.T) {
	d := newFakeDeepSeek(t, replyWith(200, "application/json", deepseekFile(t, "r3_R2.out")))
	h, f, _ := deepseekFixture(t, d)
	if w := serve(h, "/openai/v1/responses", deepseekFile(t, "r3_R2.req.json")); w.Code != 200 {
		t.Fatalf("replay: HTTP %d %s", w.Code, w.Body)
	}
	if len(f.resources) != 0 || f.settlements[0].Status != "completed" || f.settlements[0].Usage.OutputTokens != 70 {
		t.Fatalf("resources %v settlement %+v", f.resources, f.settlements)
	}
	calls := len(d.requests())
	for _, method := range []string{"GET", "DELETE"} {
		r := httptest.NewRequest(method, "/openai/v1/responses/ebdb56ac-3fed-4d6b-bac3-5c179a8e9865", nil)
		r.Header.Set("Authorization", "Bearer rp_test")
		if w := serveRequest(h, r); w.Code != 404 || !strings.Contains(w.Body.String(), "Resource not found") {
			t.Fatalf("%s: HTTP %d %s", method, w.Code, w.Body)
		}
	}
	if len(d.requests()) != calls || len(f.reservations) != 1 {
		t.Fatal("retrieval reached DeepSeek or reserved")
	}
}

// A DeepSeek reply cut short is told apart by its cause: the gateway's
// deadline, a client that left, a stalled stream, or the upstream itself.
func TestDeepSeekCutClassification(t *testing.T) {
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	gone, cancelGone := context.WithCancel(context.Background())
	cancelGone()
	fired := watchStall(time.Millisecond, func(error) {})
	time.Sleep(20 * time.Millisecond)
	for _, tc := range []struct {
		ctx          context.Context
		stall        *stallWatch
		status, code string
	}{
		{expired, nil, "failed", "gateway_deadline"},
		{gone, nil, "canceled", "client_disconnected"},
		{context.Background(), fired, "failed", "upstream_stalled"},
		{context.Background(), nil, "failed", "invalid_response"},
	} {
		r := httptest.NewRequest("POST", "/openai/v1/chat/completions", nil).WithContext(tc.ctx)
		if status, code := deepseekCut(r, tc.stall, "invalid_response"); status != tc.status || code != tc.code {
			t.Errorf("got %s/%s, want %s/%s", status, code, tc.status, tc.code)
		}
	}
	// A reply whose body the deadline cut is answered with the time limit.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	h, f, _ := deepseekFixture(t, nil)
	h.target = func(domain.Endpoint, string) (string, string) { return upstream.URL, "bearer" }
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	w := httptest.NewRecorder()
	p := plan{provider: "openai", path: "/v1/chat/completions", model: f.models[0], key: f.key, body: []byte(`{}`), deepseekBody: true}
	r := httptest.NewRequest("POST", "/openai/v1/chat/completions", nil).WithContext(ctx)
	result := h.forward(w, r, p, candidate{credential: f.credentials[0], endpoint: f.endpoints[0], deepseek: true, base: upstream.URL, authMode: "bearer", model: dsFlash})
	if s := result.settlement; s.Status != "failed" || s.ErrorCode != "gateway_deadline" || s.Usage.Known || !strings.Contains(w.Body.String(), deepseekDeadlineMessage) {
		t.Fatalf("settlement %+v, client received %d %s", s, w.Code, w.Body)
	}
}
