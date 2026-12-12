package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

var ErrAccountProof = errors.New("invalid or expired upstream account proof")

type accountProof struct {
	Identity domain.UpstreamIdentity
	Stamp    string
	Expires  int64
}

// SealAccountProof carries a successful discovery through the admin form.
// Encryption binds it to this installation. The stamp covers the actual
// credential and workspace, including a workspace selected during discovery.
func (s *Store) SealAccountProof(c domain.Credential, e domain.Endpoint, id domain.UpstreamIdentity) (string, error) {
	if !accountIDPattern.MatchString(id.AccountID) || id.Vendor == "" || id.Vendor != e.OfficialVendor() || c.EndpointID != e.ID || c.Secret == "" {
		return "", ErrAccountProof
	}
	raw, err := json.Marshal(accountProof{Identity: id, Stamp: upstreamAccountStamp(c, e), Expires: time.Now().Add(30 * time.Minute).Unix()})
	if err != nil {
		return "", err
	}
	sealed, err := s.encrypt(string(raw), "upstream-account-proof-v1")
	return base64.RawURLEncoding.EncodeToString(sealed), err
}

func (s *Store) openAccountProof(token string) (accountProof, error) {
	var proof accountProof
	if len(token) > 1024 {
		return proof, ErrAccountProof
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return proof, ErrAccountProof
	}
	value, err := s.decrypt(raw, "upstream-account-proof-v1")
	if err != nil || json.Unmarshal([]byte(value), &proof) != nil || proof.Expires <= time.Now().Unix() || !accountIDPattern.MatchString(proof.Identity.AccountID) {
		return proof, ErrAccountProof
	}
	return proof, nil
}

// SaveVerifiedCredential atomically links a verified new key or rotation.
// A failed proof rolls back the whole edit. The ordinary save path performs
// no discovery and never requires an upstream to be online.
func (s *Store) SaveVerifiedCredential(ctx context.Context, c domain.Credential, token string) (domain.Credential, error) {
	if token == "" {
		return s.SaveCredential(ctx, c)
	}
	proof, err := s.openAccountProof(token)
	if err != nil {
		return c, err
	}
	originalID := c.ID
	if c.ID == "" {
		c.ID = newID("cred_")
	}
	if strings.HasPrefix(c.ID, backupIDPrefix) {
		return c, ErrBackupManaged
	}
	err = s.editUpstreamAccounts(ctx, func(tx *sql.Tx, state *upstreamAccountState) error {
		var raw []byte
		var e domain.Endpoint
		if err := tx.QueryRowContext(ctx, "SELECT config FROM endpoints WHERE id=BINARY ? FOR SHARE", c.EndpointID).Scan(&raw); err != nil {
			return dbError(err)
		}
		if json.Unmarshal(raw, &e) != nil || e.OfficialVendor() != proof.Identity.Vendor {
			return ErrAccountProof
		}
		saved, err := s.saveCredentialTx(ctx, tx, c, false)
		if err != nil {
			return err
		}
		source := saved
		source.ID = originalID
		if upstreamAccountStamp(source, e) != proof.Stamp {
			return ErrAccountProof
		}
		c = saved
		id := proof.Identity
		if state.account(id.AccountID) == nil {
			state.Accounts = append(state.Accounts, id.NewAccount(true))
		}
		return state.bind(c, e, id.AccountID, id.AccountID, id.ProjectRef)
	})
	return c, err
}
