package pages

import (
	"strings"
	"testing"

	"parcel/internal/store"
)

func TestCatalogRendersIconsInline(t *testing.T) {
	var out strings.Builder
	if err := Catalog(nil, false).Render(t.Context(), &out); err != nil {
		t.Fatal(err)
	}

	html := out.String()
	want := 4 // Brand, upload, catalog actions, and New.
	if got := strings.Count(html, `<svg class="icon"`); got != want {
		t.Errorf("catalog rendered %d inline icons, want %d", got, want)
	}
	if strings.Contains(html, "Material+Symbols") || strings.Contains(html, "material-symbols-outlined") {
		t.Error("catalog still depends on the external icon font")
	}
}

func TestCatalogShowsStoredApps(t *testing.T) {
	apps := []store.CatalogApplication{{UID: "stored-id", Name: "Stored app"}}
	var out strings.Builder
	if err := Catalog(apps, false).Render(t.Context(), &out); err != nil {
		t.Fatal(err)
	}

	html := out.String()
	if !strings.Contains(html, `class="app-row stored-app" href="/apps/stored-id"`) {
		t.Fatal("expected a linked stored app")
	}
	if !strings.Contains(html, "No APK uploads yet") {
		t.Error("stored app without a build should show its upload status")
	}
}
