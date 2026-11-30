package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// streamDeepSeek answers with events, written in the given pieces with a
// flush after each, then closes the stream.
func streamDeepSeek(pieces ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.WriteHeader(200)
		for _, piece := range pieces {
			_, _ = io.WriteString(w, piece)
			w.(http.Flusher).Flush()
		}
	}
}

// withoutLastEvent drops a stream's terminal event.
func withoutLastEvent(t *testing.T, stream, last string) string {
	t.Helper()
	if !strings.HasSuffix(stream, last) {
		t.Fatalf("the stream does not end with %q", last)
	}
	return strings.TrimSuffix(stream, last)
}

// DeepSeek sends a stream's final usage before its terminal event. When the
// upstream then closes without that event, the request completes at the
// final usage and the client receives the missing terminator.
func TestDeepSeekStreamFinalUsageWithoutTerminator(t *testing.T) {
	for _, tc := range []struct {
		name, path, model, stream, last, terminator string
		input, output, reasoning                    int64
	}{
		{"Chat", "/openai/v1/chat/completions", dsFlash, deepseekFile(t, "cc_flash_stream_nousage.out"), "data: [DONE]\n\n", "data: [DONE]\n\n", 38, 15, 12},
		{"Messages", "/anthropic/v1/messages", dsPro, deepseekFile(t, "am_pro_stream.out"), "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", 91, 11, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cut := withoutLastEvent(t, tc.stream, tc.last)
			d := newFakeDeepSeek(t, streamDeepSeek(cut))
			h, f, _ := deepseekFixture(t, d)
			w := serve(h, tc.path, `{"model":"`+tc.model+`","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"Reply with the single word: pong"}]}`)
			if w.Code != 200 || w.Body.String() != cut+tc.terminator {
				t.Fatalf("HTTP %d, client received %q", w.Code, w.Body.String()[max(0, w.Body.Len()-200):])
			}
			s := f.settlements[0]
			if s.Status != "completed" || !s.Usage.Known || s.Usage.InputTokens != tc.input || s.Usage.OutputTokens != tc.output || s.Usage.ReasoningTokens != tc.reasoning || s.ChargeMicros == 0 || s.ChargeMicros != s.CostMicros {
				t.Fatalf("settlement %+v", s)
			}
		})
	}
}

