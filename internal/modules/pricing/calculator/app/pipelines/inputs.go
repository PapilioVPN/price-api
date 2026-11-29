package pipelines

import "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"

// inputCodes deduplicates only materialized identities, without I/O or caching.
type inputCodes struct {
	symbols, rates         []string
	seenSymbols, seenRates map[string]bool
}

func newInputCodes() inputCodes {
	return inputCodes{seenSymbols: map[string]bool{}, seenRates: map[string]bool{}}
}

func (c *inputCodes) add(cfg domain.Configuration) {
	for _, symbol := range cfg.Symbols {
		if !c.seenSymbols[symbol.Code] {
			c.symbols = append(c.symbols, symbol.Code)
			c.seenSymbols[symbol.Code] = true
		}
		if symbol.Conversion != nil && symbol.Conversion.ExchangeRateCode != "" && !c.seenRates[symbol.Conversion.ExchangeRateCode] {
			code := symbol.Conversion.ExchangeRateCode
			c.rates = append(c.rates, code)
			c.seenRates[code] = true
		}
	}
}
