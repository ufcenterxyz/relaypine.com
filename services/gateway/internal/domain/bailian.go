package domain

import "regexp"

// Bailian is an explicit, Anthropic-only endpoint preset. It is not a model
// provider, a general Claude host, or a DeepSeek official account.
const (
	VendorBailian  = "bailian"
	FlashID        = "deepseek-flash"
	BailianFlashID = "deepseek-v4.1-flash-1017"
)

// Match the entire canonical base, not just a DNS suffix. In particular
// coding plans, trial hosts, alternate regions, ports and URL escapes fail.
var beijingBase = regexp.MustCompile(`^https://ws-[a-z0-9]{1,60}\.cn-beijing\.maas\.aliyuncs\.com/apps/anthropic$`)

func (e Endpoint) IsBailianFlash() bool {
	return e.Provider == VendorBailian && e.Role == "" && e.Vendor == "" &&
		e.AuthMode == "bearer" && beijingBase.MatchString(e.BaseURL) &&
		len(e.Models) == 1 && e.Models[0] == FlashID
}

func (m Model) IsDeepSeekFlash() bool {
	return m.IsDeepSeek() && m.ID == FlashID && m.UpstreamModel == FlashID &&
		(m.PricingReference == nil || RefVendor(m) == VendorDeepSeek && m.PricingReference.Model == FlashID)
}
