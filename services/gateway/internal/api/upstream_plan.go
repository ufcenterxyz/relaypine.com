package api

import (
	"bytes"
	"encoding/json"
	"net/http"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/store"
)

// Decode exact field names and distinguish omitted amounts from null, quoted
// numbers and zero. read already checks the size and single JSON document.
func readUpstreamPlan(r *http.Request) (domain.UpstreamPlan, error) {
	var p domain.UpstreamPlan
	var raw json.RawMessage
	if err := read(r, &raw); err != nil {
		return p, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if start, _ := d.Token(); start != json.Delim('{') {
		return p, store.ErrInvalidUpstreamPlan
	}
	fields := map[string]*string{"id": &p.ID, "name": &p.Name, "kind": &p.Kind, "unit": &p.Unit, "next_date": &p.NextDate, "checked_at": &p.CheckedAt}
	seenArchived := false
	for d.More() {
		key, _ := d.Token()
		value, _ := d.Token()
		switch key {
		case "archived":
			flag, ok := value.(bool)
			if !ok || seenArchived {
				return p, store.ErrInvalidUpstreamPlan
			}
			seenArchived = true
			p.Archived = flag
		case "allowance", "remaining":
			n, ok := value.(json.Number)
			if !ok || (key == "allowance" && p.Allowance != "") || (key == "remaining" && p.Remaining != nil) {
				return p, store.ErrInvalidUpstreamPlan
			}
			if key == "allowance" {
				p.Allowance = n
			} else {
				p.Remaining = &n
			}
		default:
			field := fields[key.(string)]
			v, ok := value.(string)
			if field == nil || !ok {
				return p, store.ErrInvalidUpstreamPlan
			}
			*field = v
			delete(fields, key.(string))
		}
	}
	return p, nil
}
