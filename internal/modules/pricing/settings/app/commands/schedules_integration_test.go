//go:build integration

package commands_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	settingspg "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
	"github.com/PapilioVPN/price-api/internal/testutil"
)

type failingCache struct {
	check func()
	cause error
}

func (f failingCache) Forget(context.Context) error { f.check(); return f.cause }

type scheduleEffects struct {
	saved, removed func()
	cause          error
}

func (s scheduleEffects) Reschedule(domain.AssetSettings) error { s.saved(); return s.cause }
func (s scheduleEffects) Remove(int64) error                    { s.removed(); return s.cause }

func TestAssetCommandsAttemptBothPostCommitEffectsAndPreserveFailures(t *testing.T) {
	ctx, pool, _ := testutil.Postgres(t)
	var id int64
	if err := pool.QueryRow(ctx, "INSERT INTO assets(title,code) VALUES('Asset','A') RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	cacheFailure, scheduleFailure := errors.New("cache unavailable"), errors.New("schedule unavailable")
	forgot, saved, removed := 0, 0, 0
	repository := settingspg.AssetRepository{DB: pool}
	command := commands.Asset{Settings: services.AssetSingle{Repository: repository},
		Configurations: failingCache{cause: cacheFailure, check: func() {
			forgot++
			if pool.Stat().AcquiredConns() != 0 {
				t.Fatal("cache phase retained SQL connection")
			}
		}}, Schedule: scheduleEffects{cause: scheduleFailure, saved: func() {
			saved++
			value, err := repository.GetByAssetID(ctx, id)
			if err != nil || value == nil || value.Aggregation != "median" {
				t.Fatal("schedule ran before committed settings", err)
			}
		}, removed: func() {
			removed++
			value, err := repository.GetByAssetID(ctx, id)
			if err != nil || value != nil {
				t.Fatal("schedule removal ran before committed deletion", err)
			}
		}}}
	value, err := command.Save(ctx, id, domain.AssetConfiguration{IsActive: true, Interval: time.Hour, Aggregation: domain.AggregationMedian})
	var invalidation *cache.InvalidationError
	if !errors.As(err, &invalidation) || !errors.Is(err, cacheFailure) || !errors.Is(err, scheduleFailure) || value.AssetID != id || forgot != 1 || saved != 1 {
		t.Fatal("committed save lost a post-commit effect/cause", err)
	}
	value, err = command.Delete(ctx, id)
	if !errors.Is(err, cacheFailure) || !errors.Is(err, scheduleFailure) || value.AssetID != id || forgot != 2 || removed != 1 {
		t.Fatal("committed delete lost a post-commit effect/cause", err)
	}
	if _, err := command.Delete(ctx, id); !errors.Is(err, domain.ErrNotFound) || forgot != 2 || removed != 1 {
		t.Fatal("missing mutation published post-commit effects", err)
	}
}
