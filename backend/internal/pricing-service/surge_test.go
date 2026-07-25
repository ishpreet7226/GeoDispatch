package pricing

import (
	"testing"
)

func TestComputeSurge(t *testing.T) {
	tests := []struct {
		name     string
		drivers  int
		requests int
		hour     int
		wantMin  float64
		wantMax  float64
	}{
		{
			name:     "no demand returns 1.0",
			drivers:  10,
			requests: 0,
			hour:     14, // off-peak
			wantMin:  1.0,
			wantMax:  1.0,
		},
		{
			name:     "balanced supply demand off-peak",
			drivers:  5,
			requests: 5,
			hour:     14,
			wantMin:  1.0,
			wantMax:  1.0,
		},
		{
			name:     "high demand low supply peak hour",
			drivers:  2,
			requests: 10,
			hour:     18, // peak
			// demand_rate = 10/5 = 2, ratio = 2/2 = 1.0
			// m = 1.4 + (1.0-1.0)*0.6 = 1.4, peak: 1.4*1.15 = 1.61
			wantMin: 1.55,
			wantMax: 1.70,
		},
		{
			name:     "extreme demand capped at 3.5",
			drivers:  1,
			requests: 200,
			hour:     14, // off-peak to isolate cap
			wantMin:  3.5,
			wantMax:  3.5,
		},
		{
			name:     "demand ratio 0.5-1.0 gentle surge",
			drivers:  10,
			requests: 6, // demand_rate = 6/5=1.2, ratio=1.2/10=0.12 < 0.5 → 1.0
			hour:     14,
			wantMin:  1.0,
			wantMax:  1.01,
		},
		{
			name:     "peak hour boosts multiplier",
			drivers:  2,
			requests: 4, // demand_rate=4/5=0.8, ratio=0.8/2=0.4 < 0.5 → 1.0, peak 1.0*1.15=1.15
			hour:     7, // peak start
			wantMin:  1.14,
			wantMax:  1.16,
		},
		{
			name:     "late night peak 23:00",
			drivers:  5,
			requests: 5,
			hour:     23,
			// ratio = (5/5)/5 = 0.2 < 0.5 → 1.0, peak: 1.0*1.15=1.15
			wantMin: 1.14,
			wantMax: 1.16,
		},
		{
			name:     "single driver 20 requests no peak",
			drivers:  1,
			requests: 20,
			hour:     12,
			// demand_rate=4, ratio=4/1=4 > 2 → 2.0+(4-2)*0.3=2.6
			wantMin: 2.5,
			wantMax: 3.5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ComputeSurge(tt.drivers, tt.requests, tt.hour)
			if got < tt.wantMin || got > tt.wantMax {
				t.Errorf("ComputeSurge(%d, %d, %d) = %.4f; want [%.4f, %.4f]",
					tt.drivers, tt.requests, tt.hour, got, tt.wantMin, tt.wantMax)
			}
		})
	}
}

func TestComputeSurgeCap(t *testing.T) {
	// Any input must never exceed 3.5x
	got := ComputeSurge(1, 1000, 18) // extreme demand + peak
	if got > 3.5 {
		t.Errorf("surge exceeded 3.5 cap: got %.4f", got)
	}
}

func TestIsPeakHour(t *testing.T) {
	peakExpected := []int{7, 8, 17, 18, 19, 22, 23, 0, 1}
	offPeak := []int{6, 9, 10, 16, 20, 21, 2, 3, 4, 5}

	for _, h := range peakExpected {
		if !isPeakHour(h) {
			t.Errorf("hour %d expected peak, got off-peak", h)
		}
	}
	for _, h := range offPeak {
		if isPeakHour(h) {
			t.Errorf("hour %d expected off-peak, got peak", h)
		}
	}
}
