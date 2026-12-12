// Package store owns the durable MySQL state and wallet transactions. Every
// instance uses the same database; no financial or authentication state is kept
// only in memory.
package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
	"relaypine.com/gateway/internal/domain"
)

var (
	ErrUnauthorized      = errors.New("unauthorized")
	ErrNotFound          = errors.New("not found")
	ErrInsufficientFunds = errors.New("insufficient available balance")
	ErrConflict          = errors.New("conflict")
	ErrBudgetExceeded    = errors.New("upstream budget exceeded")
)

//go:embed schema.sql
var schema string

// Config contains instance-specific policy. Every replica using the same
// database must use the same administrator identity and request body settings.
type Config struct {
	SuperAdminEmail string
	// PayloadCapture records request and response bodies for request inspection.
	PayloadCapture bool
	// PayloadRetention deletes captured bodies this long after capture. Zero
	// keeps them indefinitely.
	PayloadRetention time.Duration
	// PayloadObjects keeps captured bodies in object storage, leaving an index
	// row in MySQL. Without it, bodies are kept in MySQL.
	PayloadObjects ObjectStore
}

type Store struct {
	DB               *sql.DB
	aead             cipher.AEAD
	superAdminEmail  string
	payloadCapture   bool
	payloadRetention time.Duration
	objects          ObjectStore
	uploads          payloadUploads
	// deepSeekRephased is when Recover last looked for DeepSeek costs that a
	// rolled-back gateway left pending, in Unix nanoseconds. It only paces
	// that query; no money state depends on it.
	deepSeekRephased atomic.Int64
}

