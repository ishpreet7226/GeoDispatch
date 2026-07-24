package metrics

import (
	"net/http/httptest"
	"testing"
)

func TestHandlerServesMetrics(t *testing.T) {
	req := httptest.NewRequest("GET", "/metrics", nil)
	rec := httptest.NewRecorder()

	Handler().ServeHTTP(rec, req)

	if rec.Code != 200 {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Fatal("expected non-empty metrics body")
	}
}

func TestNewHistogramRegisters(t *testing.T) {
	h := NewHistogram("test_histogram_duration_seconds", "test histogram", []float64{0.1, 0.5, 1})
	if h == nil {
		t.Fatal("expected non-nil histogram")
	}
	h.Observe(0.2)
}

func TestNewCounterRegisters(t *testing.T) {
	c := NewCounter("test_counter_total", "test counter", []string{"result"})
	if c == nil {
		t.Fatal("expected non-nil counter")
	}
	c.WithLabelValues("success").Inc()
}

func TestNewGaugeRegisters(t *testing.T) {
	g := NewGauge("test_gauge", "test gauge")
	if g == nil {
		t.Fatal("expected non-nil gauge")
	}
	g.Set(1)
}
