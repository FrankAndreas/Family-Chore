package pytext_test

import (
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/pytext"
)

func TestCasefoldAsPython(t *testing.T) {
	for in, want := range map[string]string{"Strauß": "strauss", "STRAUSS": "strauss", "Ana": "ana", "Ångström": "ångström"} {
		if got := pytext.Casefold(in); got != want {
			t.Errorf("Casefold(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStripAsPython(t *testing.T) {
	if got := pytext.Strip("\x1f a b\u00a0\n"); got != "a b" {
		t.Errorf("Strip = %q", got)
	}
}

func TestIntAsPython(t *testing.T) {
	good := map[string]int{"7": 7, " 7": 7, "7 ": 7, "+7": 7, "-7": -7, "-0": 0, "07": 7, "0_7": 7, "1_000": 1000, "\u30007": 7}
	for in, want := range good {
		if got, ok := pytext.Int(in); !ok || got != want {
			t.Errorf("Int(%q) = %d, %v; want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", " ", "+", "-", "a", "7a", "7.5", "1__0", "_7", "7_", "+ 7", "--7", "99999999999999999999999"} {
		if got, ok := pytext.Int(in); ok {
			t.Errorf("Int(%q) = %d, want an error", in, got)
		}
	}
}

func TestHourMinuteAsPython(t *testing.T) {
	if h, m, ok := pytext.HourMinute("7: 5"); !ok || h != 7 || m != 5 {
		t.Fatalf("got %d %d %v", h, m, ok)
	}
	for _, in := range []string{"", "7", ":5", "7:", "7:5:3", "a:b", "7;5"} {
		if _, _, ok := pytext.HourMinute(in); ok {
			t.Errorf("HourMinute(%q) was accepted", in)
		}
	}
}
