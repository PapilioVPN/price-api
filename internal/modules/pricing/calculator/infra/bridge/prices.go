// Package bridge delivers final asset prices through Go Bridge's native outbox.
package bridge

import (
	"context"
	"time"

	"github.com/PapilioVPN/go-bridge/brokers/outbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

const RouteKey = "pricing.assets.prices.v1"
const OutboxTable = "asset_prices_outbox"

// Price is the version-one wire contract, independent of the cached calculation trace.
type Price struct {
	Code         string                `json:"code"`
	Price        *int64                `json:"price"`
	BuyPrice     *int64                `json:"buy_price"`
	SellPrice    *int64                `json:"sell_price"`
	Fee          *int64                `json:"fee"`
	Currency     symboldomain.Currency `json:"currency"`
	CalculatedAt time.Time             `json:"calculated_at"`
}

// Publisher borrows the process pool. A nil Route explicitly disables delivery.
// Each call commits the outbox before returning; it performs no broker I/O.
type Publisher struct {
	Pool  *pgxpool.Pool
	Route *outbox.Route[Price]
}

func (p *Publisher) PublishPrice(ctx context.Context, result domain.Result) error {
	if p.Route == nil {
		return nil
	}
	return pgx.BeginFunc(ctx, p.Pool, func(tx pgx.Tx) error {
		return p.Route.Append(ctx, tx, price(result))
	})
}

func (p *Publisher) PublishPrices(ctx context.Context, results []domain.Result) error {
	if p.Route == nil || len(results) == 0 {
		return nil
	}
	events := make([]Price, len(results))
	for i, result := range results {
		events[i] = price(result)
	}
	return pgx.BeginFunc(ctx, p.Pool, func(tx pgx.Tx) error {
		return p.Route.AppendBatch(ctx, tx, events)
	})
}

func price(result domain.Result) Price {
	return Price{
		Code: result.AssetCode, Price: result.Amounts.Price,
		BuyPrice: result.Amounts.BuyPrice, SellPrice: result.Amounts.SellPrice,
		Fee: result.Amounts.Fee, Currency: result.Currency,
		CalculatedAt: result.CalculatedAt.UTC(),
	}
}
