package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"relaypine.com/gateway/internal/domain"
)

// OpenOps connects with the MYSQL_DSN rules of Open but runs no migration,
// seed or advisory lock; for the read-only status report and the kill switch.
// It has no MASTER_KEY, so it can neither read nor write a secret: only the
// DeepSeek operations of this file may use it.
func OpenOps(ctx context.Context, dsn string) (*Store, error) {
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
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(time.Minute)
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect MySQL: %w", err)
	}
	return &Store{DB: db}, nil
}

// DeepSeekOffPeakState reads the off-peak verifier's latest verdict. Without
// one it returns the zero state, which is not suspended.
func (s *Store) DeepSeekOffPeakState(ctx context.Context) (domain.OffPeakState, error) {
	var raw []byte
	err := s.DB.QueryRowContext(ctx, "SELECT config FROM settings WHERE id=?", domain.DeepSeekOffPeakSettingID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.OffPeakState{}, nil
	}
	if err != nil {
		return domain.OffPeakState{}, err
	}
	var state domain.OffPeakState
	if err = json.Unmarshal(raw, &state); err != nil {
		return domain.OffPeakState{}, errors.New("invalid DeepSeek off-peak state")
	}
	return state, nil
}

// SetDeepSeekOffPeakState stores the off-peak verifier's verdict, replacing
// the previous one.
func (s *Store) SetDeepSeekOffPeakState(ctx context.Context, st domain.OffPeakState) error {
	if len(st.Reason) > 1024 {
		return errors.New("DeepSeek off-peak reason exceeds 1,024 bytes")
	}
	st.CheckedAt = st.CheckedAt.UTC()
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, "INSERT INTO settings(id,config) VALUES(?,?) ON DUPLICATE KEY UPDATE config=VALUES(config)", domain.DeepSeekOffPeakSettingID, raw)
	return err
}

// DeepSeekReport is the read-only status of DeepSeek routing, prices and
// costs that `gateway deepseek status` prints. It holds no secret.
type DeepSeekReport struct {
	CheckedAt time.Time `json:"checked_at"`
	// Endpoints lists every DeepSeek endpoint and legacy endpoint at
	// DeepSeek's host, and any endpoint holding the ID deepseek-official.
	Endpoints []DeepSeekReportEndpoint `json:"endpoints"`
	// Models lists the DeepSeek models and the models of other providers
	// whose upstream ID is a deepseek-* name.
	Models []DeepSeekReportModel `json:"models"`
	Risks  DeepSeekReportRisks   `json:"risks"`
	Costs  DeepSeekReportCosts   `json:"costs"`
	// OffPeak is the off-peak verifier's latest verdict. A state that cannot
	// be read is reported as suspended, as the relay then settles at peak.
	OffPeak domain.OffPeakState `json:"off_peak"`
	// CalendarThrough is the last date with verified Chinese holiday data,
	// YYYY-MM-DD, or empty.
	CalendarThrough string `json:"calendar_through"`
}

// DeepSeekReportEndpoint is an endpoint of the DeepSeek status report.
type DeepSeekReportEndpoint struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
	// Legacy marks an OpenAI- or Anthropic-provider endpoint at DeepSeek's host.
	Legacy bool `json:"legacy"`
	// BasePath is the path of the stored base URL, "" for the host's root.
	BasePath string `json:"base_path"`
	// Models is the endpoint's allowlist; empty admits every model it may carry.
	Models             []string `json:"models"`
	Credentials        int      `json:"credentials"`
	EnabledCredentials int      `json:"enabled_credentials"`
}

// DeepSeekReportModel is a model of the DeepSeek status report.
type DeepSeekReportModel struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	UpstreamModel string `json:"upstream_model"`
	Enabled       bool   `json:"enabled"`
	// Reference is the vendor of the model's reference price, "" for manual prices.
	Reference string `json:"reference"`
	OffPeak   bool   `json:"off_peak"`
}

