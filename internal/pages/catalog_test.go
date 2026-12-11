package pages

import (
	"strings"
	"testing"
)

func TestCatalogRendersIconsInline(t *testing.T) {
	var out strings.Builder
	if err := Catalog().Render(t.Context(), &out); err != nil {
		t.Fatal(err)
	}

	html := out.String()
	want := len(mockApplications) + 2 // Brand and upload icons in the header.
	if got := strings.Count(html, `<svg class="icon"`); got != want {
		t.Errorf("catalog rendered %d inline icons, want %d", got, want)
	}
	if strings.Contains(html, "Material+Symbols") || strings.Contains(html, "material-symbols-outlined") {
		t.Error("catalog still depends on the external icon font")
	}
}
