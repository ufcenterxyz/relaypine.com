// Command upstream-accounts performs a one-time, insert-only migration.
// It never starts the gateway or initializes a database schema. By default
// the MySQL session is read-only. Only opaque references appear on stdout.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/relay"
	"relaypine.com/gateway/internal/store"
)

type source struct {
	key      domain.Credential
	endpoint domain.Endpoint
	identity domain.UpstreamIdentity
}

func ref(id string) string {
	digest := sha256.Sum256([]byte(id))
	return hex.EncodeToString(digest[:4])
}

func discover(ctx context.Context, db *store.Store) ([]source, error) {
	endpoints, err := db.ListEndpoints(ctx)
	if err != nil {
		return nil, errors.New("cannot read endpoints")
	}
	hosts := map[string]domain.Endpoint{}
	for _, e := range endpoints {
		hosts[e.ID] = e
	}
	keys, err := db.ListCredentials(ctx)
	if err != nil || len(keys) == 0 {
		return nil, errors.New("cannot load nonempty credential inventory")
	}
	var sources []source
	for _, key := range keys {
		e, ok := hosts[key.EndpointID]
		if !ok || key.Secret == "" || key.PlanID != "" || (key.BillingSource != "" && key.BillingSource != "unclassified") {
			return nil, fmt.Errorf("missing source or pre-existing key funding for %s, review before migration", ref(key.ID))
		}
		item := source{key: key, endpoint: e}
		switch e.OfficialVendor() {
		case domain.VendorOpenAI, domain.VendorAnthropic:
			proxy := ""
			if key.ProxyID != "" {
				proxies, err := db.ListProxies(ctx)
				if err == nil {
					for _, p := range proxies {
						if p.ID == key.ProxyID && p.Enabled {
							proxy = p.URL
							break
						}
					}
				}
				if proxy == "" {
					return nil, fmt.Errorf("configured proxy unavailable for %s", ref(key.ID))
				}
			}
			item.identity, err = relay.DiscoverUpstreamIdentity(ctx, e, key, proxy)
			if err != nil {
				return nil, fmt.Errorf("metadata unavailable for %s, no changes made", ref(key.ID))
			}
		}
		sources = append(sources, item)
	}
	return sources, nil
}

func build(sources []source, signingKey string) ([]domain.UpstreamAccount, []domain.Credential, string) {
	accounts := []domain.UpstreamAccount{}
	var keys []domain.Credential
	positions := map[string]int{}
	mac := hmac.New(sha256.New, []byte(signingKey))
	enc := json.NewEncoder(mac)
	_ = enc.Encode(store.UpstreamAccountsSettingID)
	for _, s := range sources {
		key, id := s.key, s.identity
		verified := id.AccountID != ""
		if !verified {
			id = domain.IndependentIdentity(s.endpoint.UpstreamAccountVendor(), key.ID)
		}
		index, ok := positions[id.AccountID]
		if !ok {
			index = len(accounts)
			positions[id.AccountID] = index
			accounts = append(accounts, id.NewAccount(verified))
		}
		accounts[index].Members = append(accounts[index].Members, domain.UpstreamAccountMember{CredentialID: key.ID, ProjectRef: id.ProjectRef})
		keys = append(keys, key)
		// Bind approval to the actual secret, configuration and evidence. Live
		// request counters are intentionally excluded so traffic may continue.
		key.HeldMicros, key.SpentMicros = 0, 0
		_ = enc.Encode(key)
		_ = enc.Encode(key.Secret)
		_ = enc.Encode(s.endpoint)
	}
	_ = enc.Encode(accounts)
	return accounts, keys, hex.EncodeToString(mac.Sum(nil))
}

func describe(accounts []domain.UpstreamAccount) string {
	n := 0
	var groups []string
	for _, a := range accounts {
		vendor := a.Vendor
		if strings.HasPrefix(vendor, "custom:") {
			vendor = "custom"
		}
		var keys []string
		for _, m := range a.Members {
			keys = append(keys, ref(m.CredentialID))
			n++
		}
		sort.Strings(keys)
		groups = append(groups, fmt.Sprintf("%s verified=%t members=%s", vendor, a.Discovered, strings.Join(keys, ",")))
	}
	sort.Strings(groups)
	return fmt.Sprintf("accounts=%d keys=%d\n%s", len(accounts), n, strings.Join(groups, "\n"))
}