// DeepSeekReportRisks counts configurations that need an operator's look.
type DeepSeekReportRisks struct {
	// LegacyHosts counts enabled legacy endpoints at DeepSeek's host.
	LegacyHosts int `json:"legacy_hosts"`
	// AnthropicHostsEmptyAllowlist counts enabled Anthropic-provider
	// endpoints other than Anthropic's own that admit every model, which
	// can answer for a Claude-priced model with another vendor's.
	AnthropicHostsEmptyAllowlist int `json:"anthropic_hosts_empty_allowlist"`
	// ManualClaudeModels counts enabled, manually priced Anthropic models
	// with a claude* upstream ID.
	ManualClaudeModels int `json:"manual_claude_models"`
	// VendorNamedIDs counts DeepSeek models whose ID or name names another
	// vendor's model (domain.VendorNamedID).
	VendorNamedIDs int `json:"vendor_named_ids"`
	// SeedCollision is 1 when the ID deepseek-official belongs to an
	// endpoint that is not a DeepSeek endpoint.
	SeedCollision int `json:"seed_collision"`
}

// DeepSeekReportCosts summarises DeepSeek upstream costs. The amounts of
// requests whose cost is still held are their upstream cost reservations.
type DeepSeekReportCosts struct {
	// InFlightOver1h: requests older than an hour that still hold their
	// customer reservation (phase reserved or pending_usage), which a
	// running DeepSeek request does for up to 90 minutes.
	InFlightOver1h DeepSeekReportAmount `json:"in_flight_over_1h"`
	// AwaitingBound: requests that ended without usage (phase
	// cost_bounding), younger than the 24-hour window and one sweep, whose
	// cost the sweep records as an upper bound once they are older.
	AwaitingBound DeepSeekReportAmount `json:"awaiting_bound"`
	// Stuck: requests the sweep should already have bounded, which is an
	// alarm: phase cost_bounding older than the 24-hour window and one sweep,
	// or phase cost_pending, which only a rolled-back gateway leaves, older
	// than that and the hourly pass that moves it to cost_bounding.
	Stuck DeepSeekReportAmount `json:"stuck"`
	// Bounded14d: requests of the last 14 days whose recorded cost is an upper
	// bound (usage.cost_basis set).
	Bounded14d DeepSeekReportAmount `json:"bounded_14d"`
	// Overruns14d: requests of the last 14 days priced above their customer
	// reservation (usage.overrun_micros above 0).
	Overruns14d int64 `json:"overruns_14d"`
}

// DeepSeekReportAmount is a number of requests and their micro-USD total.
type DeepSeekReportAmount struct {
	Count  int64 `json:"count"`
	Micros int64 `json:"micros"`
}

