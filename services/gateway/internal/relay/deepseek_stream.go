package relay

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// A DeepSeek stream is read in lines of at most deepseekLineChunk bytes. An
// event of a Responses stream may be far larger than maxFrameBytes, because
// its response object echoes the request's instructions and tools: such an
// event passes to the client in pieces as it is read, while a scanner keeps
// the few values that settle the request, each at most deepseekScanValueBytes.
// An event above maxPassthroughBytes ends the stream.
const (
	deepseekLineChunk      = 64 << 10
	deepseekScanValueBytes = 64 << 10
	maxPassthroughBytes    = 64 << 20
)

// deepseekScanPaths are the values of a Responses event that settle a
// request.
var deepseekScanPaths = []string{"type", "error", "usage", "response.id", "response.status", "response.usage", "response.error"}

// errDeepSeekQueued stops a stream whose first event is DeepSeek's frame for a
// request it could not start, before anything reached the client.
var errDeepSeekQueued = errors.New("DeepSeek could not start the request")

// ssePassthrough relays one oversized event to the client as it is read and
// scans its data for the values that settle the request.
type ssePassthrough struct {
	write     func([]byte) error
	scan      *sseUsageScanner
	lineStart bool
	data      bool
	dataLines int
	size      int
}

func newSSEPassthrough(write func([]byte) error) *ssePassthrough {
	return &ssePassthrough{write: write, scan: newSSEUsageScanner(deepseekScanPaths, deepseekScanValueBytes), lineStart: true}
}

// feed relays one token of the event (sseSplitLines) and reports whether it
// was the blank line that ends the event.
func (f *ssePassthrough) feed(token []byte, partial bool) (bool, error) {
	if f.lineStart && !partial && len(token) == 0 {
		return true, f.write([]byte("\n"))
	}
	if f.size += len(token) + 1; f.size > maxPassthroughBytes {
		return false, errors.New("SSE frame exceeds limit")
	}
	scanned := token
	if f.lineStart {
		var rest []byte
		rest, f.data = bytes.CutPrefix(token, []byte("data:"))
		if f.data {
			if f.dataLines++; f.dataLines > 1 {
				// Data lines of one event join with a newline.
				if _, err := f.scan.Write([]byte("\n")); err != nil {
					return false, err
				}
			}
			scanned = bytes.TrimPrefix(rest, []byte(" "))
		}
	}
	if f.data {
		if _, err := f.scan.Write(scanned); err != nil {
			return false, err
		}
	}
	if err := f.write(token); err != nil {
		return false, err
	}
	if !partial {
		if err := f.write([]byte("\n")); err != nil {
			return false, err
		}
	}
	f.lineStart = !partial
	return false, nil
}

// feedFrame relays the lines of an event read before it outgrew the frame
// buffer; a last line without its newline continues in the next token.
func (f *ssePassthrough) feedFrame(frame []byte) error {
	for len(frame) > 0 {
		line, rest, complete := bytes.Cut(frame, []byte("\n"))
		if _, err := f.feed(line, !complete); err != nil {
			return err
		}
		frame = rest
	}
	return nil
}

// finish returns the compact event that settles the request, or nil for an
// event without data.
func (f *ssePassthrough) finish() ([]byte, error) {
	if f.dataLines == 0 {
		return nil, nil
	}
	kept, err := f.scan.Finish()
	if err != nil {
		return nil, err
	}
	return sseCompact(kept), nil
}

