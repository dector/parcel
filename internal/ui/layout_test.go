package ui

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestAppLayout(t *testing.T) {
	ctx := templ.WithChildren(t.Context(), templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<main>Page content</main>")
		return err
	}))

	var out strings.Builder
	if err := AppLayout("Parcel & more", "Catalog", "/assets/catalog.css").Render(ctx, &out); err != nil {
		t.Fatal(err)
	}

	html := out.String()
	for _, want := range []string{
		"<title>Parcel &amp; more</title>",
		`href="/assets/app.css"`,
		`href="/assets/catalog.css"`,
		`aria-current="page">Catalog</a>`,
		"<main>Page content</main>",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("layout missing %q", want)
		}
	}
	if strings.Index(html, "/assets/app.css") > strings.Index(html, "/assets/catalog.css") {
		t.Error("shared stylesheet must load before page stylesheet")
	}
}
