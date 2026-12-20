package settings_test

import (
	"sync"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/apitest"
	"github.com/frankandreas/family-chore/backend-go/internal/settings"
)

// Ports of the settings tests of tests/unit/test_crud_system.py.

func ptr(s string) *string { return &s }

func TestSystemSettingsCycle(t *testing.T) {
	s := apitest.New(t)
	ctx := t.Context()
	// 1. Set new setting
	set, err := settings.Set(ctx, s.DB.Q, "theme", "dark", ptr("Theme preference"))
	if err != nil {
		t.Fatal(err)
	}
	if set.Key != "theme" || set.Value != "dark" || set.Description.String != "Theme preference" {
		t.Fatalf("set = %+v", set)
	}
	// 2. Get setting
	fetched, ok, err := settings.Get(ctx, s.DB.Q, "theme")
	if err != nil || !ok || fetched.Value != "dark" {
		t.Fatalf("fetched = %+v, %v, %v", fetched, ok, err)
	}
	// 3. Update setting
	updated, err := settings.Set(ctx, s.DB.Q, "theme", "light", nil)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Value != "light" {
		t.Fatalf("updated = %+v", updated)
	}
	// Description should persist if not provided
	if updated.Description.String != "Theme preference" {
		t.Fatalf("description = %q", updated.Description.String)
	}
}

func TestAnEmptyDescriptionLeavesTheOldOne(t *testing.T) {
	// Python's `if description:`
	s := apitest.New(t)
	settings.Set(t.Context(), s.DB.Q, "theme", "dark", ptr("Theme preference"))
	updated, err := settings.Set(t.Context(), s.DB.Q, "theme", "light", ptr(""))
	if err != nil || updated.Description.String != "Theme preference" {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	// A new setting with no description has NULL
	created, err := settings.Set(t.Context(), s.DB.Q, "other", "x", nil)
	if err != nil || created.Description.Valid {
		t.Fatalf("created = %+v, %v", created, err)
	}
}

func TestSetSystemSettingWhenAnotherRequestCreatedItFirst(t *testing.T) {
	// Two first page loads ask for the default language at once and both create it: the second must not fail
	// (UNIQUE system_settings.key, seen in the browser tests 2026-11-29). Python faked the first read finding nothing;
	// here many callers race on a new key.
	s := apitest.New(t)
	ctx := t.Context()
	if _, err := settings.Set(ctx, s.DB.Q, "default_language", "de", nil); err != nil {
		t.Fatal(err)
	}
	if setting, err := settings.Set(ctx, s.DB.Q, "default_language", "en", nil); err != nil || setting.Value != "en" {
		t.Fatalf("setting = %+v, %v", setting, err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := settings.Set(ctx, s.DB.Q, "fresh", "x", ptr("d"))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := s.Count(`SELECT count(*) FROM system_settings WHERE "key" = 'fresh'`); n != 1 {
		t.Fatalf("%d rows", n)
	}
	got, _, _ := settings.Get(ctx, s.DB.Q, "default_language")
	if got.Value != "en" {
		t.Fatalf("value = %q", got.Value)
	}
}
