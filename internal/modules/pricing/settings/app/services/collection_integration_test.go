//go:build integration

package services_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	settingspg "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/infra/postgres"
	groupspg "github.com/PapilioVPN/price-api/internal/modules/sources/groups/infra/postgres"
)

func TestSettingsServicesRejectInvalidInputBeforeStorage(t *testing.T) {
	ctx, pool, counter, ids, codes := fixture(t, 1)
	global := services.Single{Repository: settingspg.Repository{DB: pool}}
	assets := services.AssetSingle{Repository: settingspg.AssetRepository{DB: pool}, Groups: groupspg.Repository{DB: pool}}
	collection := services.AssetCollection{Repository: settingspg.AssetRepository{DB: pool}}
	for _, input := range []domain.Configuration{
		{EngineInterval: 0, MaxConcurrentFetches: 2},
		{EngineInterval: -time.Second, MaxConcurrentFetches: 2},
		{EngineInterval: time.Second + time.Nanosecond, MaxConcurrentFetches: 2},
		{EngineInterval: 5 * time.Second, MaxConcurrentFetches: 0},
		{EngineInterval: 5 * time.Second, MaxConcurrentFetches: -1},
	} {
		_, err := global.Save(ctx, input)
		var invalid *domain.ValidationError
		if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field == "" || errors.Unwrap(err) == nil {
			t.Fatalf("invalid global input lost structured error: %v", err)
		}
		queries(t, pool, counter, 0)
	}
	for _, test := range []struct {
		field string
		input domain.AssetConfiguration
	}{
		{"interval", domain.AssetConfiguration{Interval: 0, Aggregation: domain.AggregationMedian}},
		{"interval", domain.AssetConfiguration{Interval: 500 * time.Millisecond, Aggregation: domain.AggregationMedian}},
		{"interval", domain.AssetConfiguration{Interval: 5*time.Second + time.Nanosecond, Aggregation: domain.AggregationMedian}},
		{"aggregation", domain.AssetConfiguration{Interval: time.Second, Aggregation: "unknown"}},
		{"group_priorities[0].group_code", domain.AssetConfiguration{Interval: time.Second, Aggregation: domain.AggregationMean,
			GroupPriorities: []domain.GroupPriority{{GroupCode: "  "}}}},
		{"group_priorities[0].group_code", domain.AssetConfiguration{Interval: time.Second, Aggregation: domain.AggregationMin,
			GroupPriorities: []domain.GroupPriority{{GroupCode: strings.Repeat("گ", 56)}}}},
		{"group_priorities[1].group_code", domain.AssetConfiguration{Interval: time.Second, Aggregation: domain.AggregationMax,
			GroupPriorities: []domain.GroupPriority{{GroupCode: codes[0]}, {GroupCode: codes[0], Priority: 1}}}},
		{"group_priorities[0].priority", domain.AssetConfiguration{Interval: time.Second, Aggregation: domain.AggregationFirstQuartile,
			GroupPriorities: []domain.GroupPriority{{GroupCode: codes[0], Priority: -1}}}},
	} {
		_, err := assets.Save(ctx, ids[0], test.input)
		var invalid *domain.ValidationError
		if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != test.field {
			t.Fatalf("invalid asset field %s: %v", test.field, err)
		}
		queries(t, pool, counter, 0)
	}
	for _, call := range []func() error{
		func() error { _, err := assets.GetByAssetID(ctx, 0); return err },
		func() error { _, err := assets.Delete(ctx, -1); return err },
		func() error { _, err := collection.GetByAssetIDs(ctx, []int64{ids[0], 0}); return err },
	} {
		if err := call(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("invalid identity: %v", err)
		}
		queries(t, pool, counter, 0)
	}
}

func TestAssetSettingsCollectionNativeReads(t *testing.T) {
	ctx, pool, counter, ids, _ := fixture(t, 125)
	collection := services.AssetCollection{Repository: settingspg.AssetRepository{DB: pool}}
	if _, err := pool.Exec(ctx, `INSERT INTO asset_pricing_settings (asset_id, is_active, interval_ns, aggregation, group_priorities)
		SELECT id, id%2=1, 5000000000, 'third_quartile', '[{"GroupCode":"GROUP_1","Priority":0}]'::jsonb FROM assets`); err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{1, 10, 100} {
		counter.Count.Store(0)
		input := append(append([]int64{}, ids[:size]...), ids[0], 999999)
		got, err := collection.GetByAssetIDs(ctx, input)
		if err != nil || len(got) != size {
			t.Fatalf("set size %d: count=%d, %v", size, len(got), err)
		}
		seen := make(map[int64]bool, size)
		for _, settings := range got {
			if seen[settings.AssetID] || len(settings.GroupPriorities) != 1 || settings.GroupPriorities[0].GroupCode != "GROUP_1" ||
				settings.Aggregation != domain.AggregationThirdQuartile || settings.IsActive != (settings.AssetID%2 == 1) {
				t.Fatalf("set lost unique membership or configuration: %+v", settings)
			}
			seen[settings.AssetID] = true
		}
		for _, id := range ids[:size] {
			if !seen[id] {
				t.Fatalf("set lost requested asset %d", id)
			}
		}
		queries(t, pool, counter, 1)
	}
	counter.Count.Store(0)
	if got, err := collection.GetByAssetIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty set: %+v, %v", got, err)
	}
	queries(t, pool, counter, 0)
	for _, test := range []struct {
		read  func(context.Context) ([]domain.AssetSettings, error)
		count int
	}{
		{collection.GetAll, 125}, {collection.GetActive, 63},
	} {
		counter.Count.Store(0)
		got, err := test.read(ctx)
		if err != nil || len(got) != test.count {
			t.Fatalf("collection size=%d want=%d error=%v", len(got), test.count, err)
		}
		queries(t, pool, counter, 1)
		for i := range got {
			if i > 0 && got[i].AssetID <= got[i-1].AssetID {
				t.Fatal("collection lost asset-ID ordering")
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := test.read(canceled); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled collection: %v", err)
		}
	}
}
