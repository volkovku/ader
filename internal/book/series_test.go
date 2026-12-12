package book

import "testing"

func TestSeriesNumberOrder(t *testing.T) {
	for _, tc := range []struct {
		a, b  *SeriesNumber
		order int
	}{
		{ParseSeriesNumber("2", false), ParseSeriesNumber("10", false), -1},
		{ParseSeriesNumber("2.10", true), ParseSeriesNumber("2.2", true), 1},
		{ParseSeriesNumber("2.10", false), ParseSeriesNumber("2.2", false), -1},
		{ParseSeriesNumber("2", false), ParseSeriesNumber("2.0", false), 0},
		{ParseSeriesNumber("2", false), nil, -1},
		{nil, ParseSeriesNumber("1", true), 1},
		{nil, nil, 0},
	} {
		if got := tc.a.Compare(tc.b); got != tc.order {
			t.Errorf("compare %v, %v = %d, want %d", tc.a, tc.b, got, tc.order)
		}
	}
}