// A client that leaves once final usage arrived is charged for it, as for
// any cancellation after final usage, instead of leaving the cost pending.
func TestDeepSeekStreamClientLeavesAfterFinalUsage(t *testing.T) {
	for _, tc := range []struct {
		name, path, model, stream, terminal string
	}{
		{"Chat", "/openai/v1/chat/completions", dsFlash, deepseekFile(t, "cc_flash_stream_nousage.out"), `"finish_reason":"stop"`},
		{"Messages", "/anthropic/v1/messages", dsPro, deepseekFile(t, "am_pro_stream.out"), `"stop_reason":"end_turn"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDeepSeek(t, streamDeepSeek(tc.stream))
			h, f, _ := deepseekFixture(t, d)
			r := newRequest(tc.path, `{"model":"`+tc.model+`","max_tokens":256,"stream":true,"messages":[]}`)
			h.ServeHTTP(&terminalDisconnectWriter{ResponseRecorder: httptest.NewRecorder(), terminal: tc.terminal}, r)
			s := f.settlements[0]
			if s.Status != "canceled" || s.ErrorCode != "client_disconnected" || !s.Usage.Known || s.ChargeMicros == 0 || s.ChargeMicros != s.CostMicros {
				t.Fatalf("settlement %+v", s)
			}
		})
	}
}

// How failures inside a DeepSeek stream settle and what the client receives.
func TestDeepSeekStreamFailures(t *testing.T) {
	const chatDelta = "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"p\"},\"finish_reason\":null}]}\n\n"
	const messageStart = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":91,\"output_tokens\":0}}}\n\n"
	const queued = "data: {\"error\":{\"message\":\"Request timed out before it started (request_id: 1e7ea2b0-9b8d-4f0e-a8a8-4f0e9b8d1e7e)\",\"type\":\"timeout\"}}\n\n"
	const rewritten = "event: error\ndata: {\"error\":{\"message\":\"Request timed out before it started (request_id: [redacted])\",\"type\":\"overloaded_error\"},\"type\":\"error\"}\n\n"
	for _, tc := range []struct {
		name, path, stream string
		status             int
		settled, code      string
		known              bool
		charged            bool
		client             string
	}{
		{"Chat error chunk with usage", "/openai/v1/chat/completions", chatDelta + "data: {\"error\":{\"message\":\"generation failed\"},\"usage\":{\"prompt_tokens\":38,\"completion_tokens\":5}}\n\n", 200, "failed", "upstream_stream_error", true, false, ""},
		{"Messages error event with usage", "/anthropic/v1/messages", messageStart + "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"failed\"},\"usage\":{\"input_tokens\":91,\"output_tokens\":5}}\n\n", 200, "failed", "upstream_stream_error", true, false, ""},
		{"Messages error event without usage", "/anthropic/v1/messages", messageStart + "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"failed\"}}\n\n", 200, "failed", "upstream_stream_error", false, false, ""},
		{"Chat interrupted", "/openai/v1/chat/completions", chatDelta + "data: {\"id\":\"c\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"\"},\"finish_reason\":\"insufficient_system_resource\"}],\"usage\":{\"prompt_tokens\":38,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n", 200, "failed", "upstream_interrupted", true, false, "insufficient_system_resource"},
		{"queue timeout before anything", "/anthropic/v1/messages", queued, 503, "failed", "upstream_queue_timeout", false, false, deepseekOverloadedMessage},
		{"queue timeout after keep-alive", "/anthropic/v1/messages", ": keep-alive\n\n" + queued, 200, "failed", "upstream_queue_timeout", false, false, ": keep-alive\n\n" + rewritten},
		{"unnamed error after the start", "/anthropic/v1/messages", messageStart + queued, 200, "failed", "upstream_stream_error", false, false, messageStart + rewritten},
		{"Chat error as the first frame", "/openai/v1/chat/completions", queued, 200, "failed", "upstream_queue_timeout", false, false, queued},
		{"Responses unnamed error as the first frame", "/openai/v1/responses", queued, 200, "failed", "upstream_queue_timeout", false, false, queued},
		// Only DeepSeek's unnamed frame says it could not start the request.
		{"Messages error event first", "/anthropic/v1/messages", "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"failed\"}}\n\n", 200, "failed", "upstream_stream_error", false, false, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"failed\"}}\n\n"},
		{"Responses error event first", "/openai/v1/responses", "event: error\ndata: {\"type\":\"error\",\"code\":\"server_error\",\"message\":\"failed\"}\n\n", 200, "failed", "upstream_stream_error", false, false, "event: error\ndata: {\"type\":\"error\",\"code\":\"server_error\",\"message\":\"failed\"}\n\n"},
		{"Responses failed first", "/openai/v1/responses", "event: response.failed\ndata: {\"type\":\"response.failed\",\"response\":{\"id\":\"r\",\"status\":\"failed\",\"error\":{\"code\":\"server_error\",\"message\":\"failed\"}}}\n\n", 200, "failed", "upstream_stream_error", false, false, "response.failed"},
		{"Chat typed error first", "/openai/v1/chat/completions", "data: {\"type\":\"error\",\"error\":{\"message\":\"failed\"}}\n\n", 200, "failed", "upstream_stream_error", false, false, "data: {\"type\":\"error\",\"error\":{\"message\":\"failed\"}}\n\n"},
		{"only keep-alive comments", "/openai/v1/chat/completions", ": keep-alive\n\n: keep-alive\n\n", 200, "failed", "upstream_queue_timeout", false, false, ": keep-alive\n\n: keep-alive\n\ndata: {\"error\":{\"message\":\"The upstream stream ended before completion\",\"type\":\"upstream_error\"},\"type\":\"error\"}\n\n"},
		{"cut without final usage", "/openai/v1/chat/completions", chatDelta, 200, "failed", "upstream_stream_incomplete", false, false, chatDelta + "data: {\"error\":{\"message\":\"The upstream stream ended before completion\",\"type\":\"upstream_error\"},\"type\":\"error\"}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDeepSeek(t, streamDeepSeek(tc.stream))
			h, f, _ := deepseekFixture(t, d)
			w := serve(h, tc.path, `{"model":"deepseek-flash","max_tokens":64,"stream":true,"messages":[]}`)
			if w.Code != tc.status || tc.client != "" && !strings.Contains(w.Body.String(), tc.client) {
				t.Fatalf("HTTP %d, client received %q", w.Code, w.Body)
			}
			if tc.status == 200 && strings.HasPrefix(tc.client, ":") && w.Body.String() != tc.client {
				t.Fatalf("client received %q, want %q", w.Body, tc.client)
			}
			s := f.settlements[0]
			if s.Status != tc.settled || s.ErrorCode != tc.code || s.Usage.Known != tc.known || s.ChargeMicros != 0 || tc.known != (s.CostMicros > 0) {
				t.Fatalf("settlement %+v", s)
			}
		})
	}
}

// DeepSeek's keep-alive comments reach the client unchanged.
func TestDeepSeekStreamRelaysKeepAliveComments(t *testing.T) {
	stream := ": keep-alive\n\n" + deepseekFile(t, "cc_pro_stream.out")
	d := newFakeDeepSeek(t, streamDeepSeek(stream))
	h, f, _ := deepseekFixture(t, d)
	w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-v4-pro","max_tokens":256,"stream":true,"messages":[]}`)
	if w.Code != 200 || w.Body.String() != stream || f.settlements[0].Status != "completed" {
		t.Fatalf("HTTP %d %+v", w.Code, f.settlements)
	}
}

// A stream that outlives the gateway's deadline settles gateway_deadline, not
// as a client that left, and the client gets the gateway's error event.
func TestDeepSeekStreamDeadline(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"p\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "POST", upstream.URL, nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	h, f, _ := deepseekFixture(t, nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/openai/v1/chat/completions", nil).WithContext(ctx)
	var s domain.Settlement
	h.deepseekStream(w, r, response, response.Body, plan{provider: "openai", path: "/v1/chat/completions", model: f.models[0]}, &s, nil)
	if s.Status != "failed" || s.ErrorCode != "gateway_deadline" || s.Usage.Known {
		t.Fatalf("settlement %+v", s)
	}
	if !strings.HasSuffix(w.Body.String(), "data: {\"error\":{\"message\":\"The request exceeded the gateway's time limit.\",\"type\":\"upstream_error\"},\"type\":\"error\"}\n\n") {
		t.Fatalf("client received %q", w.Body)
	}
}

