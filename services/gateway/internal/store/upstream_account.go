package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"relaypine.com/gateway/internal/domain"
)

const UpstreamAccountsSettingID = "upstream_accounts_v1"

var (
	ErrInvalidUpstreamAccount      = errors.New("invalid upstream account")
	ErrInvalidAccountPlan          = errors.New("invalid upstream account plan")
	ErrAccountPlanConflict         = errors.New("plan belongs to another upstream account")
	ErrAccountVendorMismatch       = errors.New("upstream account vendor mismatch")
	ErrAccountOrganizationConflict = errors.New("upstream account organization mismatch")
	accountIDPattern               = regexp.MustCompile(`^acct_[0-9a-f]{32}$`)
	projectRefPattern              = regexp.MustCompile(`^[0-9a-f]{12}$`)
)

// Keep the server-only proof separate from the public members. One binding
// per credential also makes reassigning a key a single atomic replacement.
type upstreamAccountState struct {
	Accounts []domain.UpstreamAccount          `json:"accounts"`
	Bindings map[string]upstreamAccountBinding `json:"bindings"`
}

type upstreamAccountBinding struct {
	Stamp      string `json:"stamp"`
	AccountID  string `json:"account_id"`
	OfficialID string `json:"official_id,omitempty"`
	ProjectRef string `json:"project_ref,omitempty"`
}

func upstreamAccountStamp(c domain.Credential, e domain.Endpoint) string {
	// Use the stable secret, since even a rename re-encrypts the credential
	// with a fresh nonce. A change of destination invalidates discovery too.
	identity, _ := json.Marshal([]string{c.ID, c.EndpointID, c.WorkspaceID, e.BaseURL, e.AuthMode, e.UpstreamAccountVendor()})
	h := sha256.New()
	h.Write(identity)
	h.Write([]byte(c.Secret))
	return hex.EncodeToString(h.Sum(nil))
}

func (state *upstreamAccountState) account(id string) *domain.UpstreamAccount {
	for i := range state.Accounts {
		if state.Accounts[i].ID == id {
			return &state.Accounts[i]
		}
	}
	return nil
}

func (state *upstreamAccountState) bind(c domain.Credential, e domain.Endpoint, accountID, officialID, projectRef string) error {
	if c.Secret == "" || !validID(c.ID) || c.EndpointID != e.ID || (projectRef != "" && !projectRefPattern.MatchString(projectRef)) {
		return ErrInvalidUpstreamAccount
	}
	stamp := upstreamAccountStamp(c, e)
	b := state.Bindings[c.ID]
	if b.Stamp != stamp {
		b = upstreamAccountBinding{Stamp: stamp}
	}
	if accountID == "" {
		// Unlinking must not let a verified key join a different official
		// organization in a subsequent request.
		if b.OfficialID == "" {
			delete(state.Bindings, c.ID)
		} else {
			b.AccountID = ""
			state.Bindings[c.ID] = b
		}
		return nil
	}
	target := state.account(accountID)
	if target == nil {
		return ErrNotFound
	}
	if target.Vendor != e.UpstreamAccountVendor() {
		return ErrAccountVendorMismatch
	}
	if officialID != "" {
		if !target.Discovered || officialID != target.ID || e.OfficialVendor() == "" || (b.OfficialID != "" && b.OfficialID != officialID) {
			return ErrAccountOrganizationConflict
		}
		b.OfficialID = officialID
	}
	if b.OfficialID != "" {
		if target.Discovered && target.ID != b.OfficialID {
			return ErrAccountOrganizationConflict
		}
		for id, other := range state.Bindings {
			if id != c.ID && other.AccountID == accountID && other.OfficialID != "" && other.OfficialID != b.OfficialID {
				return ErrAccountOrganizationConflict
			}
		}
	}
	b.AccountID = accountID
	if projectRef != "" {
		b.ProjectRef = projectRef
	}
	state.Bindings[c.ID] = b
	return nil
}