func viewDigest(accounts []domain.UpstreamAccount) string {
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	for i := range accounts {
		members := accounts[i].Members
		sort.Slice(members, func(i, j int) bool { return members[i].CredentialID < members[j].CredentialID })
	}
	raw, _ := json.Marshal(accounts)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func revision(ctx context.Context, db *store.Store) (string, error) {
	var digest string
	err := db.DB.QueryRowContext(ctx, "SELECT SHA2(CAST(config AS CHAR),256) FROM settings WHERE id=BINARY ?", store.UpstreamAccountsSettingID).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", errors.New("cannot verify settings revision")
	}
	return digest, nil
}

// A rollback refuses to remove an account directory changed since insertion.
func rollback(ctx context.Context, db *store.Store, digest string) error {
	result, err := db.DB.ExecContext(ctx, "DELETE FROM settings WHERE id=BINARY ? AND SHA2(CAST(config AS CHAR),256)=BINARY ?", store.UpstreamAccountsSettingID, digest)
	if err != nil {
		return errors.New("rollback failed")
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return errors.New("rollback refused, account revision changed or absent")
	}
	fmt.Println("removed unchanged account directory")
	return nil
}

func run(ctx context.Context, db *store.Store, secret, apply, undo string, status bool) error {
	if undo != "" {
		return rollback(ctx, db, undo)
	}
	current, err := revision(ctx, db)
	if err != nil {
		return err
	}
	if current != "" || status {
		if current == "" {
			fmt.Println("account directory absent")
			return nil
		}
		accounts, err := db.ListUpstreamAccounts(ctx)
		if err != nil {
			return errors.New("cannot read account directory")
		}
		fmt.Printf("existing directory, no changes\n%s\nview=%s\nrevision=%s\n", describe(accounts), viewDigest(accounts), current)
		return nil
	}
	sources, err := discover(ctx, db)
	if err != nil {
		return err
	}
	accounts, keys, token := build(sources, secret)
	expected := viewDigest(accounts)
	fmt.Printf("%s\nview=%s\n", describe(accounts), expected)
	if apply == "" {
		fmt.Printf("read-only preview\napproval=%s\n", token)
		return nil
	}
	if !hmac.Equal([]byte(token), []byte(apply)) {
		return errors.New("preview mismatch, no changes made")
	}
	hosts := make([]domain.Endpoint, len(sources))
	for i, item := range sources {
		hosts[i] = item.endpoint
	}
	if err := db.InsertUpstreamAccounts(ctx, accounts, keys, hosts...); err != nil {
		return errors.New("insert failed, inspect status before retrying")
	}
	saved, err := revision(ctx, db)
	if err != nil || saved == "" {
		return errors.New("insert committed, revision check failed")
	}
	fmt.Printf("insert committed\nrevision=%s\n", saved)
	after, err := db.ListUpstreamAccounts(ctx)
	if err != nil || viewDigest(after) != expected {
		return errors.New("read-back mismatch, review inserted revision")
	}
	fmt.Println("read-back verified")
	return nil
}

func execute() error {
	apply := flag.String("apply", "", "exact approval digest of a read-only preview")
	undo := flag.String("rollback", "", "exact unchanged revision printed by the original insert")
	status := flag.Bool("status", false, "read existing groups without calling providers")
	flag.Parse()
	if flag.NArg() != 0 || (*status && (*apply != "" || *undo != "")) || (*apply != "" && *undo != "") {
		return errors.New("choose preview, status, apply or rollback")
	}
	for _, v := range []string{*apply, *undo} {
		if v != "" {
			if b, err := hex.DecodeString(v); err != nil || len(b) != sha256.Size {
				return errors.New("invalid digest")
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	secret := os.Getenv("MASTER_KEY")
	if secret == "" || os.Getenv("MYSQL_DSN") == "" {
		return errors.New("gateway environment required")
	}
	db, err := store.OpenMaintenance(ctx, os.Getenv("MYSQL_DSN"), secret, store.Config{SuperAdminEmail: os.Getenv("SUPERADMIN_EMAIL")}, *apply == "" && *undo == "")
	if err != nil {
		return errors.New("unable to connect to gateway database")
	}
	defer db.Close()
	return run(ctx, db, secret, *apply, *undo, *status)
}
func main() {
	if err := execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
