package store

import (
	"context"
	"time"
)

type CredentialUsageReport struct {
	From  time.Time             `json:"from"`
	Until time.Time             `json:"until"`
	Items []CredentialUsageItem `json:"items"`
}

type CredentialUsageItem struct {
	CredentialID  string `json:"credential_id"`
	Completed     int64  `json:"completed"`
	Successful    int64  `json:"successful"`
	UnknownUsage  int64  `json:"unknown_usage"`
	Tokens        int64  `json:"tokens"`
	CostMicros    int64  `json:"cost_micros"`
	BoundedMicros int64  `json:"bounded_micros"`
	PendingCost   int64  `json:"pending_cost"`
	Untracked     int64  `json:"untracked"`
	FailedOver    int64  `json:"failed_over"`
}

// Attribute a request once to its final credential. Aggregate earlier attempts
// independently so retries never multiply tokens or recorded cost. One statement
// gives a consistent snapshot and never selects secrets, payloads or tenant data.
const credentialUsageSQL = `
SELECT /*+ MAX_EXECUTION_TIME(4500) */ c.id,
 COALESCE(u.completed,0), COALESCE(u.successful,0), COALESCE(u.unknown_usage,0),
 COALESCE(u.tokens,0), COALESCE(u.measured,0), COALESCE(u.bounded,0),
 COALESCE(u.pending,0), COALESCE(u.untracked,0), COALESCE(a.switched,0)
FROM credentials c
LEFT JOIN (
 SELECT credential_id,COUNT(*) completed,
  SUM(status IN ('success','completed') AND error_code='') successful,
  SUM(NOT known_usage) unknown_usage,
  SUM(IF(known_usage,
    COALESCE(CAST(usage_json->>'$.input_tokens' AS SIGNED),0) +
    COALESCE(CAST(usage_json->>'$.output_tokens' AS SIGNED),0) +
    COALESCE(CAST(usage_json->>'$.cached_tokens' AS SIGNED),0) +
    COALESCE(CAST(usage_json->>'$.cache_write_tokens' AS SIGNED),0) +
    COALESCE(CAST(usage_json->>'$.image_text_tokens' AS SIGNED),0) +
    COALESCE(CAST(usage_json->>'$.image_input_tokens' AS SIGNED),0) +
    COALESCE(CAST(usage_json->>'$.image_output_tokens' AS SIGNED),0),0)) tokens,
  SUM(IF(cost_state='recorded',cost_micros,0)) measured,
  SUM(IF(cost_state='bounded',cost_micros,0)) bounded,
  SUM(cost_state='pending') pending, SUM(cost_state='untracked') untracked
 FROM (
  SELECT credential_id,status,error_code,usage_json,cost_micros,
    COALESCE(usage_json->>'$.known','false')='true' AS known_usage,
    CASE
     WHEN price_snapshot->>'$.billing_mode'='usage_only' THEN 'untracked'
     WHEN cost_hold_active OR COALESCE(price_snapshot->>'$.billing_mode','') NOT IN ('','metered') THEN 'pending'
     WHEN COALESCE(usage_json->>'$.cost_basis','')<>'' THEN 'bounded'
     WHEN usage_json->>'$.known'='true' THEN 'recorded'
     ELSE 'pending'
    END AS cost_state
  FROM requests WHERE created_at>=? AND created_at<? AND status<>'in_progress'
 ) r
 GROUP BY credential_id
) u ON u.credential_id=c.id
LEFT JOIN (
 SELECT a.credential_id,COUNT(*) switched FROM attempts a
 JOIN requests r ON r.id=a.request_id
 WHERE a.status='failed_over' AND r.created_at>=? AND r.created_at<?
 GROUP BY a.credential_id
) a ON a.credential_id=c.id
ORDER BY c.id`

// CredentialUsage is read only. Credential IDs persist across key rotations.
func (s *Store) CredentialUsage(ctx context.Context) (CredentialUsageReport, error) {
	until := time.Now().UTC().Truncate(time.Microsecond)
	from := until.Add(-30 * 24 * time.Hour)
	rows, err := s.DB.QueryContext(ctx, credentialUsageSQL, from, until, from, until)
	if err != nil {
		return CredentialUsageReport{}, err
	}
	defer rows.Close()
	report := CredentialUsageReport{From: from, Until: until, Items: []CredentialUsageItem{}}
	for rows.Next() {
		var item CredentialUsageItem
		if err = rows.Scan(&item.CredentialID, &item.Completed, &item.Successful, &item.UnknownUsage, &item.Tokens, &item.CostMicros, &item.BoundedMicros, &item.PendingCost, &item.Untracked, &item.FailedOver); err != nil {
			return CredentialUsageReport{}, err
		}
		report.Items = append(report.Items, item)
	}
	if err = rows.Err(); err != nil {
		return CredentialUsageReport{}, err
	}
	return report, nil
}
