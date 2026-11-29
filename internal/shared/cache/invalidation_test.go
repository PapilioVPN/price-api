package cache_test

import (
	"context"
	"errors"
	"testing"

	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

type forgetFunc func(context.Context) error

func (f forgetFunc) Forget(ctx context.Context) error { return f(ctx) }

func TestForgettersAttemptsEveryDependencyAndPreservesFailures(t *testing.T) {
	first, second := errors.New("first cache unavailable"), errors.New("second cache unavailable")
	calls := 0
	dependencies := cache.Forgetters{nil,
		forgetFunc(func(context.Context) error { calls++; return first }),
		forgetFunc(func(context.Context) error { calls++; return second }),
	}
	if err := dependencies.Forget(t.Context()); calls != 2 || !errors.Is(err, first) || !errors.Is(err, second) {
		t.Fatal("one failed invalidation skipped a peer or lost its cause", err)
	}
}
