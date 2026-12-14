package relay

import (
	"context"
	"time"

	"relaypine.com/gateway/internal/domain"
)

// Share a single sequence for ordinary Flash Messages and token counts. No
// session or credential is part of this counter. The limiter still separately
// enforces every capacity constraint, even if the counter is unavailable.
const flashTurnKey = "relay:round-robin:anthropic:deepseek-flash"

func (l *redisLimiter) flashTurn(ctx context.Context) (int64, error) {
	if l.client == nil {
		return 0, errCapacity
	}
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	return l.client.Incr(ctx, flashTurnKey).Result()
}

func (h *Handler) nextFlashTurn(ctx context.Context) uint64 {
	if counter, ok := h.limiter.(interface {
		flashTurn(context.Context) (int64, error)
	}); ok {
		if turn, err := counter.flashTurn(ctx); err == nil && turn > 0 {
			h.flashRotation.Store(uint64(turn))
			return uint64(turn)
		}
	}
	return h.flashRotation.Add(1)
}

// candidates are already sorted by the configured strategy, then priority.
// Give each available primary supplier one turn regardless of its key count,
// rates or balance. Move only its first eligible key to the front, preserving
// the normal ranking for any subsequent safe attempts.
func (h *Handler) rotateFlash(ctx context.Context, p plan, routes []candidate, cost int64) {
	if p.pin != nil || !p.flashMessages() || len(routes) < 2 {
		return
	}
	bj, ds := -1, -1
	for i, c := range routes {
		if c.backup || c.endpoint.IsBackup() || c.score >= 1 || (c.credential.BudgetMicros > 0 && c.balance < cost) {
			continue
		}
		switch c.endpoint.Provider {
		case domain.VendorBailian:
			if bj < 0 {
				bj = i
			}
		case domain.VendorDeepSeek:
			if ds < 0 {
				ds = i
			}
		}
		if bj >= 0 && ds >= 0 {
			break
		}
	}
	if bj < 0 || ds < 0 {
		return
	}
	i := bj
	if h.nextFlashTurn(ctx)%2 == 0 {
		i = ds
	}
	if i > 0 {
		selected := routes[i]
		copy(routes[1:i+1], routes[:i])
		routes[0] = selected
	}
}
