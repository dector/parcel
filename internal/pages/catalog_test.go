package pages

import (
	"strings"
	"testing"

	"parcel/internal/store"
)

func TestCatalogRendersIconsInline(t *testing.T) {
	var out strings.Builder
	if err := Catalog(nil).Render(t.Context(), &out); err != nil {
		t.Fatal(err)
	}

	html := out.String()
	want := len(mockApplications) + 4 // Brand, upload, catalog actions, and New.
	if got := strings.Count(html, `<svg class="icon"`); got != want {
		t.Errorf("catalog rendered %d inline icons, want %d", got, want)
	}
	if strings.Contains(html, "Material+Symbols") || strings.Contains(html, "material-symbols-outlined") {
		t.Error("catalog still depends on the external icon font")
	}
}

func TestCatalogShowsStoredAppsBeforeSamples(t *testing.T) {
	apps := []store.CatalogApplication{{UID: "stored-id", Name: "Stored app"}}
	var out strings.Builder
	if err := Catalog(apps).Render(t.Context(), &out); err != nil {
		t.Fatal(err)
	}

	html := out.String()
	stored := strings.Index(html, `class="app-row stored-app" href="/apps/stored-id"`)
	sample := strings.Index(html, `class="app-row selected sample-data"`)
	if stored < 0 || sample < 0 || stored >= sample {
		t.Fatal("expected a linked stored app before the grayscale sample rows")
	}
	if !strings.Contains(html[stored:sample], "No Android package yet") {
		t.Error("stored app without a package should show its package status")
	}
}
