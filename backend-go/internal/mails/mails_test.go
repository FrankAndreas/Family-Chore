package mails_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/mails"
)

func TestMailTexts(t *testing.T) {
	subject, text := mails.Reminder("en", "Ben", []string{"Dishes", "Bins"}, "https://c.example")
	if subject != "Your Daily Chores Await!" || !strings.Contains(text, "Hi Ben") || !strings.Contains(text, "Dishes") ||
		!strings.Contains(text, "Bins") || !strings.Contains(text, "https://c.example") {
		t.Errorf("%q %q", subject, text)
	}
	subject, text = mails.Reminder("de", "Ben", []string{"Dishes", "Bins"}, "")
	if subject != "Deine Aufgaben für heute warten!" || !strings.HasPrefix(text, "Hallo Ben") || strings.Contains(text, "http") {
		t.Errorf("%q %q", subject, text)
	}
	subject, text = mails.ApprovalNeeded("en", "Ben", "Dishes", "")
	if subject != "Approval Required: Dishes" || !strings.Contains(text, "Ben") || strings.Contains(text, "http") {
		t.Errorf("%q %q", subject, text)
	}
	subject, text = mails.ApprovalNeeded("de", "Ben", "Dishes", "https://c.example")
	if subject != "Genehmigung nötig: Dishes" || !strings.Contains(text, "Ben") || !strings.Contains(text, "https://c.example") {
		t.Errorf("%q %q", subject, text)
	}
	for _, lang := range []string{"en", "de"} {
		if subject, text := mails.Test(lang); subject == "" || text == "" {
			t.Errorf("%s: empty test mail", lang)
		}
	}
}

func TestLang(t *testing.T) {
	for name, tc := range map[string]struct {
		preferred sql.NullString
		family    string
		want      string
	}{
		"unknown falls to the family": {sql.NullString{String: "fr", Valid: true}, "en", "en"},
		"en":                          {sql.NullString{String: "en", Valid: true}, "de", "en"},
		"de":                          {sql.NullString{String: "de", Valid: true}, "en", "de"},
		"null, no default":            {sql.NullString{}, "", "de"},
		"null, family en":             {sql.NullString{}, "en", "en"},
		"junk family":                 {sql.NullString{}, "xx", "de"},
	} {
		if got := mails.Lang(tc.preferred, tc.family); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