// deepseekStream relays a stream from a DeepSeek route and settles it.
// Besides what every stream does, it:
//   - relays DeepSeek's keep-alive comments;
//   - settles a Chat or Messages stream that delivered its final usage as
//     completed even when the upstream closes without the terminal event,
//     which it then writes to the client;
//   - settles at its usage, uncharged, a stream DeepSeek failed after
//     reporting usage, or whose Chat finish reason says DeepSeek interrupted
//     it;
//   - on the Anthropic format, sends DeepSeek's unnamed error frame as an
//     error event, or answers 503 when nothing reached the client yet;
//   - passes Responses events above maxFrameBytes through in pieces;
//   - binds no response, since DeepSeek keeps none;
//   - tells the gateway's deadline and a stalled upstream from a client that
//     left.
func (h *Handler) deepseekStream(w http.ResponseWriter, r *http.Request, response *http.Response, body io.Reader, p plan, s *domain.Settlement, stall *stallWatch) {
	responses := strings.HasSuffix(p.path, "/responses")
	anthropic := p.provider == "anthropic"
	var partial bool
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, deepseekLineChunk), deepseekLineChunk)
	scanner.Split(sseSplitLines(deepseekLineChunk, &partial))
	tracker := streamTracker{deepseek: true}
	frame := []byte{}
	lineStart := true
	committed, clientFailed := false, false
	// dataEvents counts the events with data; queued marks DeepSeek's frame
	// for a request it could not start in time, as the first of them: an
	// error object without type, usage or event line. Any other error
	// event is the stream's own failure.
	dataEvents, queued := 0, false
	commit := func() {
		if committed {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		w.WriteHeader(response.StatusCode)
		committed = true
	}
	write := func(b []byte) error {
		commit()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := w.Write(b); err != nil {
			clientFailed = true
			return err
		}
		return nil
	}
	flush := func() error {
		if err := http.NewResponseController(w).Flush(); err != nil {
			clientFailed = true
			return err
		}
		return nil
	}
	// inspect follows one event's data.
	inspect := func(data []byte, named bool) ([]byte, error) {
		first := dataEvents == 0
		dataEvents++
		obj := object(data)
		unnamed := !named && unnamedDeepSeekError(obj)
		if anthropic && unnamed {
			tracker.failed = true
			queued = queued || first
			if !committed {
				return nil, errDeepSeekQueued
			}
			// Clients of the Anthropic format raise on an error event.
			return deepseekErrorEvent(obj), nil
		}
		if _, err := tracker.inspect(data, p); err != nil {
			return nil, err
		}
		if first && unnamed && !tracker.finalFailedUsage {
			queued = true
		}
		return nil, nil
	}
	process := func() error {
		if len(frame) == 0 {
			return nil
		}
		parts, named := [][]byte{}, false
		for _, line := range bytes.Split(frame, []byte("\n")) {
			named = named || bytes.HasPrefix(line, []byte("event:"))
			if bytes.HasPrefix(line, []byte("data:")) {
				data := bytes.TrimPrefix(line, []byte("data:"))
				parts = append(parts, bytes.TrimPrefix(data, []byte(" ")))
			}
		}
		out := append(frame, '\n')
		if len(parts) > 0 {
			rewritten, err := inspect(bytes.Join(parts, []byte("\n")), named)
			if err != nil {
				return err
			}
			if rewritten != nil {
				out = rewritten
			}
		}
		if err := write(out); err != nil {
			return err
		}
		frame = frame[:0]
		return flush()
	}
	var pass *ssePassthrough
	beat := heartbeatOf(w)
	// endPass settles the event that passed through. At the end of the
	// upstream's stream, it first ends the event for the client, which a blank
	// line dispatches.
	endPass := func(eof bool) error {
		var err error
		if eof {
			end := []byte("\n")
			if !pass.lineStart {
				end = []byte("\n\n")
			}
			err = write(end)
		}
		data, scanErr := pass.finish()
		pass = nil
		if beat != nil {
			beat.release()
		}
		if err == nil {
			err = scanErr
		}
		if err == nil && data != nil {
			_, err = inspect(data, true)
		}
		if err == nil {
			err = flush()
		}
		return err
	}
	var streamErr error
	for scanner.Scan() {
		token := scanner.Bytes()
		if pass != nil {
			done, err := pass.feed(token, partial)
			if err == nil && done {
				err = endPass(false)
			} else if err == nil {
				err = flush()
			}
			if streamErr = err; err != nil || done && (tracker.completed || tracker.failed) {
				break
			}
			lineStart = done
			continue
		}
		if lineStart && !partial && len(token) == 0 {
			if streamErr = process(); streamErr != nil || tracker.completed || tracker.failed {
				break
			}
			continue
		}
		if len(frame)+len(token)+1 > maxFrameBytes {
			if !responses {
				streamErr = errors.New("SSE frame exceeds limit")
				break
			}
			// Comments must not split the event the client is receiving.
			if beat != nil {
				beat.hold()
			}
			pass = newSSEPassthrough(write)
			streamErr = pass.feedFrame(frame)
			frame = frame[:0]
			if streamErr == nil {
				_, streamErr = pass.feed(token, partial)
			}
			if streamErr == nil {
				streamErr = flush()
			}
			if streamErr != nil {
				break
			}
			lineStart = !partial
			continue
		}
		frame = append(frame, token...)
		if !partial {
			frame = append(frame, '\n')
		}
		lineStart = !partial
	}
	if streamErr == nil {
		streamErr = scanner.Err()
	}
	if pass != nil && streamErr == nil {
		// The upstream ended inside a passed-through event.
		streamErr = endPass(true)
	}
	// midEvent: the client received part of an event that never ended.
	midEvent := pass != nil
	if streamErr == nil && len(frame) > 0 && !tracker.completed && !tracker.failed {
		streamErr = process()
	}
	if beat != nil {
		beat.release()
	}
	if tracker.disagree {
		slog.Warn("DeepSeek usage fields disagree", "request_id", p.requestID)
	}
	ctxErr := r.Context().Err()
	deadline := errors.Is(ctxErr, context.DeadlineExceeded)
	connected := !clientFailed && (ctxErr == nil || deadline)
	final := tracker.completed || tracker.usageFinal
	terminate := func() {
		if committed && connected && !tracker.completed {
			// The final usage arrived; only DeepSeek's terminal event is missing.
			if write(deepseekTerminator(p.provider)) == nil {
				_ = flush()
			}
		}
	}
	s.Usage = domain.Usage{}
	switch {
	case final && tracker.interrupted:
		// DeepSeek cut the generation short: never charged, cost recorded.
		s.Status, s.ErrorCode = "failed", "upstream_interrupted"
		s.Usage = tracker.usage
		terminate()
	case final && !tracker.failed && (connected || tracker.completed && streamErr == nil):
		s.Status = "completed"
		s.Usage = tracker.usage
		terminate()
	case tracker.failed:
		// The client received DeepSeek's error event. Usage it reported, or
		// final usage that preceded it, is the upstream cost.
		s.Status, s.ErrorCode = "failed", "upstream_stream_error"
		if queued {
			s.ErrorCode = "upstream_queue_timeout"
		}
		if tracker.finalFailedUsage || tracker.usageFinal {
			s.Usage = tracker.usage
		}
		if errors.Is(streamErr, errDeepSeekQueued) {
			fail(w, 503, "upstream_overloaded", deepseekOverloadedMessage)
		}
	case !connected:
		// The client left. Usage that was final when it did is charged, as for
		// any cancellation after final usage.
		s.Status, s.ErrorCode = "canceled", "client_disconnected"
		if final {
			s.Usage = tracker.usage
		}
	default:
		s.Status, s.ErrorCode = "failed", "upstream_stream_incomplete"
		message := "The upstream stream ended before completion"
		switch {
		case deadline:
			s.ErrorCode, message = "gateway_deadline", deepseekDeadlineMessage
		case stall.fired():
			s.ErrorCode = "upstream_stalled"
		case streamErr == nil && dataEvents == 0:
			// Only keep-alive comments: DeepSeek never started the request.
			s.ErrorCode = "upstream_queue_timeout"
		}
		switch {
		case !committed && deadline:
			// As for a reply that is not streamed.
			fail(w, 503, "upstream_timeout", message)
		case !committed:
			fail(w, 502, "upstream_error", "Upstream stream could not be read")
		case connected:
			if midEvent {
				// End the event the client was receiving before the error.
				_ = write([]byte("\n\n"))
			}
			streamErrorMessage(w, p.provider, message)
			_ = flush()
		}
	}
	if s.Usage.Known {
		if p.imageTool != nil {
			s.Usage.ImageTextTokens, s.Usage.ImageInputTokens, s.Usage.ImageOutputTokens = tracker.toolText, tracker.toolImage, tracker.toolOutput
		}
		if p.webSearch != nil {
			s.Usage.WebSearchCalls = tracker.searches.billed()
		}
	}
	h.price(s, p)
}
