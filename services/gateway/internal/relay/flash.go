package relay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const (
	flashBodyLimit   = 8 << 20
	maxLargeRequests = 3
	flashAffinityTTL = 2 * time.Hour
)

var errLargeBusy = errors.New("large image requests are at capacity, retry shortly")

func (c contentPolicy) bodyLimit() int {
	if c.large && c.deepseek {
		return flashBodyLimit
	}
	return maxRequestBytes
}

// Bound the number of concurrent large bodies, including normalization, retries
// and encrypted inspection. Only validated image bytes get the extra allowance.
func (h *Handler) readFlashImages(r *http.Request, p *plan, models []domain.Model, first []byte) ([]byte, error) {
	allowedFlash := false
	if p.provider == "anthropic" && allowed(p.key.Models, domain.FlashID) {
		for _, m := range models {
			if m.Enabled && m.IsDeepSeekFlash() && m.AcceptsImages() && m.Serves(p.provider) {
				allowedFlash = true
				break
			}
		}
	}
	if !allowedFlash {
		return nil, errors.New("request body exceeds 2 MiB")
	}
	if r.ContentLength > flashBodyLimit {
		return nil, errors.New("request body exceeds 8 MiB")
	}
	if h.largeRequests.Add(1) > maxLargeRequests {
		h.largeRequests.Add(-1)
		return nil, errLargeBusy
	}
	p.large = true
	buf := make([]byte, flashBodyLimit+1)
	copy(buf, first)
	n, err := io.ReadFull(r.Body, buf[len(first):])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, errors.New("unable to read request")
	}
	if len(first)+n > flashBodyLimit {
		return nil, errors.New("request body exceeds 8 MiB")
	}
	return buf[:len(first)+n], nil
}

// Only opaque, scoped digests enter Redis. Count and generation share a pin.
// Claude Code has used both JSON and a legacy delimited metadata.user_id.
func flashSession(key []byte, access domain.AccessKey, header http.Header, user string) string {
	if len(key) == 0 || access.ID == "" {
		return ""
	}
	session := strings.TrimSpace(header.Get("X-Claude-Code-Session-Id"))
	if session == "" {
		var meta struct {
			Session string `json:"session_id"`
		}
		if json.Unmarshal([]byte(user), &meta) == nil {
			session = strings.TrimSpace(meta.Session)
		} else if _, suffix, ok := strings.Cut(user, "_session_"); ok {
			session = strings.TrimSpace(suffix)
		}
	}
	mac := hmac.New(sha256.New, key)
	_ = json.NewEncoder(mac).Encode([]string{"flash-sticky-v1", access.TenantID, access.ProjectID, access.ID, domain.FlashID, session})
	return "relay:flash:" + hex.EncodeToString(mac.Sum(nil))
}

func flashRoute(c candidate) string {
	return redisKey(c.endpoint.ID + "\x00" + c.credential.ID)
}

// This is a preference only. The limiter, budget reservation and reroute still
// run on every attempt. An admitted replacement takes over the sliding TTL.
func (h *Handler) preferredFlash(ctx context.Context, key string) string {
	if key == "" || h.affinity == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	value, _ := h.affinity.Get(ctx, key).Result()
	return value
}

func (h *Handler) rememberFlash(ctx context.Context, key string, c candidate) {
	if key == "" || h.affinity == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	_ = h.affinity.Set(ctx, key, flashRoute(c), flashAffinityTTL).Err()
}
