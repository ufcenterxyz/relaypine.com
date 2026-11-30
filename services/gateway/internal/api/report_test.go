package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"github.com/go-sql-driver/mysql"
	"relaypine.com/gateway/internal/store"
)

// unreachableDB is a database whose every connection attempt fails with err.
type unreachableDB struct{ err error }

func (d unreachableDB) Connect(context.Context) (driver.Conn, error) { return nil, d.err }
func (d unreachableDB) Driver() driver.Driver                        { return d }
func (d unreachableDB) Open(string) (driver.Conn, error)             { return nil, d.err }

// outageErrors are what the store returns while its database is down, as
// seen during the QA database outage of 2026-12-01 and by MySQL's driver.
func outageErrors() map[string]error {
	return map[string]error{
		"bad connection":      driver.ErrBadConn,
		"closed connection":   sql.ErrConnDone,
		"invalid connection":  mysql.ErrInvalidConn,
		"connection refused":  &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3306}, Err: syscall.ECONNREFUSED},
		"deadline exceeded":   context.DeadlineExceeded,
		"canceled":            context.Canceled,
		"wrapped bad conn":    fmt.Errorf("read models: %w", driver.ErrBadConn),
		"wrapped dial failed": fmt.Errorf("connect MySQL: %w", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}),
	}
}

func reportedError(t *testing.T, w *httptest.ResponseRecorder) (int, string, string) {
	t.Helper()
	var body struct {
		Error struct{ Code, Message string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body %q: %v", w.Body.String(), err)
	}
	return w.Code, body.Error.Code, body.Error.Message
}

// A database that cannot be reached is an outage, not a bad request: it
// answers 503 service_unavailable, which clients retry, without the
// driver's text. Every other error keeps its answer.
func TestReportAnswersDatabaseOutagesWith503(t *testing.T) {
	s := &Server{}
	for name, err := range outageErrors() {
		w := httptest.NewRecorder()
		s.report(w, err)
		status, code, message := reportedError(t, w)
		if status != 503 || code != "service_unavailable" || message != "The service is temporarily unavailable. Retry later." || strings.Contains(w.Body.String(), "127.0.0.1") {
			t.Errorf("%s: %d %s %q", name, status, code, message)
		}
	}
	for name, c := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"unknown error":  {errors.New("invalid model batch"), 400, "invalid_request"},
		"not found":      {store.ErrNotFound, 404, "not_found"},
		"unauthorized":   {store.ErrUnauthorized, 401, "unauthorized"},
		"conflict":       {fmt.Errorf("save: %w", store.ErrConflict), 409, "conflict"},
		"MySQL refusal":  {&mysql.MySQLError{Number: 1406, Message: "Data too long"}, 400, "invalid_request"},
		"no rows":        {sql.ErrNoRows, 400, "invalid_request"},
		"vendor model":   {store.ErrModelVendorName, 400, "model_vendor_name_mismatch"},
		"provider fixed": {store.ErrEndpointProviderLocked, 409, "endpoint_provider_locked"},
	} {
		w := httptest.NewRecorder()
		s.report(w, c.err)
		if status, code, _ := reportedError(t, w); status != c.status || code != c.code {
			t.Errorf("%s: %d %s, want %d %s", name, status, code, c.status, c.code)
		}
	}
}

// While the database is down, a signed-in console request (here the
// snapshot that /api/state reads after the session) answers 503, where it
// used to answer 400 "Check the values and try again".
func TestConsoleAnswers503WhileTheDatabaseIsDown(t *testing.T) {
	for name, err := range outageErrors() {
		db := sql.OpenDB(unreachableDB{err})
		s := &Server{Store: &store.Store{DB: db}, Relay: http.NotFoundHandler(), AppURL: "https://app.relaypine.test", AdminAppURL: "https://admin.relaypine.test"}
		for _, path := range []string{"/api/state", "/api/auth/me", "/api/requests/req_1"} {
			r := httptest.NewRequest("GET", "https://app.relaypine.test"+path, nil)
			r.AddCookie(&http.Cookie{Name: "rp_session", Value: "rps_" + strings.Repeat("a", 40)})
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if status, code, message := reportedError(t, w); status != 503 || code != "service_unavailable" || message != "The service is temporarily unavailable. Retry later." {
				t.Errorf("%s %s: %d %s %q", name, path, status, code, message)
			}
		}
		db.Close()
	}
}