// A stream cut by the gateway's deadline before anything reached the client
// gets the answer a reply that is not streamed gets: 503 upstream_timeout.
func TestDeepSeekStreamDeadlineBeforeAnything(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, "POST", upstream.URL, nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	h, f, _ := deepseekFixture(t, nil)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/openai/v1/chat/completions", nil).WithContext(ctx)
	var s domain.Settlement
	h.deepseekStream(w, r, response, response.Body, plan{provider: "openai", path: "/v1/chat/completions", model: f.models[0]}, &s, nil)
	if s.Status != "failed" || s.ErrorCode != "gateway_deadline" || s.Usage.Known {
		t.Fatalf("settlement %+v", s)
	}
	var reply struct {
		Error struct{ Type, Code, Message string } `json:"error"`
	}
	if json.Unmarshal(w.Body.Bytes(), &reply) != nil || w.Code != 503 || reply.Error.Code != "upstream_timeout" || reply.Error.Type != "upstream_timeout" || reply.Error.Message != deepseekDeadlineMessage {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
}

// A DeepSeek stream whose upstream sends nothing, not even a keep-alive
// comment, for the stall time ends as upstream_stalled.
func TestDeepSeekStreamStall(t *testing.T) {
	d := newFakeDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		for i := 0; i < 3; i++ {
			// Comments keep the stream alive.
			_, _ = io.WriteString(w, ": keep-alive\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"p\"},\"finish_reason\":null}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	h, f, _ := deepseekFixture(t, d)
	h.stallAfter = 150 * time.Millisecond
	started := time.Now()
	w := serve(h, "/openai/v1/chat/completions", `{"model":"deepseek-flash","stream":true,"messages":[]}`)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("the stall was noticed after %s", elapsed)
	}
	s := f.settlements[0]
	if s.Status != "failed" || s.ErrorCode != "upstream_stalled" || s.Usage.Known || !strings.Contains(w.Body.String(), "The upstream stream ended before completion") || strings.Count(w.Body.String(), ": keep-alive") != 3 {
		t.Fatalf("settlement %+v, client received %q", s, w.Body)
	}
}

// r1Stream is the live R1 Responses stream with its response.completed event
// echoing instructions of the given size, which DeepSeek repeats from the
// request.
func r1Stream(t *testing.T, instructions int) (string, string) {
	t.Helper()
	stream := deepseekFile(t, "r2_R1_resp_stream.out")
	start := strings.Index(stream, "event: response.completed\n")
	if start < 0 {
		t.Fatal("no response.completed event")
	}
	completed := stream[start:]
	padded := strings.Replace(completed, `"instructions":null`, `"instructions":"`+strings.Repeat("echo ", instructions/5)+`"`, 1)
	return stream[:start] + padded, padded
}

// A Responses event above the 1 MiB frame limit, which DeepSeek's echo of a
// long request produces, passes to the client unchanged while the gateway
// reads its usage, and no heartbeat comment splits it even when the upstream
// pauses inside it.
func TestDeepSeekOversizedResponsesEvents(t *testing.T) {
	for _, size := range []int{3 << 19, 20 << 20} {
		stream, completed := r1Stream(t, size)
		// Pause inside the event, after more than the frame limit.
		cut := len(stream) - len(completed) + (3 << 18) + (1 << 20)
		if cut >= len(stream) {
			cut = len(stream) - 100
		}
		d := newFakeDeepSeek(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.WriteHeader(200)
			_, _ = io.WriteString(w, stream[:cut])
			w.(http.Flusher).Flush()
			time.Sleep(400 * time.Millisecond)
			_, _ = io.WriteString(w, stream[cut:])
		})
		h, f, _ := deepseekFixture(t, d)
		h.beatEvery = 100 * time.Millisecond
		w := serve(h, "/openai/v1/responses", `{"model":"deepseek-flash","input":"Reply with the single word: pong","max_output_tokens":64,"stream":true}`)
		body := w.Body.String()
		at := strings.Index(body, "event: response.completed\n")
		if w.Code != 200 || at < 0 || body[at:] != completed {
			t.Fatalf("%d bytes: HTTP %d, the client's event differs (%d of %d bytes)", size, w.Code, len(body)-max(at, 0), len(completed))
		}
		if strings.ReplaceAll(body, ": keepalive\n\n", "") != stream {
			t.Fatalf("%d bytes: the stream changed", size)
		}
		s := f.settlements[0]
		if s.Status != "completed" || !s.Usage.Known || s.Usage.InputTokens != 38 || s.Usage.OutputTokens != 14 || s.Usage.ReasoningTokens != 11 || s.ChargeMicros == 0 {
			t.Fatalf("%d bytes: settlement %+v", size, s)
		}
		if len(f.resources) != 0 {
			t.Fatal("a DeepSeek response was bound")
		}
	}
}

// Malformed data in an oversized event ends the stream as incomplete, after
// the event the client received is closed. Chat and Messages events keep the
// 1 MiB limit.
func TestDeepSeekOversizedEventFailures(t *testing.T) {
	stream, _ := r1Stream(t, 3<<19)
	broken := strings.Replace(stream, `"type":"response.completed"`, `"type":"response.completed",,`, 1)
	d := newFakeDeepSeek(t, streamDeepSeek(broken))
	h, f, _ := deepseekFixture(t, d)
	w := serve(h, "/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","stream":true}`)
	if s := f.settlements[0]; s.Status != "failed" || s.ErrorCode != "upstream_stream_incomplete" || s.Usage.Known || !strings.HasSuffix(w.Body.String(), "\"type\":\"error\"}\n\n") {
		t.Fatalf("settlement %+v", s)
	}
	big := strings.Repeat("x", 3<<19)
	for path, event := range map[string]string{
		"/openai/v1/chat/completions": "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"" + big + "\"},\"finish_reason\":null}]}\n\n",
		"/anthropic/v1/messages":      "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"" + big + "\"}}\n\n",
	} {
		d.answer(streamDeepSeek(event))
		h, f, _ := deepseekFixture(t, d)
		serve(h, path, `{"model":"deepseek-flash","max_tokens":10,"stream":true,"messages":[]}`)
		if s := f.settlements[0]; s.Status != "failed" || s.ErrorCode != "upstream_stream_incomplete" {
			t.Fatalf("%s: settlement %+v", path, s)
		}
	}
}

// countingWriter is a client that keeps nothing it receives.
type countingWriter struct {
	header http.Header
	n      int64
}

func (w *countingWriter) Header() http.Header              { return w.header }
func (w *countingWriter) WriteHeader(int)                  {}
func (w *countingWriter) Write(b []byte) (int, error)      { w.n += int64(len(b)); return len(b), nil }
func (w *countingWriter) Flush()                           {}
func (w *countingWriter) SetWriteDeadline(time.Time) error { return nil }

// An event above 64 MiB ends the stream, whose memory stays bounded meanwhile.
func TestDeepSeekEventAboveTheLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("streams 65 MiB")
	}
	d := newFakeDeepSeek(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, `event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"instructions":"`)
		chunk := strings.Repeat("e", 1<<20)
		for i := 0; i < 65; i++ {
			if _, err := io.WriteString(w, chunk); err != nil {
				return
			}
		}
		_, _ = io.WriteString(w, `"}}`+"\n\n")
	})
	h, f, _ := deepseekFixture(t, d)
	h.capture = false
	client := &countingWriter{header: http.Header{}}
	h.ServeHTTP(client, newRequest("/openai/v1/responses", `{"model":"deepseek-flash","input":"hi","stream":true}`))
	if s := f.settlements[0]; s.Status != "failed" || s.ErrorCode != "upstream_stream_incomplete" || client.n > maxPassthroughBytes+(1<<20) {
		t.Fatalf("settlement %+v after %d bytes", s, client.n)
	}
}

