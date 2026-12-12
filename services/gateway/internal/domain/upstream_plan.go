package domain

import "encoding/json"

// UpstreamPlan is an operator's manual record of a vendor plan. It never
// participates in routing, billing, budgeting or credential availability.
type UpstreamPlan struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	NextDate  string       `json:"next_date"`
	Unit      string       `json:"unit"`
	Allowance json.Number  `json:"allowance"`
	Remaining *json.Number `json:"remaining,omitempty"`
	CheckedAt string       `json:"checked_at,omitempty"`
	Archived  bool         `json:"archived,omitempty"`
}
