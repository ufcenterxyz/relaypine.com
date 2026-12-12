package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

var (
	ErrInvalidUpstreamPlan = errors.New("invalid upstream plan")
	ErrInvalidPlanID       = errors.New("invalid credential plan")
	planIDPattern          = regexp.MustCompile(`^plan_[0-9a-f]{32}$`)
	planAmountPattern      = regexp.MustCompile(`^(0|[1-9][0-9]{0,12})(\.[0-9]{1,6})?$`)
)

// Compare exact integer units (millionths for USD), without rounding input.
func planAmount(n json.Number, usd bool) (int64, bool) {
	if !planAmountPattern.MatchString(n.String()) {
		return 0, false
	}
	whole, fraction, decimal := strings.Cut(n.String(), ".")
	if !usd {
		v, err := n.Int64()
		return v, !decimal && err == nil && v <= 1_000_000_000_000
	}
	v, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", 6-len(fraction)), 10, 64)
	return v, err == nil && v <= 1_000_000_000_000_000
}

func validUpstreamPlan(p domain.UpstreamPlan) bool {
	if p.Name == "" || len(p.Name) > 100 || (p.Kind != "monthly" && p.Kind != "pack") {
		return false
	}
	if p.NextDate != "" {
		if date, err := time.Parse(time.DateOnly, p.NextDate); err != nil || date.Year() < 1 {
			return false
		}
	}
	switch p.Unit {
	case "requests", "tokens", "usd", "credits":
	default:
		return false
	}
	total, ok := planAmount(p.Allowance, p.Unit == "usd")
	if !ok || p.Remaining == nil {
		return ok
	}
	left, ok := planAmount(*p.Remaining, p.Unit == "usd")
	return ok && (total == 0 || left <= total)
}

func planCheckedAt(p, old domain.UpstreamPlan) string {
	if p.Remaining == nil {
		return ""
	}
	if old.Remaining != nil && old.Unit == p.Unit && old.CheckedAt != "" {
		before, _ := planAmount(*old.Remaining, p.Unit == "usd")
		after, _ := planAmount(*p.Remaining, p.Unit == "usd")
		if before == after {
			return old.CheckedAt
		}
	}
	return time.Now().UTC().Format(time.RFC3339Nano)
}

// The same settings table holds routing and other configuration. Require the
// exact generated ID and matching record before binding or updating a plan.
func loadUpstreamPlan(ctx context.Context, tx *sql.Tx, id string) (domain.UpstreamPlan, error) {
	var p domain.UpstreamPlan
	if !planIDPattern.MatchString(id) {
		return p, ErrInvalidUpstreamPlan
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT config FROM settings WHERE id=BINARY ? FOR UPDATE", id).Scan(&raw); err != nil {
		return p, dbError(err)
	}
	if json.Unmarshal(raw, &p) != nil || p.ID != id || !validUpstreamPlan(p) {
		return p, ErrInvalidUpstreamPlan
	}
	return p, nil
}

func encodeUpstreamPlan(p domain.UpstreamPlan) ([]byte, error) {
	// Store decimal text in MySQL JSON to prevent DOUBLE coercion. json.Number
	// reads this text back and emits JSON numbers on the public wire.
	return json.Marshal(struct {
		domain.UpstreamPlan
		Allowance json.Number  `json:"allowance,string"`
		Remaining *json.Number `json:"remaining,omitempty,string"`
	}{p, p.Allowance, p.Remaining})
}

func (s *Store) SaveUpstreamPlan(ctx context.Context, p domain.UpstreamPlan) (domain.UpstreamPlan, error) {
	p.Name = strings.TrimSpace(p.Name)
	if !validUpstreamPlan(p) {
		return p, ErrInvalidUpstreamPlan
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	var old domain.UpstreamPlan
	create := p.ID == ""
	if create {
		p.ID = newID("plan_")
	} else if old, err = loadUpstreamPlan(ctx, tx, p.ID); err != nil {
		return p, err
	}
	p.CheckedAt = planCheckedAt(p, old)
	raw, err := encodeUpstreamPlan(p)
	if err != nil {
		return p, err
	}
	if create {
		_, err = tx.ExecContext(ctx, "INSERT INTO settings(id,config) VALUES(?,?)", p.ID, raw)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE settings SET config=? WHERE id=BINARY ?", raw, p.ID)
	}
	if err != nil {
		return p, dbError(err)
	}
	return p, tx.Commit()
}

func (s *Store) listUpstreamPlans(ctx context.Context) ([]domain.UpstreamPlan, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT id,config FROM settings WHERE LEFT(BINARY id,5)='plan_' ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.UpstreamPlan{}
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var p domain.UpstreamPlan
		if planIDPattern.MatchString(id) && json.Unmarshal(raw, &p) == nil && p.ID == id && validUpstreamPlan(p) {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}
