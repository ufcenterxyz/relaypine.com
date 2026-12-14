package relay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"relaypine.com/gateway/internal/domain"
)

const (
	defaultFlashWait = 180 * time.Second
	flashFailureGap  = 75 * time.Second
	flashProofAge    = 15 * time.Second
)

var errAffinityUnavailable = errors.New("session affinity is unavailable")

// Routing headers are consumed locally on Anthropic Flash only. Waiting is
// measured across observed failures. There is no sleeping request or saved
// per-credential timeout configuration.
func (h *Handler) configureFlash(p *plan, header http.Header) error {
	values := header.Values("X-Relaypine-Sticky")
	if len(values) == 0 {
		return nil
	}
	if len(values) != 1 {
		return errors.New("send X-Relaypine-Sticky once")
	}
	switch strings.ToLower(strings.TrimSpace(values[0])) {
	case "false":
		return nil
	case "true":
	default:
		return errors.New("X-Relaypine-Sticky must be true or false")
	}
	wait := defaultFlashWait
	if v := header.Values("X-Relaypine-Sticky-Max-Wait-Seconds"); len(v) > 0 {
		n, err := strconv.ParseUint(strings.TrimSpace(v[0]), 10, 16)
		if len(v) != 1 || err != nil || n > 3600 {
			return errors.New("X-Relaypine-Sticky-Max-Wait-Seconds must be one integer from 0 to 3600")
		}
		wait = time.Duration(n) * time.Second
	}
	key := flashSession(h.identityKey, p.key, header, p.clientUser)
	if h.affinity == nil || key == "" {
		return errAffinityUnavailable
	}
	p.pin = &flashPin{key: key, wait: wait}
	return nil
}

// A request-local view of the shared pin. Changing it requires a Redis CAS
// after admission but before sending headers. Only one concurrent first
// request can choose the supplier. A racing request fails closed.
type flashPin struct {
	wait                    time.Duration
	key, raw, vendor, route string
	proof                   string
	budgetSpent             bool
	first                   bool
	skipFailed              bool
}

func flashHealth(route string) string { return "relay:flash:health:" + route }

func (h *Handler) loadFlash(ctx context.Context, p *flashPin, endpoints []domain.Endpoint, credentials []domain.Credential) error {
	if p == nil {
		return nil
	}
	raw, err := h.affinity.Get(ctx, p.key).Result()
	if errors.Is(err, redis.Nil) {
		p.first = true
		return nil
	}
	if err != nil {
		return err
	}
	p.raw = raw
	vendor, route, tagged := strings.Cut(raw, "|")
	if !tagged {
		route = raw
		vendor = ""
	} // route-only pins from v0.1.41 and v0.1.42
	p.route, p.vendor = route, vendor
	active := false
	for _, cred := range credentials {
		if redisKey(cred.EndpointID+"\x00"+cred.ID) != route {
			continue
		}
		// A reservation or a request larger than the remaining balance is not
		// evidence that the credential's monetary budget has been spent.
		p.budgetSpent = cred.BudgetMicros > 0 && cred.SpentMicros >= cred.BudgetMicros
		for _, e := range endpoints {
			if e.ID == cred.EndpointID {
				p.vendor = e.Provider
				active = cred.Enabled && e.Enabled && cred.Secret != ""
				break
			}
		}
		break
	}
	if p.vendor == "" {
		p.vendor = "unavailable"
	}
	proof, err := verifiedFlashFailure.Run(ctx, h.affinity, []string{flashHealth(route)}, h.flashNow(), p.wait.Milliseconds(), flashProofAge.Milliseconds()).Text()
	if err != nil {
		return err
	}
	if proof != "" {
		p.proof = proof
		p.skipFailed = true
	}
	if !active && !p.budgetSpent && p.proof == "" {
		// A freshly observed disabled or removed route is also evidence. Mere
		// cooldown, exhaustion of slots, or skipped requests never enter here.
		p.proof = h.flashFailure(ctx, p, false)
	}
	return nil
}

func (p *flashPin) bound() bool { return p != nil && p.vendor != "" }
func (p *flashPin) permits(c candidate) bool {
	if p != nil && p.skipFailed && flashRoute(c) == p.route {
		return false
	}
	return !p.bound() || p.wait == 0 || c.endpoint.Provider == p.vendor || p.budgetSpent || p.proof != ""
}

// Redis time gives all gateway replicas the same clock. The test clock can
// advance it deterministically. A gap expires the entire streak. The token is
// unique to this observation so a concurrent recovery invalidates a pending
// switch. An idle client cannot authorize a switch by merely waiting.
const flashRedisTime = `
local now=tonumber(ARGV[1])
if now==0 then
 local stamp=redis.call("TIME")
 now=tonumber(stamp[1])*1000+math.floor(tonumber(stamp[2])/1000)
end
`

