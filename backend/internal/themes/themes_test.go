package themes_test

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"github.com/frankandreas/family-chore/backend-go/internal/themes"
)

func TestThemesMatchThePackage(t *testing.T) {
	// The backend knows exactly the themes of the installed family-hub-theme (light themes design 2026-11-29)
	index := filepath.Join("..", "..", "..", "frontend", "node_modules", "family-hub-theme", "index.js")
	text, err := os.ReadFile(index)
	if os.IsNotExist(err) {
		t.Skip("frontend dependencies not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	listed := regexp.MustCompile(`THEMES = Object\.freeze\(\[([^\]]*)\]\)`).FindSubmatch(text)
	if listed == nil {
		t.Fatal("no THEMES list in the package")
	}
	var names []string
	for _, m := range regexp.MustCompile(`'([\w-]+)'`).FindAllSubmatch(listed[1], -1) {
		names = append(names, string(m[1]))
	}
	if !reflect.DeepEqual(themes.Themes, names) {
		t.Fatalf("themes = %v, the package's = %v", themes.Themes, names)
	}
}
