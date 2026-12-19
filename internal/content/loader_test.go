package content

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadPostsDropsEmptyTags(t *testing.T) {
	dir := t.TempDir()
	post := filepath.Join(dir, "hello")
	if err := os.Mkdir(post, 0o755); err != nil {
		t.Fatal(err)
	}
	md := "---\ntitle: Hello\ndate: 2026-03-01\ntags:\n  - go\n  - \n  - \"  \"\n  - notes\n---\nBody\n"
	if err := os.WriteFile(filepath.Join(post, "index.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	posts, err := LoadPosts(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := posts[0].Tags, []string{"go", "notes"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Tags = %q, want %q", got, want)
	}
}
