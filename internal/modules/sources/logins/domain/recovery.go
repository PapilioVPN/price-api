package domain

import "time"

// RecoveryObservation is internal, materialized source data. It must never be
// serialized into a task, task result or log; only ProviderID is published.
type RecoveryObservation struct {
	ProviderID         int64
	Rule               *AutoLogin
	UpdatedAt          *time.Time
	MissingCredentials bool
	Response           Response
}