func decodeUpstreamAccounts(raw []byte) (*upstreamAccountState, error) {
	var state upstreamAccountState
	if json.Unmarshal(raw, &state) != nil || state.Accounts == nil || state.Bindings == nil {
		return nil, ErrInvalidUpstreamAccount
	}
	return &state, nil
}

// Lock the one directory row before touching endpoints, credentials or plans.
// Reads never initialize it. Concurrent first writes serialize at the upsert.
func lockUpstreamAccounts(ctx context.Context, tx *sql.Tx) (*upstreamAccountState, error) {
	const initial = `{"accounts":[],"bindings":{}}`
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings(id,config) VALUES(?,?) ON DUPLICATE KEY UPDATE id=id", UpstreamAccountsSettingID, initial); err != nil {
		return nil, err
	}
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT config FROM settings WHERE id=BINARY ? FOR UPDATE", UpstreamAccountsSettingID).Scan(&raw); err != nil {
		return nil, dbError(err)
	}
	return decodeUpstreamAccounts(raw)
}

func writeUpstreamAccounts(ctx context.Context, tx *sql.Tx, state *upstreamAccountState) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE settings SET config=? WHERE id=BINARY ?", raw, UpstreamAccountsSettingID)
	return err
}

func (s *Store) editUpstreamAccounts(ctx context.Context, edit func(*sql.Tx, *upstreamAccountState) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := lockUpstreamAccounts(ctx, tx)
	if err != nil {
		return err
	}
	if err := edit(tx, state); err != nil {
		return err
	}
	if err := writeUpstreamAccounts(ctx, tx, state); err != nil {
		return err
	}
	return tx.Commit()
}

func (state *upstreamAccountState) visible(credentials []domain.Credential, endpoints []domain.Endpoint) []domain.UpstreamAccount {
	accounts := slices.Clone(state.Accounts)
	byID := make(map[string]*domain.UpstreamAccount, len(accounts))
	for i := range accounts {
		accounts[i].Members = []domain.UpstreamAccountMember{}
		byID[accounts[i].ID] = &accounts[i]
	}
	hosts := make(map[string]domain.Endpoint, len(endpoints))
	for _, e := range endpoints {
		hosts[e.ID] = e
	}
	for _, c := range credentials {
		b := state.Bindings[c.ID]
		a := byID[b.AccountID]
		e, ok := hosts[c.EndpointID]
		if a != nil && ok && c.Secret != "" && e.UpstreamAccountVendor() == a.Vendor && b.Stamp == upstreamAccountStamp(c, e) {
			a.Members = append(a.Members, domain.UpstreamAccountMember{CredentialID: c.ID, ProjectRef: b.ProjectRef})
		}
	}
	return accounts
}

func (s *Store) listUpstreamAccounts(ctx context.Context, credentials []domain.Credential, endpoints []domain.Endpoint) ([]domain.UpstreamAccount, error) {
	var raw []byte
	err := s.DB.QueryRowContext(ctx, "SELECT config FROM settings WHERE id=BINARY ?", UpstreamAccountsSettingID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return []domain.UpstreamAccount{}, nil
	}
	if err != nil {
		return nil, err
	}
	state, err := decodeUpstreamAccounts(raw)
	if err != nil {
		return nil, err
	}
	return state.visible(credentials, endpoints), nil
}

func (s *Store) ListUpstreamAccounts(ctx context.Context) ([]domain.UpstreamAccount, error) {
	endpoints, err := s.ListEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	credentials, err := s.ListCredentials(ctx)
	if err != nil {
		return nil, err
	}
	return s.listUpstreamAccounts(ctx, credentials, endpoints)
}