// DeepSeekStatus reports DeepSeek's configuration and costs. It only reads.
func (s *Store) DeepSeekStatus(ctx context.Context) (DeepSeekReport, error) {
	now := time.Now().UTC()
	report := DeepSeekReport{CheckedAt: now, Endpoints: []DeepSeekReportEndpoint{}, Models: []DeepSeekReportModel{}}
	endpoints, err := opsReadEndpoints(ctx, s.DB, "")
	if err != nil {
		return report, err
	}
	type counts struct{ all, enabled int }
	perEndpoint := map[string]counts{}
	rows, err := s.DB.QueryContext(ctx, "SELECT endpoint_id,config FROM credentials")
	if err != nil {
		return report, err
	}
	for rows.Next() {
		var endpointID string
		var raw []byte
		var c struct {
			Enabled bool `json:"enabled"`
		}
		if err = rows.Scan(&endpointID, &raw); err != nil {
			rows.Close()
			return report, err
		}
		if err = json.Unmarshal(raw, &c); err != nil {
			rows.Close()
			return report, err
		}
		n := perEndpoint[endpointID]
		n.all++
		if c.Enabled {
			n.enabled++
		}
		perEndpoint[endpointID] = n
	}
	if err = opsCloseRows(rows); err != nil {
		return report, err
	}
	for _, e := range endpoints {
		route := e.IsDeepSeekRoute()
		legacy := route && e.Provider != domain.VendorDeepSeek
		collision := e.ID == domain.DeepSeekEndpointID && e.Provider != domain.VendorDeepSeek
		if collision {
			report.Risks.SeedCollision = 1
		}
		if legacy && e.Enabled {
			report.Risks.LegacyHosts++
		}
		// A compatible Anthropic-format host, a legacy DeepSeek one included,
		// that admits every model.
		if e.Enabled && !e.IsBackup() && e.Provider == domain.VendorAnthropic && e.OfficialVendor() == "" && (len(e.Models) == 0 || slices.Contains(e.Models, "*")) {
			report.Risks.AnthropicHostsEmptyAllowlist++
		}
		if !route && !collision {
			continue
		}
		path := ""
		if u, err := url.Parse(e.BaseURL); err == nil {
			path = u.EscapedPath()
		}
		models := e.Models
		if models == nil {
			models = []string{}
		}
		n := perEndpoint[e.ID]
		report.Endpoints = append(report.Endpoints, DeepSeekReportEndpoint{ID: e.ID, Provider: e.Provider, Enabled: e.Enabled, Legacy: legacy, BasePath: path, Models: models, Credentials: n.all, EnabledCredentials: n.enabled})
	}
	models, err := opsReadModels(ctx, s.DB)
	if err != nil {
		return report, err
	}
	for _, m := range models {
		if m.IsDeepSeek() && (domain.VendorNamedID(m.ID) || domain.VendorNamedID(m.Name)) {
			report.Risks.VendorNamedIDs++
		}
		if m.Enabled && m.Provider == domain.VendorAnthropic && m.PricingReference == nil && strings.HasPrefix(strings.ToLower(m.UpstreamModel), "claude") {
			report.Risks.ManualClaudeModels++
		}
		if m.IsDeepSeek() || domain.DeepSeekModelID(m.UpstreamModel) {
			report.Models = append(report.Models, DeepSeekReportModel{ID: m.ID, Provider: m.Provider, UpstreamModel: m.UpstreamModel, Enabled: m.Enabled, Reference: domain.RefVendor(m), OffPeak: m.OffPeak != nil})
		}
	}
	// The same costs as the operator queries in the DeepSeek runbook. A
	// request due for the sweep waits at most one sweep: the time to the next
	// Recover and that run's time limit.
	due := now.Add(-reconciliationWindow - RecoverEvery - RecoverTimeout)
	held := func(amount *DeepSeekReportAmount, where string, args ...any) error {
		// where is a constant at every call site.
		return s.DB.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(cost_reserved_micros),0) FROM requests WHERE "+where+" AND JSON_UNQUOTE(JSON_EXTRACT(price_snapshot,'$.provider'))=?",
			append(args, domain.VendorDeepSeek)...).Scan(&amount.Count, &amount.Micros)
	}
	if err = held(&report.Costs.InFlightOver1h, "phase IN ('reserved','pending_usage') AND customer_hold_active=TRUE AND created_at<?", now.Add(-time.Hour)); err != nil {
		return report, err
	}
	if err = held(&report.Costs.AwaitingBound, "phase=? AND created_at>=?", costBounding, due); err != nil {
		return report, err
	}
	if err = held(&report.Costs.Stuck, "(phase=? AND created_at<? OR phase='cost_pending' AND created_at<?)", costBounding, due, due.Add(-deepSeekRephaseEvery)); err != nil {
		return report, err
	}
	bounded := &report.Costs.Bounded14d
	if err = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(JSON_UNQUOTE(JSON_EXTRACT(usage_json,'$.cost_basis')) IN (?,?)),0),
