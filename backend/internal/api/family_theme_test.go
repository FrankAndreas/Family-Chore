package api_test

// The family dashboard's look (light themes design 2026-11-29): picked by a parent, read by anyone logged in.
// Ported from tests/unit/test_family_theme.py.

import (
	"reflect"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
)

func TestFamilyThemeDefaultsToAurora(t *testing.T) {
	s := apitest.New(t)
	if got := s.As(admin).Get("/settings/theme/family").JSON(); !reflect.DeepEqual(got, map[string]any{"theme": "aurora"}) {
		t.Fatalf("theme = %v", got)
	}
}

func TestAParentPicksTheFamilyTheme(t *testing.T) {
	s := apitest.New(t)
	a := s.As(admin)
	if got := a.Do("PUT", "/settings/theme/family", map[string]any{"theme": "pastel"}).JSON(); !reflect.DeepEqual(got, map[string]any{"theme": "pastel"}) {
		t.Fatalf("theme = %v", got)
	}
	if got := a.Get("/settings/theme/family").JSON(); !reflect.DeepEqual(got, map[string]any{"theme": "pastel"}) {
		t.Fatalf("theme = %v", got)
	}
	wantError(t, a.Do("PUT", "/settings/theme/family", map[string]any{"theme": "daely"}), 422, "unknown_theme")
	// Picking again changes the one setting, it doesn't add another
	a.Do("PUT", "/settings/theme/family", map[string]any{"theme": "light"})
	if n := count(t, s, "SELECT count(*) FROM system_settings WHERE key = 'family_dashboard_theme'"); n != 1 {
		t.Fatalf("%d settings", n)
	}
}

func TestAChildReadsButCannotPickIt(t *testing.T) {
	s := apitest.New(t)
	s.AddPerson("Kim", "Child")
	kim := s.As("Kim")
	if got := kim.Get("/settings/theme/family").JSON(); !reflect.DeepEqual(got, map[string]any{"theme": "aurora"}) {
		t.Fatalf("theme = %v", got)
	}
	wantStatus(t, kim.Do("PUT", "/settings/theme/family", map[string]any{"theme": "light"}), 403)
}

func TestAStoredThemeNoLongerKnownReadsAsAurora(t *testing.T) {
	s := apitest.New(t)
	exec(t, s, "INSERT INTO system_settings (key, value) VALUES ('family_dashboard_theme', 'neon')")
	if got := s.As(admin).Get("/settings/theme/family").JSON(); !reflect.DeepEqual(got, map[string]any{"theme": "aurora"}) {
		t.Fatalf("theme = %v", got)
	}
}