// OpenMaintenance connects to an existing gateway without running schema
// initialization, seeding configuration or recovering pending requests.
func OpenMaintenance(ctx context.Context, dsn, masterKey string, config Config, readOnly bool) (*Store, error) {
	adminEmail := NormalizeEmail(config.SuperAdminEmail)
	if !ValidEmail(adminEmail) {
		return nil, errors.New("SUPERADMIN_EMAIL must be a valid email address")
	}
	if config.PayloadRetention < 0 {
		return nil, errors.New("request body retention cannot be negative")
	}
	key, err := base64.StdEncoding.DecodeString(masterKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("MASTER_KEY must be base64 encoding of exactly 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, errors.New("invalid MySQL DSN")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.MultiStatements = false
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["charset"] = "utf8mb4"
	cfg.Params["time_zone"] = "'+00:00'"
	if readOnly {
		cfg.Params["transaction_read_only"] = "1"
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)
	s := &Store{DB: db, aead: aead, superAdminEmail: adminEmail, payloadCapture: config.PayloadCapture, payloadRetention: config.PayloadRetention, objects: config.PayloadObjects}
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect MySQL: %w", err)
	}
	return s, nil
}

func Open(ctx context.Context, dsn, masterKey string, config Config) (*Store, error) {
	s, err := OpenMaintenance(ctx, dsn, masterKey, config, false)
	if err != nil {
		return nil, err
	}
	db := s.DB
	// MySQL DDL is auto-committed. IF NOT EXISTS permits a safe restart after any
	// interrupted creation, and an advisory lock serializes multiple instances.
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	defer conn.Close()
	var locked int
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK('relaypine_schema_v1',30)").Scan(&locked); err != nil || locked != 1 {
		db.Close()
		return nil, errors.New("cannot acquire schema migration lock")
	}
	defer conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK('relaypine_schema_v1')")
	for _, stmt := range strings.Split(schema, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err = conn.ExecContext(ctx, stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("initialize database schema: %w", err)
		}
	}
	// Existing installations default every old session to legacy. Only newly
	// verified mailbox sessions can pass the session lookup policy.
	var authColumn int
	if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='sessions' AND column_name='auth_method'").Scan(&authColumn); err != nil {
		db.Close()
		return nil, err
	}
	if authColumn == 0 {
		if _, err = conn.ExecContext(ctx, "ALTER TABLE sessions ADD COLUMN auth_method VARCHAR(32) NOT NULL DEFAULT 'legacy'"); err != nil {
			db.Close()
			return nil, err
		}
	}
	// Attempts record why an upstream refused a request that then moved to
	// another route. Older single-attempt rows keep an empty code.
	var attemptErrorColumn int
	if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='attempts' AND column_name='error_code'").Scan(&attemptErrorColumn); err != nil {
		db.Close()
		return nil, err
	}
	if attemptErrorColumn == 0 {
		if _, err = conn.ExecContext(ctx, "ALTER TABLE attempts ADD COLUMN error_code VARCHAR(128) NOT NULL DEFAULT '' AFTER cost_micros"); err != nil {
			db.Close()
			return nil, err
		}
	}
	// Request bodies can live in object storage with only an index row here.
	// Rows from before this change hold their body in MySQL.
	var payloadLocationColumn int
	if err = conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='request_payloads' AND column_name='location'").Scan(&payloadLocationColumn); err != nil {
		db.Close()
		return nil, err
	}
	if payloadLocationColumn == 0 {
		if _, err = conn.ExecContext(ctx, "ALTER TABLE request_payloads ADD COLUMN location VARCHAR(16) NOT NULL DEFAULT 'database' AFTER created_at, ADD COLUMN object_key VARCHAR(255) NULL AFTER location, MODIFY payload MEDIUMBLOB NULL, ADD INDEX request_payloads_location(location,created_at)"); err != nil {
			db.Close()
			return nil, err
		}
	}
	// The official upstreams are seeded once and never overwritten, so an
	// operator's edits, or a row an operator created under one of these IDs,
	// survive restarts. DeepSeek's endpoint is its vendor preset; the empty
	// allowlist admits only DeepSeek models.
	defaults := []domain.Endpoint{
		{ID: "openai-official", Name: "OpenAI official", Provider: "openai", BaseURL: "https://api.openai.com", AuthMode: "bearer", Enabled: true, Models: []string{}},
		{ID: "anthropic-official", Name: "Anthropic official", Provider: "anthropic", BaseURL: "https://api.anthropic.com", AuthMode: "x-api-key", Enabled: true, Models: []string{}},
		{ID: domain.DeepSeekEndpointID, Name: "DeepSeek official", Provider: domain.VendorDeepSeek, BaseURL: domain.DeepSeekOpenAIBase, AuthMode: "bearer", Enabled: true, Models: []string{}},
	}
	for _, endpoint := range defaults {
		raw, _ := json.Marshal(endpoint)
		if _, err = conn.ExecContext(ctx, "INSERT IGNORE INTO endpoints(id,config) VALUES(?,?)", endpoint.ID, raw); err != nil {
			db.Close()
			return nil, err
		}
	}
	raw, _ := json.Marshal(domain.RouteConfig{Strategy: "least_load", TenantRPM: 120, TenantConcurrency: 10})
	if _, err = conn.ExecContext(ctx, "INSERT IGNORE INTO settings(id,config) VALUES('routing',?)", raw); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }
func newID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic("secure random source unavailable")
	}
	return prefix + hex.EncodeToString(b)
}
func newToken(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}
func tokenHash(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
func dbError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var e *mysql.MySQLError
	if errors.As(err, &e) && e.Number == 1062 {
		return ErrConflict
	}
	return err
}

// Unavailable reports whether err means the database could not be reached or
// did not answer in time, rather than that it refused an operation: a broken,
// invalid or closed connection, a network error, or a deadline or
// cancellation that ended the call.
func Unavailable(err error) bool {
	var network net.Error
	return errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, mysql.ErrInvalidConn) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &network)
}
func (s *Store) encrypt(value, scope string) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return s.aead.Seal(nonce, nonce, []byte(value), []byte(scope)), nil
}
func (s *Store) decrypt(value []byte, scope string) (string, error) {
	n := s.aead.NonceSize()
	if len(value) < n {
		return "", errors.New("invalid encrypted configuration")
	}
	p, err := s.aead.Open(nil, value[:n], value[n:], []byte(scope))
	if err != nil {
		return "", errors.New("configuration decryption failed")
	}
	return string(p), nil
}
func validID(id string) bool     { return len(id) > 0 && len(id) <= 64 }
func validName(name string) bool { return len(strings.TrimSpace(name)) > 0 && len(name) <= 200 }
