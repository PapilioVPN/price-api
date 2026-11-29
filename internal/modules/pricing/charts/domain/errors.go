package domain

import "errors"

var ErrAlreadyQueued = errors.New("chart persistence already queued")
var ErrQueueUnavailable = errors.New("chart queue unavailable")

var ErrNotFound = errors.New("chart series owner not found")
