package selection

import (
	"math"
	"slices"
	"testing"

	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

func TestAggregation(t *testing.T) {
	for _, test := range []struct {
		rule settingsdomain.Aggregation
		want int64
	}{
		{settingsdomain.AggregationMedian, 25},
		{settingsdomain.AggregationMean, 35},
		{settingsdomain.AggregationMin, 10},
		{settingsdomain.AggregationMax, 80},
		{settingsdomain.AggregationFirstQuartile, 18},
		{settingsdomain.AggregationThirdQuartile, 42},
	} {
		t.Run(string(test.rule), func(t *testing.T) {
			values := []int64{80, 10, 30, 20}
			got := aggregate(values, test.rule)
			if got == nil || *got != test.want {
				t.Fatalf("aggregate = %v, want %d", got, test.want)
			}
			if got := aggregate(nil, test.rule); got != nil {
				t.Fatalf("an absent field became %d", *got)
			}
			if got := aggregate([]int64{7}, test.rule); got == nil || *got != 7 {
				t.Fatal("single reading changed")
			}
		})
	}
}

func TestAggregationKeepsExactIntegersAndNearestEvenTies(t *testing.T) {
	for _, test := range []struct {
		name   string
		values []int64
		want   int64
	}{
		{"above float precision", []int64{9007199254740993, 9007199254740995}, 9007199254740994},
		{"maximum", []int64{math.MaxInt64, math.MaxInt64}, math.MaxInt64},
		{"minimum", []int64{math.MinInt64, math.MinInt64}, math.MinInt64},
		{"opposite limits", []int64{math.MinInt64, math.MaxInt64}, 0},
		{"even lower", []int64{2, 3}, 2},
		{"even upper", []int64{3, 4}, 4},
		{"negative even lower", []int64{-4, -3}, -4},
		{"negative even upper", []int64{-3, -2}, -2},
	} {
		for _, rule := range []settingsdomain.Aggregation{settingsdomain.AggregationMean, settingsdomain.AggregationMedian} {
			t.Run(test.name+"/"+string(rule), func(t *testing.T) {
				got := aggregate(slices.Clone(test.values), rule)
				if got == nil || *got != test.want {
					t.Fatalf("aggregate = %v, want %d", got, test.want)
				}
			})
		}
	}
	for _, test := range []struct {
		rule settingsdomain.Aggregation
		want int64
	}{
		{settingsdomain.AggregationFirstQuartile, -4611686018427387904},
		{settingsdomain.AggregationThirdQuartile, 4611686018427387903},
	} {
		got := aggregate([]int64{math.MinInt64, math.MaxInt64}, test.rule)
		if got == nil || *got != test.want {
			t.Fatalf("extreme quartile %s = %v, want %d", test.rule, got, test.want)
		}
	}
}
