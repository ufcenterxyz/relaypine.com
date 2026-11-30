package relay

import (
	"testing"

	"relaypine.com/gateway/internal/domain"
)

// UseTargets points endpoints at test servers: f returns the base URL and
// authentication mode of an endpoint for a client protocol, in place of
// domain.Endpoint.Target. Tests in other packages use it to reach vendor
// presets, whose addresses are constants. It panics outside `go test`, so a
// production binary can never send upstream traffic elsewhere.
func (h *Handler) UseTargets(f func(domain.Endpoint, string) (string, string)) {
	if !testing.Testing() {
		panic("relay: UseTargets is available only in tests")
	}
	h.target = f
}
