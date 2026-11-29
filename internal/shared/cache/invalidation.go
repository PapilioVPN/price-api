// Package cache defines the small invalidation boundary shared by configuration writers.
package cache

import (
	"context"
	"errors"
)

type Forgetter interface {
	Forget(context.Context) error
}

// Forgetters invalidates the fixed dependent caches after one committed change.
// Every configured cache is attempted, even if an earlier invalidation fails.
type Forgetters []Forgetter

func (targets Forgetters) Forget(ctx context.Context) error {
	var failures []error
	for _, target := range targets {
		if target != nil {
			if err := target.Forget(ctx); err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

// AfterWrite forgets only after a successful committed write. Module composition
// binds it to pool-backed services. A caller-owned transaction uses the storage
// service without a Forgetter and explicitly invalidates after its outer commit.
// A nil Forgetter also allows modules to run without an execution cache.
func AfterWrite[T any](ctx context.Context, target Forgetter, value T, err error) (T, error) {
	if err == nil && target != nil {
		if cause := target.Forget(ctx); cause != nil {
			return value, &InvalidationError{Cause: cause}
		}
	}
	return value, err
}

// InvalidationError preserves the native failure without implying SQL rollback.
type InvalidationError struct{ Cause error }

func (*InvalidationError) Error() string {
	return "configuration persisted but cache invalidation failed"
}
func (e *InvalidationError) Unwrap() error { return e.Cause }