// A timed-out inference must not be replayed. A subsequent request can use
// its confirmed outage for a short time, subject to the same recovery fence.
var verifiedFlashFailure = redis.NewScript(flashRedisTime + `
local old=redis.call("GET",KEYS[1]) or ""
if string.sub(old,1,6)=="funds:" then return old end
local start,last=string.match(old,"^(%d+):(%d+):")
if not last then return "" end
local age=now-tonumber(last)
if age>=0 and age<=tonumber(ARGV[3]) and tonumber(last)-tonumber(start)>=tonumber(ARGV[2]) then return old end
return ""
`)

var observeFlashFailure = redis.NewScript(flashRedisTime + `
local gap=tonumber(ARGV[2])
local old=redis.call("GET",KEYS[1]) or ""
if ARGV[4]=="1" then
 local token="funds:"..ARGV[5]
 redis.call("SET",KEYS[1],token,"EX",300)
 return token
end
if string.sub(old,1,6)=="funds:" then return old end
local start,last=string.match(old,"^(%d+):(%d+):")
start=tonumber(start)
last=tonumber(last)
if not last or now<last or now-last>gap then start=now end
local next=tostring(start)..":"..tostring(now)..":"..ARGV[5]
redis.call("SET",KEYS[1],next,"PX",gap+1)
if now-start>=tonumber(ARGV[3]) then return next end
return ""
`)

func (h *Handler) flashNow() int64 {
	if h.now != nil {
		return h.clock().UnixMilli()
	}
	return 0
}

func (h *Handler) flashFailure(ctx context.Context, p *flashPin, exhausted bool) string {
	proof, err := observeFlashFailure.Run(ctx, h.affinity, []string{flashHealth(p.route)}, h.flashNow(), flashFailureGap.Milliseconds(), p.wait.Milliseconds(), exhausted, requestID()).Text()
	if err != nil {
		return ""
	}
	return proof
}

// Verify both the original binding and any outage evidence in the same
// transaction that commits the replacement. Never override a newer pin.
var commitFlashPin = redis.NewScript(flashRedisTime + `
local current=redis.call("GET",KEYS[1]) or ""
if current==ARGV[3] then
 redis.call("PEXPIRE",KEYS[1],ARGV[4])
 return 1
end
if current~=ARGV[2] then return 0 end
local proof=ARGV[5]
if proof~="" then
 if redis.call("GET",KEYS[2])~=proof then return 0 end
 if string.sub(proof,1,6)~="funds:" then
  local last=tonumber(string.match(proof,"^%d+:(%d+):"))
  if not last or now<last or now-last>tonumber(ARGV[6]) then return 0 end
 end
end
redis.call("SET",KEYS[1],ARGV[3],"PX",ARGV[4])
return 1
`)

func (h *Handler) admitFlash(ctx context.Context, p *flashPin, c candidate) bool {
	if p == nil {
		return true
	}
	if !p.permits(c) {
		return false
	}
	route := flashRoute(c)
	next := c.endpoint.Provider + "|" + route
	proof := ""
	if p.bound() && c.endpoint.Provider != p.vendor && !p.budgetSpent {
		proof = p.proof
	}
	ok, err := commitFlashPin.Run(ctx, h.affinity, []string{p.key, flashHealth(p.route)}, h.flashNow(), p.raw, next, flashAffinityTTL.Milliseconds(), proof, flashProofAge.Milliseconds()).Int()
	if err != nil || ok != 1 {
		return false
	}
	p.raw, p.vendor, p.route = next, c.endpoint.Provider, route
	p.proof, p.budgetSpent, p.skipFailed = "", false, false
	return true
}

func (h *Handler) observeFlash(ctx context.Context, p *flashPin, a attempt) {
	if p == nil || ctx.Err() != nil {
		return
	}
	s := a.settlement
	if s.Status == "completed" {
		_ = h.affinity.Del(ctx, flashHealth(p.route)).Err()
		return
	}
	// Invalid client input, shared limits and local configuration errors are
	// never evidence of a failing supplier.
	switch s.ErrorCode {
	case "upstream_transport", "upstream_timeout", "upstream_stream_incomplete", "upstream_stalled":
	default:
		status, err := strconv.Atoi(strings.TrimPrefix(s.ErrorCode, "upstream_"))
		if !a.retry || err != nil || !unavailableStatus(status) {
			return
		}
	}
	proof := h.flashFailure(ctx, p, a.exhausted)
	if !p.first || a.exhausted {
		p.proof = proof
	}
}

// Only documented monetary refusals qualify. Neither text matching nor an
// ordinary workspace/quota, authentication or permission error is enough.
func flashOutOfFunds(c candidate, status int, raw []byte) bool {
	if c.endpoint.Provider == domain.VendorDeepSeek {
		return status == http.StatusPaymentRequired
	}
	if c.endpoint.Provider != domain.VendorBailian || (status != http.StatusForbidden && status != http.StatusPaymentRequired) {
		return false
	}
	var body struct {
		Code  string `json:"code"`
		Error struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return false
	}
	return body.Code == "Arrearage" || body.Error.Code == "Arrearage" || body.Error.Type == "Arrearage"
}

func flashRetry(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "5")
	fail(w, http.StatusServiceUnavailable, "upstream_unavailable", "The session's upstream is temporarily unavailable. Retry shortly.")
}
