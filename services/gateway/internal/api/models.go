package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"relaypine.com/gateway/internal/domain"
	"relaypine.com/gateway/internal/store"
)

type modelInputProblem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Single-model editing and batch imports share the same public configuration
// bounds. Missing billing mode is always metered for existing API clients.
func validateModelInput(m *domain.Model) *modelInputProblem {
	m.BillingMode = m.EffectiveBillingMode()
	m.Kind = domain.ModelKindFor(m.Provider, m.UpstreamModel)
	if !nameOK(m.ID) || len(m.ID) > 64 || !nameOK(m.Name) || !validProvider(m.Provider) || !nameOK(m.UpstreamModel) {
		return &modelInputProblem{"invalid_model", "Enter a model ID, provider and output cap between 1 and 65,536."}
	}
	if m.IsDeepSeek() {
		if problem := validateDeepSeekModelInput(m); problem != nil {
			return problem
		}
	} else if m.MaxOutputTokens < 1 || m.MaxOutputTokens > 65536 {
		return &modelInputProblem{"invalid_model", "Enter a model ID, provider and output cap between 1 and 65,536."}
	} else if m.OutputLimit != 0 || m.ContextWindow != 0 || len(m.InputModalities) != 0 || m.DefaultThinking != "" {
		return &modelInputProblem{"invalid_model", "Only DeepSeek models have an upstream output limit, a context window, input modalities or a default thinking mode."}
	}
	if m.BillingMode != domain.BillingMetered && m.BillingMode != domain.BillingUsageOnly {
		return &modelInputProblem{"invalid_billing_mode", "Choose metered or usage-only billing for this model."}
	}
	if !m.IsImage() {
		m.ImageInputRate, m.ImageOutputRate, m.CostImageInputRate, m.CostImageOutputRate = 0, 0, 0, 0
	} else {
		m.LongContext = nil
		m.Flex = nil
	}
	for _, rate := range append(append(append([]int64{m.InputRate, m.OutputRate, m.CachedRate, m.CacheWriteRate, m.CostInputRate, m.CostOutputRate, m.CostCachedRate, m.CostCacheWriteRate}, m.ImageRates()...), m.LongContextRates()...), m.FlexRates()...) {
		if rate < 0 || rate > 1000000000 {
			return &modelInputProblem{"invalid_price", "Rates must be between 0 and $1,000 per million tokens."}
		}
		if m.BillingMode == domain.BillingUsageOnly && rate != 0 {
			return &modelInputProblem{"invalid_price", "Usage-only models must have zero sales and upstream cost rates."}
		}
	}
	if m.BillingMode == domain.BillingMetered && m.Enabled && m.IsImage() && (m.InputRate == 0 || m.ImageInputRate == 0 || m.ImageOutputRate == 0 || m.CostInputRate == 0 || m.CostImageInputRate == 0 || m.CostImageOutputRate == 0) {
		return &modelInputProblem{"invalid_price", "Enabled image models require positive text input, image input and image output rates for both sales and upstream cost."}
	}
	if m.BillingMode == domain.BillingMetered && m.Enabled && !m.IsImage() && (m.InputRate == 0 || m.OutputRate == 0 || m.CostInputRate == 0 || m.CostOutputRate == 0) {
		return &modelInputProblem{"invalid_price", "Enabled metered models require positive input and output rates for both sales and upstream cost."}
	}
	if m.LongContext != nil && domain.CheckLongContext(*m) != nil {
		return &modelInputProblem{"invalid_price", "Long context prices need a threshold between 1 and 100,000,000 input tokens, positive input and output rates for both sales and upstream cost, and no rate below the standard rate. Usage-only models have none."}
	}
	if m.Enabled && m.BillingMode == domain.BillingUsageOnly {
		return &modelInputProblem{"invalid_price", "Enabled models must have metered prices so usage deducts from the customer's balance."}
	}
	return nil
}