// Read endpoints before credentials, the same lock order as SaveCredential.
// A nil ID list is reserved for migration, which must check the full inventory.
func (s *Store) accountSources(ctx context.Context, tx *sql.Tx, ids []any) ([]domain.Credential, []domain.Endpoint, error) {
	endpoints, err := opsReadEndpoints(ctx, tx, " FOR SHARE")
	if err != nil || (ids != nil && len(ids) == 0) {
		return nil, endpoints, err
	}
	query := "SELECT id,endpoint_id,config,encrypted_secret,budget_micros FROM credentials"
	if ids != nil {
		query += " WHERE id IN (?" + strings.Repeat(",?", len(ids)-1) + ")"
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY id FOR SHARE", ids...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var credentials []domain.Credential
	for rows.Next() {
		var id, endpointID string
		var raw, encrypted []byte
		var c domain.Credential
		var budget int64
		if err := rows.Scan(&id, &endpointID, &raw, &encrypted, &budget); err != nil {
			return nil, nil, err
		}
		if json.Unmarshal(raw, &c) != nil || c.ID != id || c.EndpointID != endpointID {
			return nil, nil, ErrConflict
		}
		c.Secret, err = s.decrypt(encrypted, "credential:"+c.ID)
		if err != nil {
			return nil, nil, err
		}
		c.BudgetMicros = budget
		credentials = append(credentials, c)
	}
	return credentials, endpoints, rows.Err()
}

func (state *upstreamAccountState) validate(ctx context.Context, tx *sql.Tx, a domain.UpstreamAccount, hosts []domain.Endpoint) error {
	if !accountIDPattern.MatchString(a.ID) || a.Name == "" || len(a.Name) > 120 ||
		(a.Kind != "personal" && a.Kind != "organization" && a.Kind != "unknown") || a.PlanIDs == nil {
		return ErrInvalidUpstreamAccount
	}
	switch a.Vendor {
	case domain.VendorOpenAI, domain.VendorAnthropic, domain.VendorDeepSeek, "openrouter", "zenmux":
	default:
		if !strings.HasPrefix(a.Vendor, "custom:") || !slices.ContainsFunc(hosts, func(e domain.Endpoint) bool {
			return e.UpstreamAccountVendor() == a.Vendor
		}) {
			return ErrInvalidUpstreamAccount
		}
	}
	seen := map[string]bool{}
	for _, id := range a.PlanIDs {
		if seen[id] || !planIDPattern.MatchString(id) {
			return ErrInvalidAccountPlan
		}
		seen[id] = true
	}
	for _, other := range state.Accounts {
		if other.ID == a.ID {
			continue
		}
		for _, id := range other.PlanIDs {
			if seen[id] {
				return ErrAccountPlanConflict
			}
		}
	}
	for _, id := range a.PlanIDs {
		if _, err := loadUpstreamPlan(ctx, tx, id); err != nil {
			if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidUpstreamPlan) {
				return ErrInvalidAccountPlan
			}
			return err
		}
	}
	return nil
}

func (s *Store) SaveUpstreamAccount(ctx context.Context, a domain.UpstreamAccount) (domain.UpstreamAccount, error) {
	a.Name = strings.TrimSpace(a.Name)
	a.Discovered, a.Members = false, nil
	var result domain.UpstreamAccount
	err := s.editUpstreamAccounts(ctx, func(tx *sql.Tx, state *upstreamAccountState) error {
		var old *domain.UpstreamAccount
		if a.ID == "" {
			a.ID = newID("acct_")
		} else {
			old = state.account(a.ID)
			if old == nil {
				return ErrNotFound
			}
			if old.Vendor != a.Vendor {
				return ErrAccountVendorMismatch
			}
			a.Discovered = old.Discovered
		}
		ids := []any{}
		for id, b := range state.Bindings {
			if b.AccountID == a.ID {
				ids = append(ids, id)
			}
		}
		credentials, hosts, err := s.accountSources(ctx, tx, ids)
		if err != nil {
			return err
		}
		if err := state.validate(ctx, tx, a, hosts); err != nil {
			return err
		}
		if old == nil {
			state.Accounts = append(state.Accounts, a)
		} else {
			*old = a
		}
		view := upstreamAccountState{Accounts: []domain.UpstreamAccount{a}, Bindings: state.Bindings}
		result = view.visible(credentials, hosts)[0]
		return nil
	})
	return result, err
}

