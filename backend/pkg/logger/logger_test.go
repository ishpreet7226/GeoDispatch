package logger

import "testing"

func TestNewReturnsNonNilLogger(t *testing.T) {
	l := New("test-service", "debug")
	if l == nil {
		t.Fatal("expected non-nil logger")
	}
}

func TestParseLevelDefaultsToInfo(t *testing.T) {
	if got := parseLevel("nonsense"); got.String() != "INFO" {
		t.Errorf("expected INFO for unknown level, got %s", got.String())
	}
}

func TestParseLevelKnownValues(t *testing.T) {
	cases := map[string]string{
		"debug": "DEBUG",
		"warn":  "WARN",
		"error": "ERROR",
		"info":  "INFO",
	}
	for input, want := range cases {
		if got := parseLevel(input).String(); got != want {
			t.Errorf("parseLevel(%s) = %s, want %s", input, got, want)
		}
	}
}
