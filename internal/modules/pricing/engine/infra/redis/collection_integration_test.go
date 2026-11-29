//go:build integration

package redis

import (
	"fmt"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

func TestEngineRedisNativeBatchDispatchesDoNotGrowWithCollectionSize(t *testing.T) {
	for _, size := range []int{1, 10, 100} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			ctx, repo, counter, inputs := setup(t, size)
			if err := repo.SaveMany(ctx, inputs); err != nil {
				t.Fatal(err)
			}
			assertPipeline(t, counter, 1)
			codes := make([]string, 0, size+2)
			for _, input := range inputs {
				codes = append(codes, input.Run.FetcherCode)
			}
			codes = append(codes, codes[0], "missing")
			counter.Reset()
			fetchers, err := repo.GetFetcherStates(ctx, codes)
			if err != nil || len(fetchers) != size {
				t.Fatalf("fetcher states=%d error=%v", len(fetchers), err)
			}
			assertPipeline(t, counter, 0)
			counter.Reset()
			extractors, err := repo.GetExtractorStates(ctx, codes)
			if err != nil || len(extractors) != size {
				t.Fatalf("extractor states=%d error=%v", len(extractors), err)
			}
			assertPipeline(t, counter, 0)
			counter.Reset()
			quotes, err := repo.GetQuotesBySymbolCodes(ctx, codes)
			if err != nil || len(quotes) != size {
				t.Fatalf("symbol quotes=%d error=%v", len(quotes), err)
			}
			assertPipeline(t, counter, 0)
			for _, code := range codes[:size] {
				if fetchers[code].Statistics.Runs != 1 || extractors[code].Statistics.Runs != 1 || len(quotes[code]) != 1 || quotes[code][0].FetcherCode != code {
					t.Fatal("batch result lost identity or counted another observation")
				}
			}
		})
	}
}

func TestEngineRedisOneFetcherStoresAllExtractorsInOneTransaction(t *testing.T) {
	ctx, repo, counter, inputs := setup(t, 125)
	input := inputs[0]
	for _, other := range inputs[1:] {
		item := other.Extractors[0]
		item.Run.FetcherCode, item.Quote.FetcherCode = input.Run.FetcherCode, input.Run.FetcherCode
		item.Run.SymbolCode, item.Quote.SymbolCode = input.Run.FetcherCode, input.Run.FetcherCode
		input.Extractors = append(input.Extractors, item)
	}
	if err := repo.Save(ctx, input); err != nil {
		t.Fatal(err)
	}
	assertPipeline(t, counter, 1)
	counter.Reset()
	quotes, err := repo.GetQuotesBySymbolCode(ctx, input.Run.FetcherCode)
	if err != nil || len(quotes) != 125 || counter.Single.Load() != 1 || counter.Pipelines.Load() != 0 {
		t.Fatalf("complete symbol hash: count=%d error=%v", len(quotes), err)
	}
}

func TestEngineRedisMissingAndEmptyReads(t *testing.T) {
	ctx, repo, counter, inputs := setup(t, 1)
	code := inputs[0].Run.FetcherCode
	if got, err := repo.GetFetcherState(ctx, code); err != nil || got != nil {
		t.Fatal("missing fetcher invented state")
	}
	if got, err := repo.GetExtractorState(ctx, code); err != nil || got != nil {
		t.Fatal("missing extractor invented state")
	}
	if got, err := repo.GetQuotesBySymbolCode(ctx, code); err != nil || got == nil || len(got) != 0 {
		t.Fatal("missing symbol invented quotes")
	}
	counter.Reset()
	if got, err := repo.GetFetcherStates(ctx, nil); err != nil || len(got) != 0 {
		t.Fatal("empty fetcher set failed")
	}
	if got, err := repo.GetExtractorStates(ctx, nil); err != nil || len(got) != 0 {
		t.Fatal("empty extractor set failed")
	}
	if got, err := repo.GetQuotesBySymbolCodes(ctx, nil); err != nil || len(got) != 0 {
		t.Fatal("empty symbol set failed")
	}
	if err := repo.SaveMany(ctx, []domain.FetcherObservation{}); err != nil {
		t.Fatal(err)
	}
	if counter.Single.Load() != 0 || counter.Pipelines.Load() != 0 {
		t.Fatal("empty collection performed Redis I/O")
	}
}
