package selection

import (
	"fmt"
	"math/big"
	"slices"

	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/integer"
)

func validateAggregation(rule settingsdomain.Aggregation) error {
	switch rule {
	case settingsdomain.AggregationMedian, settingsdomain.AggregationMean, settingsdomain.AggregationMin,
		settingsdomain.AggregationMax, settingsdomain.AggregationFirstQuartile, settingsdomain.AggregationThirdQuartile:
		return nil
	default:
		return fmt.Errorf("unsupported aggregation %q", rule)
	}
}

// aggregate follows Auryx's interpolated quartiles and nearest-even tie rule.
// Values stay in the symbol's smallest unit; asset-specific settlement rounding
// (such as Auryx's 100-rial quantum) belongs after unit conversion, not here.
// Native arbitrary-precision integers avoid overflow and float64 precision loss.
func aggregate(values []int64, rule settingsdomain.Aggregation) *int64 {
	if len(values) == 0 {
		return nil
	}
	slices.Sort(values)
	var amount big.Rat
	switch rule {
	case settingsdomain.AggregationMin:
		amount.SetInt64(values[0])
	case settingsdomain.AggregationMax:
		amount.SetInt64(values[len(values)-1])
	case settingsdomain.AggregationMean:
		var sum, next big.Int
		for _, value := range values {
			sum.Add(&sum, next.SetInt64(value))
		}
		amount.SetFrac(&sum, big.NewInt(int64(len(values))))
	case settingsdomain.AggregationMedian:
		amount = quantile(values, 1, 2)
	case settingsdomain.AggregationFirstQuartile:
		amount = quantile(values, 1, 4)
	case settingsdomain.AggregationThirdQuartile:
		amount = quantile(values, 3, 4)
	}
	// Each supported rule is a convex combination of int64 inputs. Its rounded
	// result remains within their bounds, so this conversion cannot overflow.
	value := integer.Round(&amount).Int64()
	return &value
}

func quantile(ordered []int64, numerator, denominator int) big.Rat {
	position := (len(ordered) - 1) * numerator
	low, fraction := position/denominator, position%denominator
	var result big.Rat
	result.SetInt64(ordered[low])
	if fraction != 0 {
		var step, high big.Rat
		high.SetInt64(ordered[low+1])
		step.Sub(&high, &result)
		step.Mul(&step, new(big.Rat).SetFrac64(int64(fraction), int64(denominator)))
		result.Add(&result, &step)
	}
	return result
}
