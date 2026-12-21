// Package mails holds the words of the app's mails, in German and English: short and friendly. Each returns the
// subject and the plain text; the mailer makes the HTML part. An empty link leaves the link out.
package mails

import (
	"database/sql"
	"strings"
)

// Lang is the language of a mail: the person's preferred language when it is "de" or "en", else the family's default
// when that is one of them, else German.
func Lang(preferred sql.NullString, familyDefault string) string {
	if preferred.Valid && (preferred.String == "de" || preferred.String == "en") {
		return preferred.String
	}
	if familyDefault == "de" || familyDefault == "en" {
		return familyDefault
	}
	return "de"
}

// Reminder is the 07:00 mail: the person's tasks for today.
func Reminder(lang, nickname string, tasks []string, link string) (subject, text string) {
	var list strings.Builder
	for _, task := range tasks {
		list.WriteString("- " + task + "\n")
	}
	if lang == "en" {
		subject = "Your Daily Chores Await!"
		text = "Hi " + nickname + ",\n\nThese chores are waiting for you today:\n" + list.String()
		if link != "" {
			text += "\nOpen the app:\n" + link + "\n"
		}
		return subject, text
	}
	subject = "Deine Aufgaben für heute warten!"
	text = "Hallo " + nickname + ",\n\nDiese Aufgaben warten heute auf dich:\n" + list.String()
	if link != "" {
		text += "\nApp öffnen:\n" + link + "\n"
	}
	return subject, text
}

// ApprovalNeeded is the mail to a parent when a child's task waits for approval.
func ApprovalNeeded(lang, child, task, link string) (subject, text string) {
	if lang == "en" {
		subject = "Approval Required: " + task
		text = child + " has completed \"" + task + "\" and is waiting for your approval.\n"
		if link != "" {
			text += "\nOpen the app:\n" + link + "\n"
		}
		return subject, text
	}
	subject = "Genehmigung nötig: " + task
	text = child + " hat \"" + task + "\" erledigt und wartet auf deine Genehmigung.\n"
	if link != "" {
		text += "\nApp öffnen:\n" + link + "\n"
	}
	return subject, text
}

// Test is the mail of the Settings page's test button.
func Test(lang string) (subject, text string) {
	if lang == "en" {
		return "Test mail from Chores", "This is a test mail. Mails from the chore app reach you.\n"
	}
	return "Testmail von Aufgaben", "Das ist eine Testmail. Mails aus der Aufgaben-App erreichen dich.\n"
}
