package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"relaypine.com/gateway/internal/domain"
)

const maxAmount int64 = 9000000000000000

// A local dollar budget cannot safely admit a request whose cost is untracked.
var ErrUntrackedCostBudget = errors.New("usage-only models require a credential without a local monetary cap")

const usageOnlyPending = "usage_only_pending"
const usageOnlyExpired = "usage_only_expired"

// costBounding is the phase of a DeepSeek request whose usage will never be
// known: its customer reservation is released, and after the 24-hour
// reconciliation window the sweep records its upstream reservation as an
// upper bound of its cost. DeepSeek has no late usage report, so waiting
// longer would never settle it. Like cost_pending, it reads as a pending
// cost until then.
const costBounding = "cost_bounding"

// Ledger reasons of DeepSeek settlements.
const (
	reasonDeepSeekPeak    = "API usage settlement at DeepSeek peak rates"
	reasonDeepSeekOffPeak = "API usage settlement at DeepSeek off-peak rates"
	reasonDeepSeekReview  = "DeepSeek content review refused the input; DeepSeek bills refused input at the cache-hit price."
	reasonDeepSeekNoUsage = "No verifiable DeepSeek usage; no customer charge"
)

// routable is the store's own check that a credential's endpoint may carry a
// request's model for its client protocol, beside the relay's choice of
// routes, so that one bug cannot book a request on another vendor's key. A
// backup carries any model but a DeepSeek one; a primary endpoint follows
// domain.Routable.
func routable(m domain.Model, e domain.Endpoint, protocol string) bool {
	if e.IsBackup() {
		return !m.IsDeepSeek() && e.Serves(protocol)
	}
	return domain.Routable(m, e, protocol)
}

// deepSeekRoute reports whether a credential's endpoint reaches DeepSeek
// (domain.Endpoint.IsDeepSeekRoute), enabled or not: the kill switch may
// disable it while a request runs. It reads without locking, as Reserve
// reads endpoints, so the lock order of money transactions is unchanged.
func deepSeekRoute(ctx context.Context, tx *sql.Tx, credential string) (bool, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT e.config FROM credentials c JOIN endpoints e ON e.id=c.endpoint_id WHERE c.id=?", credential).Scan(&raw); err != nil {
		return false, dbError(err)
	}
	var e domain.Endpoint
	if err := json.Unmarshal(raw, &e); err != nil {
		return false, err
	}
	return e.IsDeepSeekRoute(), nil
}

// priceSnapshot is a request's immutable price record: the model with every
// price it was admitted under, and the processing tier the request asked for.
// A request without one stores exactly the model, as before tiers existed.
type priceSnapshot struct {
	domain.Model
	ServiceTier string `json:"service_tier,omitempty"`
}