// validateDeepSeekModelInput checks the rules of DeepSeek models: a
// deepseek-* upstream ID, an ID and name that do not name another vendor's
// model, DeepSeek's limits, an output cap up to the model's effective output
// limit (at least 393,216), and no long context price, which DeepSeek does not
// publish.
func validateDeepSeekModelInput(m *domain.Model) *modelInputProblem {
	if !domain.DeepSeekModelID(m.UpstreamModel) {
		return &modelInputProblem{"invalid_model", "DeepSeek models need an upstream model ID that starts with deepseek-."}
	}
	if domain.VendorNamedID(m.ID) || domain.VendorNamedID(m.Name) {
		return &modelInputProblem{"model_vendor_name_mismatch", "A model ID must not name another vendor's model."}
	}
	if m.OutputLimit < 0 || m.OutputLimit > 1000000 {
		return &modelInputProblem{"invalid_model", "Enter an upstream output limit between 0 and 1,000,000 tokens."}
	}
	if m.ContextWindow < 0 || m.ContextWindow > 100000000 {
		return &modelInputProblem{"invalid_model", "Enter a context window between 0 and 100,000,000 tokens."}
	}
	seen := map[string]bool{}
	for _, v := range m.InputModalities {
		if v != "text" && v != "image" || seen[v] {
			return &modelInputProblem{"invalid_model", "Input modalities can be text and image, each once."}
		}
		seen[v] = true
	}
	if domain.CheckDefaultThinking(*m) != nil {
		return &modelInputProblem{"invalid_model", `Set the default thinking mode to "disabled", or leave it empty.`}
	}
	if limit := m.EffectiveOutputLimit(); m.MaxOutputTokens < 1 || m.MaxOutputTokens > limit {
		return &modelInputProblem{"invalid_model", "Enter a model ID, provider and an output cap between 1 and " + formatTokens(limit) + "."}
	}
	if m.LongContext != nil {
		return &modelInputProblem{"invalid_price", "DeepSeek models have no long context price."}
	}
	return nil
}

// formatTokens writes a token count with thousands separators.
func formatTokens(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

// The console dispatcher enforces an authenticated administrator, exact Origin,
// and POST before reaching this route. Imports never update existing models.
func (s *Server) importModels(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Models    []domain.Model `json:"models"`
		PreviewID string         `json:"preview_id"`
		ModelIDs  []string       `json:"model_ids"`
	}
	if read(r, &input) != nil || len(input.Models) > store.MaxModelImportItems || (input.PreviewID != "" && len(input.Models) > 0) {
		fail(w, 400, "invalid_model_batch", "Choose a price preview or a manually priced batch.")
		return
	}
	if input.PreviewID != "" {
		_, models, err := s.selectedPricePreview(r, input.PreviewID, "import", input.ModelIDs)
		if err != nil {
			fail(w, 409, "price_preview_expired", "Refresh reference prices and review the import again.")
			return
		}
		input.Models = models
	} else {
		// Only explicit manual rates can bypass reference lookup; never trust client
		// claims about an official source or enable an unpriced model. Flex and
		// off-peak prices are official only with their reference.
		for i := range input.Models {
			input.Models[i].PricingReference = nil
			input.Models[i].PricingNote = ""
			input.Models[i].Flex = nil
			input.Models[i].OffPeak = nil
			input.Models[i].Protocols = nil
		}
	}
	if len(input.Models) == 0 || len(input.Models) > store.MaxModelImportItems {
		fail(w, 400, "invalid_model_batch", "Choose between 1 and 400 models to import in one request.")
		return
	}
	type itemProblem struct {
		Index int    `json:"index"`
		ID    string `json:"id"`
		modelInputProblem
	}
	problems := []itemProblem{}
	seen := make(map[string]bool, len(input.Models))
	for i := range input.Models {
		m := &input.Models[i]
		if problem := validateModelInput(m); problem != nil {
			problems = append(problems, itemProblem{i, m.ID, *problem})
		}
		if seen[m.ID] {
			problems = append(problems, itemProblem{i, m.ID, modelInputProblem{"duplicate_model", "Each model ID must appear only once in an import."}})
		}
		seen[m.ID] = true
	}
	if len(problems) > 0 {
		write(w, 400, map[string]any{"error": map[string]any{
			"code": "invalid_model_batch", "message": fmt.Sprintf("Model %d: %s No models were imported.", problems[0].Index+1, problems[0].Message), "items": problems,
		}})
		return
	}
	result, err := s.Store.CreateModels(r.Context(), input.Models)
	if err != nil {
		if errors.Is(err, store.ErrInvalidModelBatch) {
			fail(w, 400, "invalid_model_batch", "Review the selected models and try again. No models were imported.")
			return
		}
		// A commit acknowledgement can be lost after the commit succeeded. Never
		// claim that nothing was saved: an identical retry safely skips those IDs.
		w.Header().Set("Retry-After", "1")
		fail(w, 503, "model_import_unavailable", "Import could not be confirmed. Retry safely; existing models will be skipped.")
		return
	}
	write(w, 200, result)
}