COALESCE(SUM(CASE WHEN JSON_UNQUOTE(JSON_EXTRACT(usage_json,'$.cost_basis')) IN (?,?) THEN cost_micros ELSE 0 END),0),
COALESCE(SUM(CAST(JSON_EXTRACT(usage_json,'$.overrun_micros') AS SIGNED)>0),0) FROM requests WHERE created_at>=?`,
		domain.CostBasisReservation, domain.CostBasisContentReview, domain.CostBasisReservation, domain.CostBasisContentReview, now.AddDate(0, 0, -14)).Scan(&bounded.Count, &bounded.Micros, &report.Costs.Overruns14d); err != nil {
		return report, err
	}
	if report.OffPeak, err = s.DeepSeekOffPeakState(ctx); err != nil {
		report.OffPeak = domain.OffPeakState{Suspended: true, Reason: "The off-peak state could not be read, so DeepSeek requests settle at peak rates."}
	}
	if through := domain.DeepSeekCalendarThrough(); !through.IsZero() {
		report.CalendarThrough = through.Format(time.DateOnly)
	}
	return report, nil
}

// DeepSeekSwitch is the JSON report of the DeepSeek kill switch,
// `gateway deepseek disable|enable`.
type DeepSeekSwitch struct {
	// Version is the format of this report.
	Version int `json:"version"`
	// Action is "disable" or "enable".
	Action string `json:"action"`
	// Mode is "dry_run", which changed nothing, or "apply".
	Mode string `json:"mode"`
	// Changed lists the endpoints, then the credentials, whose enabled flag
	// changed, or would change in a dry run.
	Changed []DeepSeekSwitchChange `json:"changed"`
}

// DeepSeekSwitchChange is one endpoint or credential of a DeepSeekSwitch.
type DeepSeekSwitchChange struct {
	ID string `json:"id"`
	// Kind is "endpoint" or "credential".
	Kind string `json:"kind"`
	// Provider is the endpoint's provider; for a credential, its endpoint's.
	Provider string `json:"provider"`
	// Legacy marks an OpenAI- or Anthropic-provider endpoint at DeepSeek's
	// host, or a credential of one.
	Legacy bool `json:"legacy"`
}

// DisableDeepSeekEndpoints sets enabled=false on every enabled DeepSeek
// endpoint and every enabled credential of a DeepSeek endpoint, and with
// includeLegacy also on the legacy endpoints at DeepSeek's host and their
// credentials. Only the enabled flag of each row changes (JSON_SET on its
// config), in one transaction. With apply false it changes nothing and
// reports what it would change.
func (s *Store) DisableDeepSeekEndpoints(ctx context.Context, apply, includeLegacy bool) (DeepSeekSwitch, error) {
	out := DeepSeekSwitch{Version: 1, Action: "disable", Mode: opsSwitchMode(apply), Changed: []DeepSeekSwitchChange{}}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	lock := opsSwitchLock(apply)
	endpoints, err := opsReadEndpoints(ctx, tx, lock)
	if err != nil {
		return out, err
	}
	scope := map[string]DeepSeekSwitchChange{}
	ids := []any{}
	for _, e := range endpoints {
		legacy := e.Provider != domain.VendorDeepSeek
		if !e.IsDeepSeekRoute() || legacy && !includeLegacy {
			continue
		}
		change := DeepSeekSwitchChange{ID: e.ID, Kind: "endpoint", Provider: e.Provider, Legacy: legacy}
		scope[e.ID] = change
		ids = append(ids, e.ID)
		if e.Enabled {
			out.Changed = append(out.Changed, change)
		}
	}
	if len(ids) > 0 {
		credentials, err := opsReadCredentials(ctx, tx, "endpoint_id", ids, lock)
		if err != nil {
			return out, err
		}
		for _, c := range credentials {
			if c.enabled {
				endpoint := scope[c.endpointID]
				out.Changed = append(out.Changed, DeepSeekSwitchChange{ID: c.id, Kind: "credential", Provider: endpoint.Provider, Legacy: endpoint.Legacy})
			}
		}
	}
	if !apply {
		return out, nil
	}
	if err = opsSetEnabled(ctx, tx, out.Changed, false); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

// EnableDeepSeekRoutes sets enabled=true on exactly the listed endpoints and
// credentials, each of which must be, or belong to, a DeepSeek endpoint or a
// legacy endpoint at DeepSeek's host. It writes the flag directly, so a legacy
// endpoint the admin API would refuse to save enabled can be restored. An ID
// that is neither a DeepSeek route's endpoint nor its credential fails the
// whole call and changes nothing. With apply false it changes nothing and
// reports what it would change.
func (s *Store) EnableDeepSeekRoutes(ctx context.Context, ids []string, apply bool) (DeepSeekSwitch, error) {
	out := DeepSeekSwitch{Version: 1, Action: "enable", Mode: opsSwitchMode(apply), Changed: []DeepSeekSwitchChange{}}
	wanted := []string{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(wanted, id) {
			wanted = append(wanted, id)
		}
	}
	if len(wanted) == 0 {
		return out, errors.New("no endpoint or credential IDs to enable")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	lock := opsSwitchLock(apply)
	endpoints, err := opsReadEndpoints(ctx, tx, lock)
	if err != nil {
		return out, err
	}
	args := make([]any, len(wanted))
	for i, id := range wanted {
		args[i] = id
	}
	credentials, err := opsReadCredentials(ctx, tx, "id", args, lock)
	if err != nil {
		return out, err
	}
	// An ID may name an endpoint and a credential at once; both are enabled.
	found := map[string]bool{}
	byID := map[string]domain.Endpoint{}
	for _, e := range endpoints {
		byID[e.ID] = e
		if !slices.Contains(wanted, e.ID) {
			continue
		}
		found[e.ID] = true
		if !e.IsDeepSeekRoute() {
			return out, fmt.Errorf("endpoint %s is not a DeepSeek endpoint", e.ID)
		}
		if !e.Enabled {
			out.Changed = append(out.Changed, DeepSeekSwitchChange{ID: e.ID, Kind: "endpoint", Provider: e.Provider, Legacy: e.Provider != domain.VendorDeepSeek})
		}
	}
	for _, c := range credentials {
		found[c.id] = true
		e, ok := byID[c.endpointID]
		if !ok || !e.IsDeepSeekRoute() {
			return out, fmt.Errorf("credential %s does not belong to a DeepSeek endpoint", c.id)
		}
		if !c.enabled {
			out.Changed = append(out.Changed, DeepSeekSwitchChange{ID: c.id, Kind: "credential", Provider: e.Provider, Legacy: e.Provider != domain.VendorDeepSeek})
		}
	}
	for _, id := range wanted {
		if !found[id] {
			return out, fmt.Errorf("%s is neither an endpoint nor a credential", id)
		}
	}
	if !apply {
		return out, nil
	}
	if err = opsSetEnabled(ctx, tx, out.Changed, true); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func opsSwitchMode(apply bool) string {
	if apply {
		return "apply"
	}
	return "dry_run"
}

// opsSwitchLock locks the rows a switch reads when it will write them.
// Endpoints are always read before credentials, the order of their foreign
// key.
func opsSwitchLock(apply bool) string {
	if apply {
		return " FOR UPDATE"
	}
	return ""
}

type opsQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// opsReadEndpoints reads every endpoint, its ID taken from the row.
func opsReadEndpoints(ctx context.Context, db opsQuerier, lock string) ([]domain.Endpoint, error) {
	rows, err := db.QueryContext(ctx, "SELECT id,config FROM endpoints ORDER BY id"+lock)
	if err != nil {
		return nil, err
	}
	out := []domain.Endpoint{}
	for rows.Next() {
		var id string
		var raw []byte
		var e domain.Endpoint
		if err = rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal(raw, &e); err != nil {
			rows.Close()
			return nil, fmt.Errorf("endpoint %s: %w", id, err)
		}
		e.ID = id
		out = append(out, e)
	}
	return out, opsCloseRows(rows)
}

func opsReadModels(ctx context.Context, db opsQuerier) ([]domain.Model, error) {
	rows, err := db.QueryContext(ctx, "SELECT id,config FROM models ORDER BY id")
	if err != nil {
		return nil, err
	}
	out := []domain.Model{}
	for rows.Next() {
		var id string
		var raw []byte
		var m domain.Model
		if err = rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal(raw, &m); err != nil {
			rows.Close()
			return nil, fmt.Errorf("model %s: %w", id, err)
		}
		m.ID = id
		out = append(out, m)
	}
	return out, opsCloseRows(rows)
}

type opsCredential struct {
	id, endpointID string
	enabled        bool
}

// opsReadCredentials reads the credentials whose column (id or
// endpoint_id) is one of values, never their secrets.
func opsReadCredentials(ctx context.Context, db opsQuerier, column string, values []any, lock string) ([]opsCredential, error) {
	// column is a constant at every call site.
	rows, err := db.QueryContext(ctx, "SELECT id,endpoint_id,config FROM credentials WHERE "+column+" IN (?"+strings.Repeat(",?", len(values)-1)+") ORDER BY id"+lock, values...)
	if err != nil {
		return nil, err
	}
	out := []opsCredential{}
	for rows.Next() {
		var c opsCredential
		var raw []byte
		var config struct {
			Enabled bool `json:"enabled"`
		}
		if err = rows.Scan(&c.id, &c.endpointID, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err = json.Unmarshal(raw, &config); err != nil {
			rows.Close()
			return nil, fmt.Errorf("credential %s: %w", c.id, err)
		}
		c.enabled = config.Enabled
		out = append(out, c)
	}
	return out, opsCloseRows(rows)
}

// opsSetEnabled writes only the enabled flag of each row's config, so
// fields this release does not know survive.
func opsSetEnabled(ctx context.Context, tx *sql.Tx, changes []DeepSeekSwitchChange, enabled bool) error {
	value := "false"
	if enabled {
		value = "true"
	}
	for _, c := range changes {
		table := "endpoints"
		if c.Kind == "credential" {
			table = "credentials"
		}
		// table and value are constants; MySQL's FALSE is the number 0, so the
		// JSON boolean is cast from text.
		if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET config=JSON_SET(config,'$.enabled',CAST('"+value+"' AS JSON)) WHERE id=?", c.ID); err != nil {
			return err
		}
	}
	return nil
}

func opsCloseRows(rows *sql.Rows) error {
	err := rows.Err()
	if closeErr := rows.Close(); err == nil {
		err = closeErr
	}
	return err
}
