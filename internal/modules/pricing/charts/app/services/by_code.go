package services

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

func (q Reads) AssetByCode(ctx context.Context, code, kind string, now time.Time) (domain.Chart, error) {
	input, err := q.window(kind, now)
	if err != nil {
		return domain.Chart{}, err
	}
	return q.assetByCode(ctx, code, kind, input, now)
}

// CurrentAssetByCode bounds both SQL and Redis to the bucket containing now.
// Persisted partial OHLC and pending samples must both contribute after a flush.
func (q Reads) CurrentAssetByCode(ctx context.Context, code, kind string, now time.Time) (domain.Chart, error) {
	input, err := q.window(kind, now)
	if err != nil {
		return domain.Chart{}, err
	}
	if input.IntervalMonths == 1 {
		now = now.UTC()
		input.From = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	} else {
		width := input.IntervalSeconds * 1000
		input.From = now.UnixMilli() / width * width
	}
	return q.assetByCode(ctx, code, kind, input, now)
}

func (q Reads) assetByCode(ctx context.Context, code, kind string, input domain.Range, now time.Time) (domain.Chart, error) {
	if strings.TrimSpace(code) == "" || !utf8.ValidString(code) || utf8.RuneCountInString(code) > 55 {
		return domain.Chart{}, &domain.ValidationError{Field: "code"}
	}
	active, hidden := true, false
	id, err := q.Store.GetAssetIDByCode(ctx, code, &active, &hidden)
	if err != nil {
		return domain.Chart{}, err
	}
	if id == nil {
		return domain.Chart{}, domain.ErrNotFound
	}
	return q.asset(ctx, *id, code, kind, input, now)
}
