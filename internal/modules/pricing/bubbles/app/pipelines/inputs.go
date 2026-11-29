package pipelines

import "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"

type inputCodes struct {
	symbols, assets         []string
	seenSymbols, seenAssets map[string]bool
}

func newInputCodes() inputCodes {
	return inputCodes{seenSymbols: map[string]bool{}, seenAssets: map[string]bool{}}
}

func (c *inputCodes) add(cfg domain.ExecutionConfiguration) {
	if code := cfg.Settings.BubbleCode; !c.seenAssets[code] {
		c.seenAssets[code] = true
		c.assets = append(c.assets, code)
	}
	selected := make(map[string]bool, len(cfg.Settings.SymbolCodes))
	for _, code := range cfg.Settings.SymbolCodes {
		selected[code] = true
	}
	for _, symbol := range cfg.Reference.Symbols {
		if !selected[symbol.Code] {
			continue
		}
		if !c.seenSymbols[symbol.Code] {
			c.seenSymbols[symbol.Code] = true
			c.symbols = append(c.symbols, symbol.Code)
		}
		if symbol.Conversion != nil && symbol.Conversion.ExchangeRateCode != "" {
			code := symbol.Conversion.ExchangeRateCode
			if !c.seenAssets[code] {
				c.seenAssets[code] = true
				c.assets = append(c.assets, code)
			}
		}
	}
}
