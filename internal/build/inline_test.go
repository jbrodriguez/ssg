package build

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
}

func TestLocalizeInlineImages(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	writePNG(t, filepath.Join(src, "a.png"), 300, 200)
	writePNG(t, filepath.Join(src, "b.png"), 300, 200)

	body := `<p><img src="./a.png" alt="A"></p>` +
		`<img src="b.png" width="150" alt="B" />` +
		`<img src="https://example.org/c.png" alt="C">` +
		`<img src="./missing.png" alt="D">`
	got, err := localizeInlineImages(body, src, dst, "/about/")
	if err != nil {
		t.Fatal(err)
	}
	want := `<p><img width="300" height="200" loading="lazy" decoding="async" src="/about/a.png" alt="A"></p>` +
		`<img src="/about/b.png" width="150" alt="B" />` +
		`<img src="https://example.org/c.png" alt="C">` +
		`<img src="./missing.png" alt="D">`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	for _, name := range []string{"a.png", "b.png"} {
		if _, err := os.Stat(filepath.Join(dst, name)); err != nil {
			t.Errorf("%s not copied: %v", name, err)
		}
	}
}