// Money transactions lock the request (if any), wallet, then credential. Keep
// this order when composing additional accounting operations with Store.DB.
func (s *Store) Reserve(ctx context.Context, r domain.Reservation) error {
	q := r.Request
	if r.CredentialID == "" {
		r.CredentialID = q.CredentialID
	}
	q.CredentialID = r.CredentialID
	mode := r.Model.EffectiveBillingMode()
	if mode != domain.BillingMetered && mode != domain.BillingUsageOnly {
		return errors.New("invalid billing mode")
	}
	usageOnly := mode == domain.BillingUsageOnly
	if usageOnly && (q.ReservedMicros != 0 || r.CostReserve != 0) {
		return errors.New("usage-only requests cannot reserve money")
	}
	if usageOnly {
		for _, rate := range append(append(append([]int64{r.Model.InputRate, r.Model.OutputRate, r.Model.CachedRate, r.Model.CacheWriteRate, r.Model.CostInputRate, r.Model.CostOutputRate, r.Model.CostCachedRate, r.Model.CostCacheWriteRate}, r.Model.ImageRates()...), r.Model.LongContextRates()...), r.Model.FlexRates()...) {
			if rate != 0 {
				return errors.New("usage-only request snapshots cannot contain prices")
			}
		}
	}
	// A Flex request is priced by its model's Flex price, so its snapshot
	// must carry one.
	if q.ServiceTier != "" && (q.ServiceTier != domain.ServiceTierFlex || usageOnly || r.Model.Flex == nil) {
		return errors.New("invalid service tier reservation")
	}
	if !validID(q.ID) || !validID(q.TenantID) || !validID(q.ProjectID) || !validID(q.AccessKeyID) || !validID(r.CredentialID) || q.ReservedMicros < 0 || q.ReservedMicros > maxAmount || r.CostReserve < 0 || r.CostReserve > maxAmount {
		return errors.New("invalid reservation")
	}
	if domain.CheckOffPeak(r.Model) != nil {
		return errors.New("invalid off-peak price in reservation")
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existing string
	err = tx.QueryRowContext(ctx, "SELECT id FROM requests WHERE id=? FOR UPDATE", q.ID).Scan(&existing)
	if err == nil {
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var balance, held int64
	var status string
	err = tx.QueryRowContext(ctx, "SELECT w.balance_micros,w.held_micros,t.status FROM wallets w JOIN tenants t ON t.id=w.tenant_id WHERE w.tenant_id=? FOR UPDATE", q.TenantID).Scan(&balance, &held, &status)
	if err != nil {
		return dbError(err)
	}
	if status != "active" {
		return ErrUnauthorized
	}
	if q.ReservedMicros > balance-held {
		return ErrInsufficientFunds
	}
	var enabled bool
	var keyTenant, keyProject string
	err = tx.QueryRowContext(ctx, "SELECT tenant_id,project_id,enabled FROM access_keys WHERE id=?", q.AccessKeyID).Scan(&keyTenant, &keyProject, &enabled)
	if err != nil {
		return dbError(err)
	}
	if !enabled || keyTenant != q.TenantID || keyProject != q.ProjectID {
		return ErrUnauthorized
	}
	var budget, spent, costHeld int64
	var raw []byte
	var endpointID string
	err = tx.QueryRowContext(ctx, "SELECT budget_micros,spent_micros,held_micros,config,endpoint_id FROM credentials WHERE id=? FOR UPDATE", r.CredentialID).Scan(&budget, &spent, &costHeld, &raw, &endpointID)
	if err != nil {
		return dbError(err)
	}
	var cred domain.Credential
	if err = json.Unmarshal(raw, &cred); err != nil {
		return err
	}
	if !cred.Enabled {
		return ErrUnauthorized
	}
	if usageOnly && budget > 0 {
		return ErrUntrackedCostBudget
	}
	if !budgetAllows(budget, spent, costHeld, r.CostReserve) {
		return ErrBudgetExceeded
	}
	var endpointRaw []byte
	if err = tx.QueryRowContext(ctx, "SELECT config FROM endpoints WHERE id=?", endpointID).Scan(&endpointRaw); err != nil {
		return dbError(err)
	}
	var endpoint domain.Endpoint
	if err = json.Unmarshal(endpointRaw, &endpoint); err != nil {
		return err
	}
	if !endpoint.Enabled || !routable(r.Model, endpoint, q.Provider) {
		return ErrUnauthorized
	}
	now := time.Now().UTC()
	q.CreatedAt = now
	usageRaw, _ := json.Marshal(domain.Usage{})
	// The client protocols are computed on read, never part of a price.
	snapshot := r.Model
	snapshot.Protocols = nil
	modelRaw, err := json.Marshal(priceSnapshot{Model: snapshot, ServiceTier: q.ServiceTier})
	if err != nil {
		return err
	}
	phase := "reserved"
	if usageOnly {
		phase = usageOnlyPending
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE wallets SET held_micros=held_micros+? WHERE tenant_id=?", q.ReservedMicros, q.TenantID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE credentials SET held_micros=held_micros+? WHERE id=?", r.CostReserve, r.CredentialID)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO requests(id,tenant_id,project_id,access_key_id,credential_id,provider,model,status,phase,usage_json,price_snapshot,reserved_micros,cost_reserved_micros,customer_hold_active,cost_hold_active,created_at,updated_at) VALUES(?,?,?,?,?,?,?,'in_progress',?,?,?,?,?,?,?,?,?)`, q.ID, q.TenantID, q.ProjectID, q.AccessKeyID, q.CredentialID, q.Provider, q.Model, phase, usageRaw, modelRaw, q.ReservedMicros, r.CostReserve, !usageOnly, !usageOnly, now, now)
	if err != nil {
		return dbError(err)
	}
	// Send intention is durable before network I/O. A crash from this point can
	// mean the upstream accepted the call, so recovery never assumes no cost.
	_, err = tx.ExecContext(ctx, "INSERT INTO attempts(id,request_id,credential_id,status,reserved_micros,created_at,updated_at) VALUES(?,?,?,'send_intent',?,?,?)", q.ID+"_1", q.ID, r.CredentialID, r.CostReserve, now, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func budgetAllows(budget, spent, held, reserve int64) bool {
	if spent < 0 || held < 0 || reserve < 0 || held > math.MaxInt64-reserve {
		return false
	}
	if budget == 0 {
		return true
	}
	return spent <= budget && held <= budget-spent && reserve <= budget-spent-held
}
func customerCharge(reserved, charge int64, status string) int64 {
	if status == "error" || status == "failed" || status == "not_sent" {
		return 0
	}
	if charge > reserved {
		return reserved
	}
	return charge
}

// zeroUsage reports usage that counts no token and no priced call.
func zeroUsage(u domain.Usage) bool {
	return u.InputTokens == 0 && u.OutputTokens == 0 && u.CachedTokens == 0 && u.CacheWriteTokens == 0 && u.ImageInputTokens == 0 && u.ImageOutputTokens == 0 && u.ImageTextTokens == 0 && u.WebSearchCalls == 0 && u.WebSearchMicros == 0
}

// Settle records a request's outcome once. For a DeepSeek model it also
// checks the price period against the request's price snapshot, records the
// charge priced above the reservation (usage.overrun_micros), and releases
// the customer reservation at once, without a charge, when the usage is
// unknown: DeepSeek never reports usage later. The upstream cost of such a
// request stays held in the cost_bounding phase until Recover bounds it. On
// any DeepSeek route, legacy hosts at DeepSeek's address included, it charges
// a refusal by DeepSeek's content review its bounded cost
// (usage.cost_basis:"content_review_bound").
func (s *Store) Settle(ctx context.Context, requestID string, v domain.Settlement) error {
	if v.ChargeMicros < 0 || v.ChargeMicros > maxAmount || v.CostMicros < 0 || v.CostMicros > maxAmount || v.Usage.InputTokens < 0 || v.Usage.OutputTokens < 0 || v.Usage.CachedTokens < 0 || v.Usage.CacheWriteTokens < 0 || v.Usage.ImageInputTokens < 0 || v.Usage.ImageOutputTokens < 0 || v.Usage.ImageTextTokens < 0 || v.Usage.WebSearchCalls < 0 || v.Usage.WebSearchMicros < 0 || v.LatencyMS < 0 || len(v.ErrorCode) > 128 {
		return errors.New("invalid settlement")
	}
	if v.Usage.ReasoningTokens < 0 || v.Usage.ReasoningTokens > v.Usage.OutputTokens || v.Usage.ImagesRemoved < 0 || v.Usage.ToolsRemoved < 0 {
		return errors.New("invalid settlement")
	}
	if tier := v.Usage.ServiceTier; tier != "" && tier != domain.ServiceTierFlex && tier != domain.ServiceTierDefault {
		return errors.New("invalid settlement service tier")
	}
	if period := v.Usage.PricePeriod; period != "" && period != domain.PricePeriodPeak && period != domain.PricePeriodOffPeak {
		return errors.New("invalid settlement price period")
	}
	// The sweep alone records a reservation as the cost.
	if basis := v.Usage.CostBasis; basis != "" && basis != domain.CostBasisContentReview {
		return errors.New("invalid settlement cost basis")
	}
	// Store.Settle computes the overrun itself.
	v.Usage.OverrunMicros = 0
	switch v.Status {
	case "completed", "success", "canceled", "error", "failed", "unknown", "pending_usage", "not_sent":
	default:
		return errors.New("invalid settlement status")
	}
	if v.Status == "not_sent" {
		v.Usage = domain.Usage{Known: true}
		v.ChargeMicros = 0
		v.CostMicros = 0
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tenant, cred, phase, oldStatus string
	var reserved, costReserved, oldCharge int64
	var customerHeld, costHeld bool
	var modelRaw []byte
	var oldLatency int64
	var oldError string
	err = tx.QueryRowContext(ctx, "SELECT tenant_id,credential_id,phase,status,reserved_micros,cost_reserved_micros,charge_micros,customer_hold_active,cost_hold_active,price_snapshot,latency_ms,error_code FROM requests WHERE id=? FOR UPDATE", requestID).Scan(&tenant, &cred, &phase, &oldStatus, &reserved, &costReserved, &oldCharge, &customerHeld, &costHeld, &modelRaw, &oldLatency, &oldError)
	if err != nil {
		return dbError(err)
	}
	if phase == "settled" {
		return tx.Commit()
	}
	var model domain.Model
	if err = json.Unmarshal(modelRaw, &model); err != nil {
		return err
	}
	review := v.Usage.CostBasis == domain.CostBasisContentReview
	if review && (v.Status != "failed" || !v.Usage.Known || !zeroUsage(v.Usage)) {
		return errors.New("invalid content review settlement")
	}
	// DeepSeek's content review answers on every DeepSeek route. A DeepSeek
	// model routes only to DeepSeek endpoints; any other model reaches it
	// only through a legacy endpoint at DeepSeek's host.
	if review && !model.IsDeepSeek() {
		deepseek, err := deepSeekRoute(ctx, tx, cred)
		if err != nil {
			return err
		}
		if !deepseek {
			return errors.New("invalid content review settlement")
		}
	}
	// A DeepSeek cost is measured by usage, except the content review's bound.
	if model.IsDeepSeek() && !review && v.Usage.Known && v.CostMicros > 0 && zeroUsage(v.Usage) {
		return errors.New("invalid settlement: an upstream cost without usage")
	}
	if v.Usage.PricePeriod == domain.PricePeriodOffPeak && (model.OffPeak == nil || domain.CheckOffPeak(model) != nil) {
		return errors.New("invalid settlement: off-peak price period without an off-peak price")
	}
	if model.EffectiveBillingMode() == domain.BillingUsageOnly {
		if customerHeld || costHeld || reserved != 0 || costReserved != 0 || oldCharge != 0 {
			return errors.New("usage-only monetary state invariant violated")
		}
		prior := domain.Settlement{Status: oldStatus, LatencyMS: oldLatency, ErrorCode: oldError}
		return settleUsageOnly(ctx, tx, requestID, phase, prior, v)
	}
	if model.EffectiveBillingMode() != domain.BillingMetered {
		return errors.New("invalid billing mode in request snapshot")
	}
	customerWasHeld := customerHeld
	var walletHeld, balance int64
	if err = tx.QueryRowContext(ctx, "SELECT balance_micros,held_micros FROM wallets WHERE tenant_id=? FOR UPDATE", tenant).Scan(&balance, &walletHeld); err != nil {
		return dbError(err)
	}
	var upstreamHeld, spent int64
	if err = tx.QueryRowContext(ctx, "SELECT spent_micros,held_micros FROM credentials WHERE id=? FOR UPDATE", cred).Scan(&spent, &upstreamHeld); err != nil {
		return dbError(err)
	}
	failed := v.Status == "error" || v.Status == "failed" || v.Status == "not_sent"
	// DeepSeek reports no usage after a request ends, so unknown usage is
	// final: the customer reservation is released now instead of after the
	// 24-hour window, with the same zero charge.
	noUsage := model.IsDeepSeek() && !v.Usage.Known
	if review || (model.IsDeepSeek() && v.Usage.Known && !failed) {
		// The priced charge above the reservation, which the customer is
		// never charged. Operators only.
		v.Usage.OverrunMicros = max(0, v.ChargeMicros-reserved)
	}
	charge := oldCharge
	status := v.Status
	newPhase := "pending_usage"
	if customerHeld && (v.Usage.Known || failed || noUsage) {
		charge = customerCharge(reserved, v.ChargeMicros, v.Status)
		reason := "API usage settlement"
		switch {
		case review:
			// DeepSeek bills a refused input at the cache-hit price, and so is
			// the customer, within the reservation.
			charge = min(reserved, v.ChargeMicros)
			reason = reasonDeepSeekReview
		case noUsage:
			charge = 0
			reason = reasonDeepSeekNoUsage
			if !failed && v.Status != "canceled" {
				// Unknown usage of a request that did not fail or end with the
				// client is as Recover would leave it after 24 hours.
				status = "usage_unavailable"
			}
		case v.Usage.Known && v.Usage.PricePeriod == domain.PricePeriodOffPeak:
			reason = reasonDeepSeekOffPeak
		case v.Usage.Known && v.Usage.PricePeriod == domain.PricePeriodPeak:
			reason = reasonDeepSeekPeak
		case v.Usage.Known && v.Usage.ServiceTier == domain.ServiceTierFlex:
			reason = "API usage settlement at Flex rates"
		}
		if walletHeld < reserved || balance < charge {
			return errors.New("wallet reservation invariant violated")
		}
		_, err = tx.ExecContext(ctx, "UPDATE wallets SET held_micros=held_micros-?,balance_micros=balance_micros-? WHERE tenant_id=?", reserved, charge, tenant)
		if err != nil {
			return err
		}
		if err = insertLedger(ctx, tx, tenant, "charge", -charge, "request:"+requestID, reason); err != nil {
			return err
		}
		customerHeld = false
	}
	if costHeld && v.Usage.Known {
		if upstreamHeld < costReserved || spent > math.MaxInt64-v.CostMicros {
			return errors.New("upstream reservation invariant violated")
		}
		_, err = tx.ExecContext(ctx, "UPDATE credentials SET held_micros=held_micros-?,spent_micros=spent_micros+? WHERE id=?", costReserved, v.CostMicros, cred)
		if err != nil {
			return err
		}
		costHeld = false
	}
	if !customerHeld && !costHeld {
		newPhase = "settled"
	} else if !customerHeld {
		newPhase = "cost_pending"
		if model.IsDeepSeek() {
			newPhase = costBounding
		}
	}
	if customerHeld {
		status = "pending_usage"
	} else if !customerWasHeld {
		status = oldStatus
	}
	cost := v.CostMicros
	if !v.Usage.Known {
		cost = 0
	}
	usageRaw, err := json.Marshal(v.Usage)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE requests SET status=?,phase=?,usage_json=?,charge_micros=?,cost_micros=?,customer_hold_active=?,cost_hold_active=?,latency_ms=?,error_code=?,updated_at=? WHERE id=?", status, newPhase, usageRaw, charge, cost, customerHeld, costHeld, v.LatencyMS, v.ErrorCode, time.Now().UTC(), requestID)
	if err != nil {
		return err
	}
	attemptStatus := "pending_usage"
	if !costHeld {
		attemptStatus = "settled"
	}
	// Attempts closed by a reroute keep their own final state.
	_, err = tx.ExecContext(ctx, "UPDATE attempts SET status=?,cost_micros=?,error_code=?,updated_at=? WHERE request_id=? AND status<>?", attemptStatus, cost, v.ErrorCode, time.Now().UTC(), requestID, attemptFailedOver)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Usage-only requests persist execution evidence independently of money. A
// trustworthy late usage report can fill an unknown total, but cannot change a
// completed failure/cancellation into success or introduce a charge later.
func settleUsageOnly(ctx context.Context, tx *sql.Tx, id, phase string, prior, v domain.Settlement) error {
	if phase == usageOnlyExpired && !v.Usage.Known {
		return tx.Commit()
	}
	if prior.Status != "in_progress" && prior.Status != "unknown" && prior.Status != "pending_usage" && prior.Status != "usage_unavailable" {
		v.Status, v.LatencyMS, v.ErrorCode = prior.Status, prior.LatencyMS, prior.ErrorCode
	}
	if v.Usage.Known && v.ErrorCode == "reconciliation_expired" {
		// Expiration describes missing usage, not an execution failure. Late
		// evidence resolves it while retaining any genuine upstream error.
		v.ErrorCode = ""
	}
	phase = usageOnlyPending
	attemptStatus := "usage_pending"
	if v.Usage.Known {
		phase, attemptStatus = "settled", "usage_recorded"
	}
	raw, err := json.Marshal(v.Usage)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE requests SET status=?,phase=?,usage_json=?,charge_micros=0,cost_micros=0,latency_ms=?,error_code=?,updated_at=? WHERE id=?", v.Status, phase, raw, v.LatencyMS, v.ErrorCode, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE attempts SET status=?,cost_micros=0,updated_at=? WHERE request_id=? AND status<>?", attemptStatus, time.Now().UTC(), id, attemptFailedOver); err != nil {
		return err
	}
	return tx.Commit()
}

func insertLedger(ctx context.Context, tx *sql.Tx, tenant, kind string, amount int64, reference, reason string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO ledger_entries(id,tenant_id,kind,amount_micros,reference,reason,created_at) VALUES(?,?,?,?,?,?,?)", newID("led_"), tenant, kind, amount, reference, reason, time.Now().UTC())
	return dbError(err)
}
func (s *Store) Credit(ctx context.Context, tenantID string, amountMicros int64, reference, reason string) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.CreditTx(ctx, tx, tenantID, amountMicros, reference, reason); err != nil {
		return err
	}
	return tx.Commit()
}

// CreditTx locks the wallet and writes both its balance and immutable ledger
// entry. The caller must commit its payment/order state in this same transaction.
// Repeating a reference with the same credit is a no-op; changing the amount is
// rejected. References are scoped to a tenant and must be stable business IDs.
func (s *Store) CreditTx(ctx context.Context, tx *sql.Tx, tenantID string, amountMicros int64, reference, reason string) error {
	if amountMicros <= 0 || amountMicros > maxAmount || strings.TrimSpace(reference) == "" || len(reference) > 191 || strings.TrimSpace(reason) == "" || len(reason) > 512 {
		return errors.New("positive credit, business reference, and audit reason required")
	}
	var balance int64
	if err := tx.QueryRowContext(ctx, "SELECT balance_micros FROM wallets WHERE tenant_id=? FOR UPDATE", tenantID).Scan(&balance); err != nil {
		return dbError(err)
	}
	var oldAmount int64
	var oldKind string
	err := tx.QueryRowContext(ctx, "SELECT kind,amount_micros FROM ledger_entries WHERE tenant_id=? AND reference=?", tenantID, reference).Scan(&oldKind, &oldAmount)
	if err == nil {
		if oldKind == "credit" && oldAmount == amountMicros {
			return nil
		}
		return ErrConflict
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if balance > math.MaxInt64-amountMicros {
		return errors.New("wallet balance limit exceeded")
	}
	if err = insertLedger(ctx, tx, tenantID, "credit", amountMicros, reference, reason); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE wallets SET balance_micros=balance_micros+? WHERE tenant_id=?", amountMicros, tenantID)
	return err
}

// The gateway runs Recover every RecoverEvery, each run within RecoverTimeout.
const (
	RecoverEvery   = 15 * time.Second
	RecoverTimeout = 40 * time.Second
)

// reconciliationWindow is how long Recover leaves a request's reservations
// in place before it releases or bounds them.
const reconciliationWindow = 24 * time.Hour

// Recover releases customer reservations only after the published 24-hour
// reconciliation window. Unknown upstream costs remain held for operator
// reconciliation; late trustworthy usage can settle those costs with Settle.
// DeepSeek reports no late usage, so its unknown costs are then recorded as
// upper bounds (boundDeepSeekCosts), even when a hold could not be released,
// and also those a rolled-back gateway left pending.
func (s *Store) Recover(ctx context.Context) error {
	cutoff := time.Now().UTC().Add(-reconciliationWindow)
	released := s.releaseExpiredHolds(ctx, cutoff)
	rephased := s.rephaseRolledBackDeepSeekCosts(ctx, cutoff)
	bounded := s.boundDeepSeekCosts(ctx, cutoff)
	if released != nil || rephased != nil || bounded != nil {
		return errors.Join(released, rephased, bounded)
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<?", time.Now().UTC())
	return err
}

// requestIDs reads one column of request IDs.
func (s *Store) requestIDs(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	return ids, err
}

// releaseExpiredHolds releases the customer reservations older than the
// reconciliation window, oldest first, and stops at the first failure.
func (s *Store) releaseExpiredHolds(ctx context.Context, cutoff time.Time) error {
	ids, err := s.requestIDs(ctx, "SELECT id FROM requests WHERE (customer_hold_active=TRUE OR phase=?) AND created_at<? ORDER BY created_at LIMIT 500", usageOnlyPending, cutoff)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = s.recoverRequest(ctx, id, cutoff); err != nil {
			return err
		}
	}
	return nil
}

// deepSeekRephaseEvery paces rephaseRolledBackDeepSeekCosts.
const deepSeekRephaseEvery = time.Hour

// rephaseRolledBackDeepSeekCosts moves into cost_bounding the DeepSeek
// requests that a gateway without DeepSeek support (v0.1.33, during a
// rollback) recovered as any other request: customer hold released, cost
// held in cost_pending. boundDeepSeekCosts then bounds their costs. This
// release never leaves a DeepSeek request in cost_pending. The query reads
// every cost_pending row older than the window, OpenAI and Anthropic costs
// awaiting reconciliation included, so it runs on a gateway's first Recover
// and then hourly, or on the next Recover while batches come back full.
func (s *Store) rephaseRolledBackDeepSeekCosts(ctx context.Context, cutoff time.Time) error {
	now := time.Now()
	if last := s.deepSeekRephased.Load(); last != 0 && now.Sub(time.Unix(0, last)) < deepSeekRephaseEvery {
		return nil
	}
	ids, err := s.requestIDs(ctx, "SELECT id FROM requests WHERE phase='cost_pending' AND created_at<? AND customer_hold_active=FALSE AND cost_hold_active=TRUE AND JSON_UNQUOTE(JSON_EXTRACT(price_snapshot,'$.provider'))=? ORDER BY created_at LIMIT 500", cutoff, domain.VendorDeepSeek)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err = s.DB.ExecContext(ctx, "UPDATE requests SET phase=?,updated_at=? WHERE id=? AND phase='cost_pending' AND customer_hold_active=FALSE AND cost_hold_active=TRUE", costBounding, time.Now().UTC(), id); err != nil {
			return err
		}
	}
	if len(ids) < 500 {
		s.deepSeekRephased.Store(now.UnixNano())
	}
	return nil
}

// boundDeepSeekCosts records the upstream cost of DeepSeek requests whose
// usage will never be known (phase cost_bounding), once they are older than
// the reconciliation window: the upstream reservation, an upper bound of what
// DeepSeek billed, with usage.cost_basis "reservation_bound". It records half
// of it when the snapshot has a valid off-peak price, off-peak prices are not
// suspended, and the request lay wholly in DeepSeek's off-peak period, from
// its start to its settlement (or now, when the gateway never settled it).
// A row that cannot be bounded is logged and retried by a later sweep; it
// never stops the others. Only a failed read of the rows is returned.
func (s *Store) boundDeepSeekCosts(ctx context.Context, cutoff time.Time) error {
	ids, err := s.requestIDs(ctx, "SELECT id FROM requests WHERE phase=? AND created_at<? ORDER BY created_at LIMIT 500", costBounding, cutoff)
	if err != nil || len(ids) == 0 {
		return err
	}
	// A state that cannot be read counts as suspended, as in the relay.
	state, err := s.DeepSeekOffPeakState(ctx)
	suspended := err != nil || state.Suspended
	for _, id := range ids {
		if err := s.boundDeepSeekCost(ctx, id, cutoff, suspended); err != nil {
			slog.Warn("A DeepSeek upstream cost could not be bounded; it will be retried", "request_id", id, "error", err)
		}
	}
	return nil
}

func (s *Store) boundDeepSeekCost(ctx context.Context, id string, cutoff time.Time, offPeakSuspended bool) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var credential, phase string
	var customerHeld, costHeld bool
	var costReserved int64
	var created, updated time.Time
	var modelRaw []byte
	err = tx.QueryRowContext(ctx, "SELECT credential_id,phase,customer_hold_active,cost_hold_active,cost_reserved_micros,created_at,updated_at,price_snapshot FROM requests WHERE id=? FOR UPDATE", id).Scan(&credential, &phase, &customerHeld, &costHeld, &costReserved, &created, &updated, &modelRaw)
	if err != nil {
		return dbError(err)
	}
	// Late usage or another pod may have settled it meanwhile.
	if phase != costBounding || !created.Before(cutoff) {
		return tx.Commit()
	}
	if customerHeld || !costHeld {
		return errors.New("DeepSeek cost bounding invariant violated")
	}
	var model domain.Model
	if err = json.Unmarshal(modelRaw, &model); err != nil {
		return err
	}
	if !model.IsDeepSeek() || model.EffectiveBillingMode() != domain.BillingMetered {
		return errors.New("only metered DeepSeek costs are bounded")
	}
	cost := costReserved
	if model.OffPeak != nil && domain.CheckOffPeak(model) == nil && !offPeakSuspended && domain.DeepSeekPricePeriod(created, updated) == domain.PricePeriodOffPeak {
		// Every off-peak rate is at most half its peak rate, which the
		// reservation used.
		cost = (costReserved + 1) / 2
	}
	var held, spent int64
	if err = tx.QueryRowContext(ctx, "SELECT held_micros,spent_micros FROM credentials WHERE id=? FOR UPDATE", credential).Scan(&held, &spent); err != nil {
		return dbError(err)
	}
	if held < costReserved || spent > math.MaxInt64-cost {
		return errors.New("upstream reservation invariant violated")
	}
	now := time.Now().UTC()
	if _, err = tx.ExecContext(ctx, "UPDATE credentials SET held_micros=held_micros-?,spent_micros=spent_micros+? WHERE id=?", costReserved, cost, credential); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE requests SET phase='settled',cost_hold_active=FALSE,cost_micros=?,usage_json=JSON_SET(usage_json,'$.cost_basis',?),updated_at=? WHERE id=?", cost, domain.CostBasisReservation, now, id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE attempts SET status='cost_bounded',cost_micros=?,updated_at=? WHERE request_id=? AND status<>?", cost, now, id, attemptFailedOver); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) recoverRequest(ctx context.Context, id string, cutoff time.Time) error {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tenant string
	var reserved int64
	var active, costActive bool
	var created time.Time
	var oldPhase string
	var modelRaw []byte
	err = tx.QueryRowContext(ctx, "SELECT tenant_id,reserved_micros,customer_hold_active,cost_hold_active,created_at,phase,price_snapshot FROM requests WHERE id=? FOR UPDATE", id).Scan(&tenant, &reserved, &active, &costActive, &created, &oldPhase, &modelRaw)
	if err != nil {
		return dbError(err)
	}
	if !created.Before(cutoff) {
		return tx.Commit()
	}
	var model domain.Model
	if err = json.Unmarshal(modelRaw, &model); err != nil {
		return err
	}
	if model.EffectiveBillingMode() == domain.BillingUsageOnly {
		if active || costActive || reserved != 0 {
			return errors.New("usage-only monetary state invariant violated")
		}
		if oldPhase != usageOnlyPending {
			return tx.Commit()
		}
		_, err = tx.ExecContext(ctx, "UPDATE requests SET status=CASE WHEN status IN ('in_progress','unknown','pending_usage') THEN 'usage_unavailable' ELSE status END,phase=?,error_code=CASE WHEN error_code='' THEN 'reconciliation_expired' ELSE error_code END,updated_at=? WHERE id=?", usageOnlyExpired, time.Now().UTC(), id)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE attempts SET status='usage_unavailable',updated_at=? WHERE request_id=? AND status<>?", time.Now().UTC(), id, attemptFailedOver); err != nil {
			return err
		}
		return tx.Commit()
	}
	if model.EffectiveBillingMode() != domain.BillingMetered {
		return errors.New("invalid billing mode in request snapshot")
	}
	if !active {
		return tx.Commit()
	}
	var held int64
	if err = tx.QueryRowContext(ctx, "SELECT held_micros FROM wallets WHERE tenant_id=? FOR UPDATE", tenant).Scan(&held); err != nil {
		return dbError(err)
	}
	if held < reserved {
		return errors.New("wallet reservation invariant violated")
	}
	_, err = tx.ExecContext(ctx, "UPDATE wallets SET held_micros=held_micros-? WHERE tenant_id=?", reserved, tenant)
	if err != nil {
		return err
	}
	if err = insertLedger(ctx, tx, tenant, "charge", 0, "request:"+id, "Unconfirmed usage released after 24 hours; no customer charge"); err != nil {
		return err
	}
	phase := "settled"
	if costActive {
		phase = "cost_pending"
		if model.IsDeepSeek() {
			phase = costBounding
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE requests SET status='usage_unavailable',phase=?,customer_hold_active=FALSE,charge_micros=0,error_code='reconciliation_expired',updated_at=? WHERE id=?", phase, time.Now().UTC(), id)
	if err != nil {
		return err
	}
	if costActive {
		if _, err = tx.ExecContext(ctx, "UPDATE attempts SET status='pending_usage',updated_at=? WHERE request_id=? AND status<>?", time.Now().UTC(), id, attemptFailedOver); err != nil {
			return err
		}
	}
	return tx.Commit()
}
