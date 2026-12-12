package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
)

func TestUpstreamAccountProofAndRotation(t *testing.T) {
	e := domain.Endpoint{ID: "custom", Provider: "openai", BaseURL: "https://custom.example.test/v1"}
	if e.UpstreamAccountVendor() != "custom:custom" {
		t.Fatal("compatible endpoint treated as official")
	}
	e = domain.Endpoint{ID: "official", Provider: "openai", BaseURL: "https://api.openai.com/v1"}
	c := domain.Credential{ID: "credential", EndpointID: e.ID, Secret: "fixture-secret"}
	id := domain.VerifiedIdentity("openai", "first", "project")
	first := id.NewAccount(true)
	second := domain.VerifiedIdentity("openai", "second", "").NewAccount(true)
	manual := domain.IndependentIdentity("openai", c.ID).NewAccount(false)
	state := upstreamAccountState{Accounts: []domain.UpstreamAccount{first, second, manual}, Bindings: map[string]upstreamAccountBinding{}}
	if err := state.bind(c, e, first.ID, first.ID, id.ProjectRef); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state)
	if err != nil || strings.Contains(string(raw), c.Secret) {
		t.Fatal("credential exposed in settings")
	}
	restored, err := decodeUpstreamAccounts(raw)
	if err != nil {
		t.Fatal(err)
	}
	visible := func(c domain.Credential, e domain.Endpoint) []domain.UpstreamAccount {
		return restored.visible([]domain.Credential{c}, []domain.Endpoint{e})
	}
	c.Name, c.RPM = "edited", 30
	view := visible(c, e)
	if len(view[0].Members) != 1 || view[0].Members[0].ProjectRef != id.ProjectRef {
		t.Fatal("metadata edit lost project")
	}
	wire, _ := json.Marshal(view)
	if strings.Contains(string(wire), restored.Bindings[c.ID].Stamp) || strings.Contains(string(wire), "stamp") {
		t.Fatal("private stamp exposed")
	}
	for _, target := range []string{"", manual.ID} {
		if err := restored.bind(c, e, target, "", ""); err != nil {
			t.Fatal(err)
		}
		if err := restored.bind(c, e, second.ID, "", ""); !errors.Is(err, ErrAccountOrganizationConflict) {
			t.Fatalf("lost verified organization after link to %q", target)
		}
	}
	changed := e
	changed.BaseURL = "https://api.openai.com/"
	if len(visible(c, changed)[2].Members) != 0 {
		t.Fatal("endpoint change retained stale membership")
	}
	c.Secret = "replacement-fixture"
	if len(visible(c, e)[2].Members) != 0 {
		t.Fatal("secret rotation retained stale membership")
	}
	if err := restored.bind(c, e, second.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if m := visible(c, e)[1].Members; len(m) != 1 || m[0].ProjectRef != "" {
		t.Fatal("new credential inherited old project")
	}
}
