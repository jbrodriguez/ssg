package config

import (
	"os"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(ConfigFile, []byte(`site_url = "https://example.com"`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.TagIndexMinPosts != 0 || c.RSSItems != 0 {
		t.Errorf("tag_index_min_posts = %d, rss_items = %d: both must default to 0 (off)", c.TagIndexMinPosts, c.RSSItems)
	}
	if c.AuthorURL != "https://example.com/" {
		t.Errorf("author_url = %q, want the home page", c.AuthorURL)
	}
}

func TestLoadKeys(t *testing.T) {
	t.Chdir(t.TempDir())
	toml := `site_url = "https://example.com"
tag_index_min_posts = 3
rss_items = 30
author_url = "https://example.com/about/"
`
	if err := os.WriteFile(ConfigFile, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.TagIndexMinPosts != 3 || c.RSSItems != 30 || c.AuthorURL != "https://example.com/about/" {
		t.Errorf("got %d, %d, %q", c.TagIndexMinPosts, c.RSSItems, c.AuthorURL)
	}
}