func (s *Store) LinkUpstreamAccount(ctx context.Context, credentialID, accountID string) error {
	if !validID(credentialID) || (accountID != "" && !accountIDPattern.MatchString(accountID)) {
		return ErrInvalidUpstreamAccount
	}
	return s.editUpstreamAccounts(ctx, func(tx *sql.Tx, state *upstreamAccountState) error {
		ids := []any{credentialID}
		// A manual account may contain other verified members. Only live
		// bindings can establish an organization conflict.
		current := state.Bindings[credentialID]
		if target := state.account(accountID); target != nil && !target.Discovered && current.OfficialID != "" {
			for id, b := range state.Bindings {
				if b.AccountID == accountID && b.OfficialID != "" && b.OfficialID != current.OfficialID {
					ids = append(ids, id)
				}
			}
		}
		credentials, hosts, err := s.accountSources(ctx, tx, ids)
		if err != nil {
			return err
		}
		endpoints := make(map[string]domain.Endpoint, len(hosts))
		for _, e := range hosts {
			endpoints[e.ID] = e
		}
		var source domain.Credential
		for _, c := range credentials {
			if c.ID == credentialID {
				source = c
			} else if state.Bindings[c.ID].Stamp != upstreamAccountStamp(c, endpoints[c.EndpointID]) {
				delete(state.Bindings, c.ID)
			}
		}
		if source.ID == "" {
			return ErrNotFound
		}
		return state.bind(source, endpoints[source.EndpointID], accountID, "", "")
	})
}

// InsertUpstreamAccounts is a one-time migration. Refuse even an empty
// pre-existing directory, or a source inventory changed since discovery.
func (s *Store) InsertUpstreamAccounts(ctx context.Context, accounts []domain.UpstreamAccount, sources []domain.Credential, expectedHosts ...domain.Endpoint) error {
	if len(accounts) == 0 || len(sources) == 0 {
		return ErrInvalidUpstreamAccount
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state := &upstreamAccountState{Accounts: []domain.UpstreamAccount{}, Bindings: map[string]upstreamAccountBinding{}}
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings(id,config) VALUES(?,?)", UpstreamAccountsSettingID, `{"accounts":[],"bindings":{}}`); err != nil {
		return dbError(err)
	}
	fresh, endpoints, err := s.accountSources(ctx, tx, nil)
	if err != nil {
		return err
	}
	if len(fresh) != len(sources) {
		return ErrConflict
	}
	hosts := make(map[string]domain.Endpoint, len(endpoints))
	for _, e := range endpoints {
		e.Official = e.OfficialVendor()
		hosts[e.ID] = e
	}
	for _, e := range expectedHosts {
		current, ok := hosts[e.ID]
		if !ok || !reflect.DeepEqual(current, e) {
			return ErrConflict
		}
	}
	keys := make(map[string]domain.Credential, len(sources))
	for _, c := range sources {
		// These two counters change with live traffic.
		c.SpentMicros, c.HeldMicros = 0, 0
		keys[c.ID] = c
	}
	for _, c := range fresh {
		c.SpentMicros, c.HeldMicros = 0, 0
		if c != keys[c.ID] {
			return ErrConflict
		}
	}
	for _, a := range accounts {
		if len(a.Members) == 0 || state.account(a.ID) != nil {
			return ErrInvalidUpstreamAccount
		}
		if err := state.validate(ctx, tx, a, endpoints); err != nil {
			return err
		}
		var officialID string
		if a.Discovered {
			officialID = a.ID
		}
		members := a.Members
		a.Members = nil
		state.Accounts = append(state.Accounts, a)
		for _, member := range members {
			c, ok := keys[member.CredentialID]
			if !ok {
				return ErrConflict
			}
			if err := state.bind(c, hosts[c.EndpointID], a.ID, officialID, member.ProjectRef); err != nil {
				return err
			}
			delete(keys, c.ID)
		}
	}
	if len(keys) != 0 {
		return ErrConflict
	}
	if err := writeUpstreamAccounts(ctx, tx, state); err != nil {
		return err
	}
	return tx.Commit()
}
