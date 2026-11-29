package redis

import (
	"context"
	"sort"
	"strings"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// Source snapshots already live in separate per-symbol/state hashes. SCAN
// discovers those existing hashes without introducing another index or using
// blocking KEYS. Like the collection read, this is not a cross-key snapshot.
func (r Repository) cachedCodes(ctx context.Context, prefix string) ([]string, error) {
	seen := make(map[string]bool)
	scan := r.Client.Scan(ctx, 0, prefix+"*", 0).Iterator()
	for scan.Next(ctx) {
		seen[strings.TrimPrefix(scan.Val(), prefix)] = true
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(seen))
	for code := range seen {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes, nil
}

func (r Repository) GetAllQuotes(ctx context.Context) (map[string][]domain.Quote, error) {
	codes, err := r.cachedCodes(ctx, quotesKey(""))
	if err != nil {
		return nil, err
	}
	return r.GetQuotesBySymbolCodes(ctx, codes)
}

func (r Repository) GetAllFetcherStates(ctx context.Context) (map[string]domain.FetcherState, error) {
	codes, err := r.cachedCodes(ctx, fetcherKey(""))
	if err != nil {
		return nil, err
	}
	return r.GetFetcherStates(ctx, codes)
}

func (r Repository) GetAllExtractorStates(ctx context.Context) (map[string]domain.ExtractorState, error) {
	codes, err := r.cachedCodes(ctx, extractorKey(""))
	if err != nil {
		return nil, err
	}
	return r.GetExtractorStates(ctx, codes)
}
