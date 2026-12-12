package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/store"
)

func TestAccountMigrationPreview(t *testing.T) {
	e := domain.Endpoint{ID: "official", Provider: "openai", BaseURL: "https://api.openai.com"}
	sources := []source{}
	for _, id := range []string{"A", "B", "C", "D"} {
		item := source{key: domain.Credential{ID: id, EndpointID: e.ID, Secret: "synthetic-secret-" + id, QuotaGroup: "same", Enabled: id != "B"}, endpoint: e}
		if id == "A" || id == "B" {
			item.identity = domain.VerifiedIdentity("openai", "org-example", id)
		}
		sources = append(sources, item)
	}
	accounts, _, token := build(sources, "test")
	if len(accounts) != 3 || len(accounts[0].Members) != 2 || !accounts[0].Discovered || accounts[1].Discovered || accounts[2].Discovered || accounts[1].ID == accounts[2].ID {
		t.Fatal("grouped without evidence or skipped disabled member")
	}
	for _, a := range accounts {
		if a.Kind != "unknown" || a.Metered || len(a.PlanIDs) > 0 {
			t.Fatal("guessed account type or funding")
		}
	}
	sources[0].key.HeldMicros = 50
	if _, _, got := build(sources, "test"); got != token {
		t.Fatal("live spend changed preview")
	}
	sources[0].key.Secret = "rotated"
	if _, _, got := build(sources, "test"); got == token {
		t.Fatal("rotated secret retained approval")
	}
	if strings.Contains(describe(accounts), "synthetic-secret") {
		t.Fatal("exposed key")
	}
}

func TestAccountMigrationAndProofMySQL(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated MYSQL_TEST_DSN")
	}
	// No network discovery in this test. The only key uses a compatible host.
	ctx := context.Background()
	master := base64.StdEncoding.EncodeToString(make([]byte, 32))
	cfg := store.Config{SuperAdminEmail: "administrator@store.example.test"}
	db, err := store.Open(ctx, dsn, master, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if rev, err := revision(ctx, db); err != nil || rev != "" {
		t.Skip("requires an empty account directory")
	}
	if keys, err := db.ListCredentials(ctx); err != nil || len(keys) > 0 {
		t.Skip("requires empty key inventory")
	}
	host, err := db.SaveEndpoint(ctx, domain.Endpoint{Name: "Example", Provider: "openai", BaseURL: "https://example.test", AuthMode: "bearer", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Exec("DELETE FROM endpoints WHERE id=?", host.ID)
	key, err := db.SaveCredential(ctx, domain.Credential{Name: "Sample", Secret: "fictional-only", EndpointID: host.ID, RPM: 300, TPM: 1000, MaxConcurrency: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer db.DB.Exec("DELETE FROM credentials WHERE id=?", key.ID)
	defer db.DB.Exec("DELETE FROM settings WHERE id=?", store.UpstreamAccountsSettingID)
	ro, err := store.OpenMaintenance(ctx, dsn, master, cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err := ro.DB.Exec("UPDATE settings SET id=id WHERE id='routing'"); err == nil {
		t.Fatal("preview session permitted writes")
	}
	sources, err := discover(ctx, ro)
	if err != nil {
		t.Fatal(err)
	}
	_, before, token := build(sources, master)
	if err := run(ctx, ro, master, "", "", false); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, db, master, "mismatch", "", false); err == nil {
		t.Fatal("approval mismatch accepted")
	}
	if rev, err := revision(ctx, db); err != nil || rev != "" {
		t.Fatal("changed settings during preview")
	}
	if err := run(ctx, db, master, token, "", false); err != nil {
		t.Fatal(err)
	}
	rev, err := revision(ctx, ro)
	if err != nil || rev == "" {
		t.Fatal("insert missing")
	}
	if err := run(ctx, db, master, token, "", false); err != nil {
		t.Fatal(err)
	}
	if next, _ := revision(ctx, db); next != rev {
		t.Fatal("migration is not idempotent")
	}
	if err := rollback(ctx, db, strings.Repeat("0", 64)); err == nil {
		t.Fatal("removed changed directory")
	}
	if err := rollback(ctx, db, rev); err != nil {
		t.Fatal(err)
	}
	if got, err := db.ListCredentials(ctx); err != nil || !reflect.DeepEqual(before, got) {
		t.Fatal("migration changed gateway keys")
	}
	// Verify new-key flow and rollback of forged or outdated proofs.
	e := domain.Endpoint{ID: "openai-official", Provider: "openai", BaseURL: "https://api.openai.com", AuthMode: "bearer"}
	key.ID, key.EndpointID = "", e.ID
	id := domain.VerifiedIdentity("openai", "org-example", "proj-example")
	proof, err := db.SealAccountProof(key, e, id)
	if err != nil {
		t.Fatal(err)
	}
	changed := key
	changed.Secret = "different"
	if _, err := db.SaveVerifiedCredential(ctx, changed, proof); !errors.Is(err, store.ErrAccountProof) {
		t.Fatalf("credential swap: %v", err)
	}
	if _, err := db.SaveVerifiedCredential(ctx, key, proof+"!"); !errors.Is(err, store.ErrAccountProof) {
		t.Fatal("tampering succeeded")
	}
	if got, err := db.ListCredentials(ctx); err != nil || len(got) != 1 {
		t.Fatal("failed proof persisted a key")
	}
	for _, project := range []string{"proj-one", "proj-two"} {
		key.Secret = "synthetic-" + project
		proof, err = db.SealAccountProof(key, e, domain.VerifiedIdentity("openai", "org-example", project))
		if err != nil {
			t.Fatal(err)
		}
		saved, err := db.SaveVerifiedCredential(ctx, key, proof)
		if err != nil {
			t.Fatal(err)
		}
		defer db.DB.Exec("DELETE FROM credentials WHERE id=?", saved.ID)
	}
	accounts, err := db.ListUpstreamAccounts(ctx)
	if err != nil || len(accounts) != 1 || accounts[0].ID != id.AccountID || len(accounts[0].Members) != 2 || accounts[0].Members[0].ProjectRef == accounts[0].Members[1].ProjectRef {
		t.Fatal("wrong verified membership")
	}
}
