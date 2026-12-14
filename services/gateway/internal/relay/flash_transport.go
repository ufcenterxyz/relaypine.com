package relay

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const bailianFirstMessageTimeout = 45 * time.Second

var errBailianFirst = errors.New("Bailian did not start the message")

func (p plan) flashMessages() bool {
	return p.provider == domain.VendorAnthropic && p.model.IsDeepSeekFlash() &&
		(p.path == "/v1/messages" || p.path == countPath)
}

// Share direct connections only. Pools have immutable timeouts, contain no
// authorization and are split by supplier. Official streams have a separate
// header policy. net/http further partitions by scheme and workspace host.
type flashPool struct {
	mu         sync.Mutex
	transports [2][2]*http.Transport
}

func (h *Handler) attemptTransport(p plan, c candidate) (*http.Transport, bool, error) {
	pool := p.flashMessages() && c.proxyURL == "" && (c.deepseek || c.endpoint.Provider == domain.VendorBailian)
	var cached **http.Transport
	if pool {
		i, j := 0, 0
		if c.endpoint.Provider == domain.VendorBailian {
			i = 1 // count_tokens can warm the next message's connection
		} else if p.stream {
			j = 1
		}
		h.flashConnections.mu.Lock()
		defer h.flashConnections.mu.Unlock()
		cached = &h.flashConnections.transports[i][j]
		if *cached != nil {
			return *cached, true, nil
		}
	}
	tr, err := transport(c.proxyURL, h.allowPrivate)
	if err != nil {
		return nil, false, err
	}
	if h.replyTimeout > 0 {
		tr.ResponseHeaderTimeout = h.replyTimeout
	}
	if p.stream && c.endpoint.Provider != domain.VendorBailian {
		tr.ResponseHeaderTimeout = 0
	}
	if pool {
		tr.IdleConnTimeout = 90 * time.Second
		tr.MaxIdleConnsPerHost = 4
		if c.endpoint.Provider == domain.VendorBailian {
			dial := tr.DialContext
			tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				return dial(ctx, network, address)
			}
			tr.TLSHandshakeTimeout = 8 * time.Second
		}
		*cached = tr
	}
	return tr, pool, nil
}

// Offsets are relative to one attempt. No URL, credential, prompt, headers,
// client identifier, error text or response content is included.
type flashTiming struct {
	mu                                               sync.Mutex
	start                                            time.Time
	connection, written, headers, message, firstByte time.Duration
	reused                                           bool
	first                                            *time.Timer
	wait                                             time.Duration
	stopped                                          bool
}

func (t *flashTiming) trace(trace *httptrace.ClientTrace) {
	trace.GotFirstResponseByte = func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.firstByte = time.Since(t.start)
	}
	trace.GotConn = func(info httptrace.GotConnInfo) {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.connection, t.reused = time.Since(t.start), info.Reused
	}
	previous := trace.WroteRequest
	trace.WroteRequest = func(info httptrace.WroteRequestInfo) {
		previous(info)
		if info.Err != nil {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		t.written = time.Since(t.start)
		if t.first != nil && !t.stopped {
			t.first.Reset(t.wait)
		}
	}
}

// Allow a slow upload its own bounded time. After the last request byte the
// first real message has a fixed deadline. An HTTP 200, gateway heartbeat,
// SSE ping or comment cannot extend it.
func (t *flashTiming) arm(cancel context.CancelCauseFunc, wait time.Duration, size int) {
	t.wait = wait
	t.first = time.AfterFunc(wait+time.Duration(size/(64<<10))*time.Second, func() {
		cancel(errBailianFirst)
	})
}

func (t *flashTiming) receivedHeaders() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.headers = time.Since(t.start)
}

func (t *flashTiming) stopFirst(message bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stopped {
		return
	}
	t.stopped = true
	if t.first != nil {
		t.first.Stop()
	}
	if message {
		t.message = time.Since(t.start)
	}
}

func (t *flashTiming) finish(p plan, c candidate, settlement *domain.Settlement) {
	t.stopFirst(false)
	total := time.Since(t.start)
	if total < 3*time.Second && settlement.Status == "completed" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	slog.Info("Flash upstream timing", "request_id", p.requestID, "provider", c.endpoint.Provider,
		"status", settlement.Status, "code", settlement.ErrorCode, "stream", p.stream, "count", p.count,
		"reused", t.reused, "connected_ms", t.connection.Milliseconds(), "written_ms", t.written.Milliseconds(),
		"first_byte_ms", t.firstByte.Milliseconds(), "headers_ms", t.headers.Milliseconds(), "message_start_ms", t.message.Milliseconds(), "attempt_ms", total.Milliseconds())
}
