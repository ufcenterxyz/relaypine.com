package relay

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const flashStreamBody = `{"model":"deepseek-flash","messages":[{"role":"user","content":"hello"}],"max_tokens":100,"stream":true}`

func writeBailianStart(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":%q,\"usage\":{\"input_tokens\":1740,\"output_tokens\":0}}}\n\n", domain.BailianFlashID)
}

func writeBailianDelta(w http.ResponseWriter, input, cached int) {
	fmt.Fprintf(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"input_tokens\":%d,\"output_tokens\":49,\"cache_creation_input_tokens\":0,\"cache_read_input_tokens\":%d,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\n", input, cached, cached)
	fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
}

func TestBailianFinalPromptReplacesEstimate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		input, read int
	}{{"cold", 1687, 0}, {"hot", 23, 1664}, {"fully cached", 0, 1687}} {
		t.Run(tc.name, func(t *testing.T) {
			h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Accept") == "text/event-stream" {
					writeBailianStart(w)
					writeBailianDelta(w, tc.input, tc.read)
					return
				}
				fmt.Fprintf(w, `{"model":%q,"usage":{"input_tokens":%d,"output_tokens":49,"cache_creation_input_tokens":0,"cache_read_input_tokens":%d}}`, domain.BailianFlashID, tc.input, tc.read)
			})
			l.loads = map[string]float64{"credential:ds-key": .7}
			w := serve(h, "/anthropic/v1/messages", flashStreamBody)
			if w.Code != 200 || strings.Contains(w.Body.String(), "1740") || !strings.Contains(w.Body.String(), fmt.Sprintf(`"input_tokens":%d`, tc.input)) || !strings.Contains(w.Body.String(), "message_stop") {
				t.Fatalf("client saw the estimate or lost usage %.550s", w.Body.String())
			}
			plain := serve(h, "/anthropic/v1/messages", strings.Replace(flashStreamBody, "true", "false", 1))
			if plain.Code != 200 || len(f.settlements) != 2 {
				t.Fatal("missing settlement")
			}
			a, b := f.settlements[0], f.settlements[1]
			if !a.Usage.Known || a.Usage.InputTokens != int64(tc.input) || a.Usage.CachedTokens != int64(tc.read) || a.Usage.OutputTokens != 49 || a.Usage.PromptTokens() != 1687 || a.ChargeMicros != b.ChargeMicros || a.CostMicros != b.CostMicros || a.ChargeMicros == 0 {
				t.Fatalf("incorrect streamed bill %+v vs %+v", a, b)
			}
		})
	}
}

func TestBailianEstimateAloneIsNeverCharged(t *testing.T) {
	h, f, _ := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		writeBailianStart(w)
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":12}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	})
	f.credentials[0].Enabled = false
	serve(h, "/anthropic/v1/messages", flashStreamBody)
	if len(f.settlements) != 1 || f.settlements[0].Usage.Known || f.settlements[0].ChargeMicros != 0 {
		t.Fatal("speculative input billed")
	}
}

func TestBailianFirstMessageDeadline(t *testing.T) {
	for _, ping := range []bool{false, true} {
		t.Run(fmt.Sprint("ping-", ping), func(t *testing.T) {
			var hits atomic.Int32
			h, f, l := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				w.Header().Set("Content-Type", "text/event-stream")
				if ping {
					w.WriteHeader(200)
					w.(http.Flusher).Flush()
				}
				for {
					select {
					case <-r.Context().Done():
						return
					case <-time.After(10 * time.Millisecond):
						if ping {
							fmt.Fprint(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
							w.(http.Flusher).Flush()
						}
					}
				}
			})
			l.loads = map[string]float64{"credential:ds-key": .8}
			h.beatEvery = 15 * time.Millisecond
			h.firstMessageAfter = 140 * time.Millisecond
			h.stallAfter = 1200 * time.Millisecond
			now := time.Now()
			w := serve(h, "/anthropic/v1/messages", flashStreamBody)
			if time.Since(now) > time.Second || hits.Load() != 1 || len(f.settlements) != 1 || len(f.reroutes) != 0 || !strings.Contains(w.Body.String(), "event: error") || strings.Contains(w.Body.String(), "message_start") {
				t.Fatalf("late or replayed response HTTP %d %.400s", w.Code, w.Body.String())
			}
			a := f.settlements[0]
			if a.ErrorCode != "upstream_timeout" || a.Usage.Known || a.ChargeMicros != 0 || l.cooled["credential:bj-key"] == 0 {
				t.Fatalf("timeout settlement %+v", a)
			}
		})
	}
}

func TestBailianReuseAndLongOutput(t *testing.T) {
	addresses := make(chan string, 4)
	h, f, _ := flashFixture(t, func(w http.ResponseWriter, r *http.Request) {
		addresses <- r.RemoteAddr
		_, _ = io.Copy(io.Discard, r.Body)
		if strings.HasSuffix(r.URL.Path, "count_tokens") {
			fmt.Fprint(w, `{"input_tokens":12}`)
			return
		}
		writeBailianStart(w)
		w.(http.Flusher).Flush()
		time.Sleep(220 * time.Millisecond)
		writeBailianDelta(w, 23, 1664)
		w.(http.Flusher).Flush()
	})
	f.credentials[0].Enabled = false
	h.firstMessageAfter = 130 * time.Millisecond
	if w := serve(h, "/anthropic"+countPath, `{"model":"deepseek-flash","messages":[{"role":"user","content":"hello"}]}`); w.Code != 200 {
		t.Fatal("count failed")
	}
	conn := <-addresses
	for i := 0; i < 2; i++ {
		w := serve(h, "/anthropic/v1/messages", flashStreamBody)
		if !strings.Contains(w.Body.String(), "message_stop") || len(addresses) != 1 || <-addresses != conn {
			t.Fatalf("missing completion or new connection %.500s", w.Body.String())
		}
	}
	p := plan{provider: "anthropic", path: "/v1/messages", model: f.models[0], stream: true}
	bj, pooled, _ := h.attemptTransport(p, candidate{endpoint: f.endpoints[1]})
	ds, _, _ := h.attemptTransport(p, candidate{endpoint: f.endpoints[0], deepseek: true})
	proxy, reused, _ := h.attemptTransport(p, candidate{endpoint: f.endpoints[1], proxyURL: "socks5://localhost:1080"})
	if !pooled || bj == nil || ds == bj || reused || proxy == bj {
		t.Fatal("cross-supplier or proxied transport reuse")
	}
}
