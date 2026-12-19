package render

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jbrodriguez/ssg/internal/content"
	"github.com/jbrodriguez/ssg/internal/images"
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

func TestPictureAttributes(t *testing.T) {
	v := &images.Variants{SrcWidth: 800, SrcHeight: 400, Sizes: []images.Variant{
		{Width: 400, URL: "/_images/a-400.jpg", WebP: "/_images/a-400.webp"},
		{Width: 800, URL: "/_images/a-800.jpg", WebP: "/_images/a-800.webp"},
	}}
	p := &content.Post{Slug: "a", Title: "A"}
	r := newTestRenderer(t, `{{define "t"}}{{cover .Post "alt" "c" "100vw"}}|{{template "card" (card .Post false)}}|{{template "card" (cardLazy .Post false)}}{{end}}`+
		`{{define "card"}}{{if .Lazy}}{{thumbLazy .Post "c"}}{{else}}{{thumb .Post "c"}}{{end}}{{end}}`)
	r.SetCovers(map[string]*images.Variants{"a": v}, nil)
	parts := strings.Split(execute(t, r, PageData{Post: p}), "|")

	cover, eager, lazy := parts[0], parts[1], parts[2]
	for name, html := range map[string]string{"cover": cover, "card": eager, "lazy card": lazy} {
		if strings.Count(html, `decoding="async"`) != 1 {
			t.Errorf("%s: want one decoding=async: %s", name, html)
		}
	}
	if !strings.Contains(cover, `fetchpriority="high"`) || strings.Contains(cover, "loading=") {
		t.Errorf("cover: want fetchpriority=high and no loading: %s", cover)
	}
	if strings.Contains(eager, "loading=") || strings.Contains(eager, "fetchpriority") {
		t.Errorf("card: want neither loading nor fetchpriority: %s", eager)
	}
	if !strings.Contains(lazy, `loading="lazy"`) || strings.Contains(lazy, "fetchpriority") {
		t.Errorf("lazy card: want loading=lazy only: %s", lazy)
	}
}

func TestPictureOfStaticImage(t *testing.T) {
	static := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	f, err := os.Create(filepath.Join(static, "project.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()

	r := newTestRenderer(t, `{{define "t"}}{{picture "/static/project.png" "Project" "c" "400px" ""}}|{{picture "/static/project.png" "Project" "c" "400px" "high"}}{{end}}`)
	dist := t.TempDir()
	r.SetAssets(images.New(filepath.Join(dist, "_images"), []int{400, 800}), static, dist)
	plain, first, _ := strings.Cut(execute(t, r, PageData{}), "|")
	if strings.Contains(plain, "fetchpriority") {
		t.Errorf("no priority: want no fetchpriority: %s", plain)
	}
	if !strings.Contains(first, `fetchpriority="high"`) {
		t.Errorf("priority high: want fetchpriority=high: %s", first)
	}
	got := plain

	for _, want := range []string{
		`<source type="image/webp" srcset="/_images/project-`,
		`-400.webp 400w, /_images/project-`,
		`-1000.webp 1000w"`,
		`width="1000" height="500"`,
		`alt="Project"`,
		`decoding="async"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}

	bad := newTestRenderer(t, `{{define "t"}}{{picture "/static/missing.png" "" "" "" ""}}{{end}}`)
	bad.SetAssets(images.New(filepath.Join(dist, "_images"), []int{400}), static, dist)
	if err := bad.Execute(&strings.Builder{}, "t", PageData{}); err == nil {
		t.Error("a missing image must fail the build")
	}
}

func TestAsset(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "styles.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := newTestRenderer(t, `{{define "t"}}{{asset "/styles.css"}}{{end}}`)
	r.SetAssets(nil, "", dist)
	got := execute(t, r, PageData{})
	if !strings.HasPrefix(got, "/styles.css?v=") || len(got) != len("/styles.css?v=")+10 {
		t.Fatalf("asset = %q", got)
	}

	other := newTestRenderer(t, `{{define "t"}}{{asset "/styles.css"}}{{end}}`)
	if err := os.WriteFile(filepath.Join(dist, "styles.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	other.SetAssets(nil, "", dist)
	if changed := execute(t, other, PageData{}); changed == got {
		t.Errorf("hash did not change with the content: %q", changed)
	}
}
