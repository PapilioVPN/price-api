package calculation_test

import (
	"math"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

func TestCandleMergeKeepsIntegerExtremesAndObservationOrder(t *testing.T) {
	values := []domain.Observation{
		{Timestamp: 1800000030000, Price: 9007199254740993},
		{Timestamp: 1800000001000, Price: 0},
		{Timestamp: 1800000040000, Price: math.MaxInt64},
		{Timestamp: 1800000059000, Price: 9007199254740995},
	}
	candle := calculation.FromObservation(values[0], 60)
	for _, value := range values[1:] {
		candle = calculation.Merge(candle, calculation.FromObservation(value, 60))
	}
	if candle.Timestamp != 1800000000000 || candle.Open != 0 || candle.Low != 0 || candle.High != math.MaxInt64 || candle.Close != 9007199254740995 || candle.FirstSampleAt != 1800000001000 || candle.LastSampleAt != 1800000059000 {
		t.Fatal("integer amounts or observation ordering changed", candle)
	}
	late := calculation.FromObservation(domain.Observation{Timestamp: 1800000020000, Price: -1}, 60)
	candle = calculation.Merge(candle, late)
	if candle.Low != -1 || candle.Open != 0 || candle.Close != 9007199254740995 {
		t.Fatal("late observation replaced chronological endpoints", candle)
	}
}
