package relay

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const maxAnthropicBetaBytes = 1024
const maxAnthropicBetas = 16

// anthropicBetas is a parsed anthropic-beta header.
type anthropicBetas struct {
	// forward lists the supported flags, comma-separated, as they are sent to
	// Anthropic.
	forward string
	// unsupported refuses the first flag outside the allowlist, when no part
	// of the header before it was malformed. A model whose upstream receives
	// the flags refuses the request with it.
	unsupported error
	// malformed refuses the first malformed part of the header after an
	// unsupported flag. A model whose upstream never receives the flags
	// refuses the request with it.
	malformed error
}

// anthropicBetaHeader is the header as forwarded to Anthropic, or the refusal
// of the request.
func anthropicBetaHeader(header http.Header) (string, error) {
	betas, err := parseAnthropicBeta(header)
	if err == nil {
		err = betas.unsupported
	}
	if err != nil {
		return "", err
	}
	return betas.forward, nil
}

// parseAnthropicBeta reads the anthropic-beta header in order. A malformed
// part met before any unsupported flag refuses every request, which is the
// error it returns. Beta capabilities can change the model, price or number of
// inference runs, so only flags covered by our text/function-tool validation
// and metering are forwarded, and an unsupported one is refused explicitly
// instead of silently losing it. A model whose upstream never sees the header
// (DeepSeek) needs only a well-formed one.
func parseAnthropicBeta(header http.Header) (anthropicBetas, error) {
	var out anthropicBetas
	values := header.Values("Anthropic-Beta")
	if len(values) == 0 {
		return out, nil
	}
	refuse := func(err error) (anthropicBetas, error) {
		if out.unsupported == nil {
			return anthropicBetas{}, err
		}
		out.malformed = err
		return out, nil
	}
	if len(values) > maxAnthropicBetas {
		return refuse(errors.New("too many anthropic-beta features"))
	}
	bytes, count := len(values)-1, 0
	seen := make(map[string]bool)
	betas := make([]string, 0, len(values))
	for _, value := range values {
		bytes += len(value)
		if bytes > maxAnthropicBetaBytes {
			return refuse(errors.New("anthropic-beta header exceeds 1024 bytes"))
		}
		for _, field := range strings.Split(value, ",") {
			count++
			if count > maxAnthropicBetas {
				return refuse(errors.New("too many anthropic-beta features"))
			}
			beta := strings.Trim(field, " \t")
			// Claude 4.5 references price every prompt at the standard
			// rates because their window stays at 200K tokens. Forwarding
			// a 1M context beta would need a long context price first.
			switch beta {
			case "task-budgets-2026-03-13", "thinking-display-updates-2026-08-18", "thinking-binding-controls-2026-08-01",
				"interleaved-thinking-2025-05-14", "fine-grained-tool-streaming-2025-05-14":
				if !seen[beta] {
					seen[beta] = true
					betas = append(betas, beta)
				}
			case "":
				return refuse(errors.New("anthropic-beta must contain nonempty comma-separated feature names"))
			default:
				if strings.HasPrefix(beta, "server-side-fallback-") {
					return refuse(errors.New("server-side model fallbacks are not supported; send a separate request for each authorized model"))
				}
				if out.unsupported == nil {
					out.unsupported = fmt.Errorf("unsupported anthropic-beta feature: %q", beta)
				}
			}
		}
	}
	out.forward = strings.Join(betas, ",")
	return out, nil
}
