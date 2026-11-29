package domain

import "errors"

var (
	ErrInvalidInput     = errors.New("invalid calculator input")
	ErrNotFound         = errors.New("eligible asset pricing configuration not found")
	ErrQueueUnavailable = errors.New("calculator queue unavailable")
)
