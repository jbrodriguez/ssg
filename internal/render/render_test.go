package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestRenderer parses one template file with the given text.
func newTestRenderer(t *testing.T, text string) *Renderer {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "t.html"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := New(dir, "https://example.com", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func execute(t *testing.T, r *Renderer, data any) string {
	t.Helper()
	var b strings.Builder
	if err := r.Execute(&b, "t", data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestJSONLDIsWrittenVerbatim(t *testing.T) {
	r := newTestRenderer(t, `{{define "t"}}<script type="application/ld+json">{{.SEO.JSONLD}}</script>{{end}}`)
	data := PageData{SEO: SEO{JSONLD: `{"@type":"Person","name":"Ana \u003c"}`}}
	got := execute(t, r, data)
	want := `<script type="application/ld+json">{"@type":"Person","name":"Ana \u003c"}</script>`
	if got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
}
