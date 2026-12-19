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
