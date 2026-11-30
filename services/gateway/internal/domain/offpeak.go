package domain

import (
	"errors"
	"time"
)

// OffPeakScheduleDeepSeek names DeepSeek's time-of-day price schedule as its
// price page states it: off-peak rates are half the peak rates, and peak hours
// are 01:00-04:00 and 06:00-10:00 UTC, Monday to Friday, except Chinese public
// holidays (DeepSeekPricePeriod). A price under any other schedule is refused.
// https://api-docs.deepseek.com/quick_start/pricing
const OffPeakScheduleDeepSeek = "deepseek_2026_08"

// Price periods of a request to a model with an off-peak price
// (Usage.PricePeriod).
const (
	PricePeriodPeak    = "peak"
	PricePeriodOffPeak = "off_peak"
)

// DeepSeekOffPeakSettingID is the settings row that holds the OffPeakState.
const DeepSeekOffPeakSettingID = "deepseek_offpeak"

// OffPeakState is the verdict of the gateway's check that DeepSeek's price
// page still states the off-peak prices and schedule the models carry. While
// Suspended, DeepSeek models settle at their standard (peak) rates. A missing
// state is not suspended.
type OffPeakState struct {
	Suspended bool      `json:"suspended"`
	Reason    string    `json:"reason,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

// OffPeakPrice is DeepSeek's published off-peak price for one model. Its sales
// and cost rates are micro-USD per one million tokens and replace the
// standard rates, which are DeepSeek's peak rates, for a request settled in
// the off-peak period. It comes only from DeepSeek's official price page with
// the model's reference price, never from a client. Holds always use the
// standard rates, which no off-peak rate exceeds.
type OffPeakPrice struct {
	Schedule           string `json:"schedule"`
	InputRate          int64  `json:"input_rate"`
	OutputRate         int64  `json:"output_rate"`
	CachedRate         int64  `json:"cached_rate"`
	CacheWriteRate     int64  `json:"cache_write_rate"`
	CostInputRate      int64  `json:"cost_input_rate"`
	CostOutputRate     int64  `json:"cost_output_rate"`
	CostCachedRate     int64  `json:"cost_cached_rate"`
	CostCacheWriteRate int64  `json:"cost_cache_write_rate"`
}

// OffPeakRates lists the eight off-peak sales and cost rates in field order,
// or nil without an off-peak price.
func (m Model) OffPeakRates() []int64 {
	o := m.OffPeak
	if o == nil {
		return nil
	}
	return []int64{o.InputRate, o.OutputRate, o.CachedRate, o.CacheWriteRate, o.CostInputRate, o.CostOutputRate, o.CostCachedRate, o.CostCacheWriteRate}
}

// OffPeakPriced returns the model priced at its off-peak rates, which replace
// all eight standard sales and cost rates; the result has no off-peak price of
// its own. Long context and Flex prices are left alone: DeepSeek models have
// neither (CheckOffPeak). A model without an off-peak price is returned as is.
func (m Model) OffPeakPriced() Model {
	o := m.OffPeak
	if o == nil {
		return m
	}
	m.InputRate, m.OutputRate, m.CachedRate, m.CacheWriteRate = o.InputRate, o.OutputRate, o.CachedRate, o.CacheWriteRate
	m.CostInputRate, m.CostOutputRate, m.CostCachedRate, m.CostCacheWriteRate = o.CostInputRate, o.CostOutputRate, o.CostCachedRate, o.CostCacheWriteRate
	m.OffPeak = nil
	return m
}

// CheckOffPeak validates a model's off-peak price. Only metered DeepSeek
// models with DeepSeek's official reference price have one, under DeepSeek's
// schedule, and never together with long context or Flex prices. It needs
// positive input and output rates on both the sales and the cost side, and no
// rate below zero or above the standard rate it replaces, so a hold taken at
// the standard rates covers either period.
func CheckOffPeak(m Model) error {
	o := m.OffPeak
	if o == nil {
		return nil
	}
	if o.Schedule != OffPeakScheduleDeepSeek {
		return errors.New("off-peak prices need DeepSeek's published schedule")
	}
	if !m.IsDeepSeek() || m.IsImage() || m.EffectiveBillingMode() != BillingMetered {
		return errors.New("only metered DeepSeek models have off-peak prices")
	}
	if m.PricingReference == nil || RefVendor(m) != VendorDeepSeek {
		return errors.New("off-peak prices come only with DeepSeek's official reference price")
	}
	if m.LongContext != nil || m.Flex != nil {
		return errors.New("a model with off-peak prices cannot have long context or Flex prices")
	}
	if o.InputRate <= 0 || o.OutputRate <= 0 || o.CostInputRate <= 0 || o.CostOutputRate <= 0 {
		return errors.New("off-peak prices need positive sales and upstream input and output rates")
	}
	standard := []int64{m.InputRate, m.OutputRate, m.CachedRate, m.CacheWriteRate, m.CostInputRate, m.CostOutputRate, m.CostCachedRate, m.CostCacheWriteRate}
	for i, rate := range m.OffPeakRates() {
		if rate < 0 || rate > standard[i] {
			return errors.New("off-peak rates cannot be negative or higher than the standard rates")
		}
	}
	return nil
}