// The pass-through feeds the scanner exactly the event's data, from pieces
// cut anywhere in a line.
func TestSSEPassthroughFeedsTheEventData(t *testing.T) {
	var out bytes.Buffer
	pass := newSSEPassthrough(func(b []byte) error { out.Write(b); return nil })
	first, second := `data: {"type":"response.completed",`, `data: "response":{"id":"r1","status":"completed","usage":{"input_tokens":3,"output_tokens":1}}}`
	event := "event: response.completed\n" + first + "\n" + second + "\n"
	// The buffered start of the event ends inside its first data line.
	if err := pass.feedFrame([]byte("event: response.completed\n" + first[:10])); err != nil {
		t.Fatal(err)
	}
	for _, piece := range []struct {
		token   string
		partial bool
	}{{first[10:20], true}, {first[20:], false}, {second, false}, {"", false}} {
		done, err := pass.feed([]byte(piece.token), piece.partial)
		if err != nil {
			t.Fatal(err)
		}
		if done != (piece.token == "") {
			t.Fatalf("frame end %v after %q", done, piece.token)
		}
	}
	data, err := pass.finish()
	if err != nil || out.String() != event+"\n" {
		t.Fatalf("relayed %q: %v", out.String(), err)
	}
	var compact struct {
		Type     string
		Response struct {
			ID, Status string
			Usage      map[string]int
		}
	}
	if json.Unmarshal(data, &compact) != nil || compact.Type != "response.completed" || compact.Response.ID != "r1" || compact.Response.Usage["input_tokens"] != 3 {
		t.Fatalf("kept %s", data)
	}
	if _, err := newSSEPassthrough(func([]byte) error { return errors.New("gone") }).feed([]byte("data: {"), false); err == nil {
		t.Fatal("a client write failure was ignored")
	}
}
