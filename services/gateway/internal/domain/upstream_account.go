package domain

// UpstreamAccount groups operator records. Membership, plans and metering
// describe a vendor account and have no effect on relay or wallet decisions.
type UpstreamAccount struct {
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	Vendor     string                  `json:"vendor"`
	Kind       string                  `json:"kind"`
	Metered    bool                    `json:"metered"`
	Discovered bool                    `json:"discovered"`
	PlanIDs    []string                `json:"plan_ids"`
	Members    []UpstreamAccountMember `json:"members"`
}

type UpstreamAccountMember struct {
	CredentialID string `json:"credential_id"`
	ProjectRef   string `json:"project_ref"`
}

// UpstreamAccountVendor keeps compatible hosts separate even when they speak
// an official vendor's protocol. Official is a derived display field.
func (e Endpoint) UpstreamAccountVendor() string {
	if e.IsBackup() {
		return e.Vendor
	}
	if official := e.OfficialVendor(); official != "" {
		return official
	}
	return "custom:" + e.ID
}
