package build

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jbrodriguez/ssg/internal/config"
	"github.com/jbrodriguez/ssg/internal/content"
	"github.com/jbrodriguez/ssg/internal/render"
)

var testSite = &render.Site{
	URL:         "https://example.com",
	Title:       "Ana Example",
	Author:      "Ana Example",
	Description: "Writer",
	AuthorURL:   "https://example.com/about/",
	Socials:     []render.Social{{Title: "GitHub", URL: "https://github.com/ana"}},
}

func TestSeoForSingle(t *testing.T) {
	s := seoForSingle(testSite, "About :: Ana Example", "/about/", "Who Ana is")
	if s.Canonical != "https://example.com/about/" {
		t.Errorf("Canonical = %q, want the page's own URL", s.Canonical)
	}
	if s.Description != "Who Ana is" {
		t.Errorf("Description = %q, want the front matter's", s.Description)
	}
	if s.Robots != "" {
		t.Errorf("Robots = %q, want empty", s.Robots)
	}

	s = seoForSingle(testSite, "Now :: Ana Example", "/now/", "")
	if s.Description != "Writer" {
		t.Errorf("Description without front matter = %q, want the site's", s.Description)
	}
}

func TestSeoFor404(t *testing.T) {
	s := seoFor404(testSite)
	if s.Canonical != "" {
		t.Errorf("Canonical = %q, want none", s.Canonical)
	}
	if s.Robots != "noindex" {
		t.Errorf("Robots = %q, want noindex", s.Robots)
	}
	if s.Title != "404 :: Ana Example" {
		t.Errorf("Title = %q", s.Title)
	}
}

func TestSeoForTag(t *testing.T) {
	s := seoForTag(testSite, "go", true)
	if s.Title != "Posts tagged #go :: Ana Example" {
		t.Errorf("Title = %q", s.Title)
	}
	if s.Canonical != "https://example.com/tag/go/" {
		t.Errorf("Canonical = %q", s.Canonical)
	}
	if s.Robots != "" {
		t.Errorf("indexed tag: Robots = %q, want empty", s.Robots)
	}
	if s := seoForTag(testSite, "go", false); s.Robots != "noindex,follow" {
		t.Errorf("small tag: Robots = %q, want noindex,follow", s.Robots)
	}
	if s := seoForTagsIndex(testSite); s.Title != "Tags :: Ana Example" {
		t.Errorf("tag index Title = %q", s.Title)
	}
}

func TestTagIndexed(t *testing.T) {
	two := make([]*content.Post, 2)
	three := make([]*content.Post, 3)
	if !tagIndexed(&config.Config{}, two) {
		t.Error("min 0 must index every tag")
	}
	cfg := &config.Config{TagIndexMinPosts: 3}
	if tagIndexed(cfg, two) {
		t.Error("min 3: a tag with 2 posts must not be indexed")
	}
	if !tagIndexed(cfg, three) {
		t.Error("min 3: a tag with 3 posts must be indexed")
	}
}

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestWriteSitemap(t *testing.T) {
	newer := &content.Post{Slug: "b", Date: day("2026-03-01"), Tags: []string{"go", "solo"}}
	older := &content.Post{Slug: "a", Date: day("2026-01-01"), Tags: []string{"go"}}
	posts := []*content.Post{newer, older}

	read := func(cfg *config.Config) map[string]string {
		t.Helper()
		cfg.DistDir = t.TempDir()
		if err := writeSitemap(cfg, testSite, posts, content.PostsByTag(posts)); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(cfg.DistDir, "sitemap-0.xml"))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			URLs []struct {
				Loc     string `xml:"loc"`
				LastMod string `xml:"lastmod"`
			} `xml:"url"`
		}
		if err := xml.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, u := range doc.URLs {
			got[u.Loc] = u.LastMod
		}
		return got
	}

	all := read(&config.Config{})
	if len(all) != 5+2+2 {
		t.Errorf("min 0: %d URLs, want 9 (5 fixed, 2 posts, 2 tags): %v", len(all), all)
	}
	if got := all["https://example.com/tag/go/"]; got != "2026-03-01" {
		t.Errorf("tag lastmod = %q, want the newest post's date 2026-03-01", got)
	}
	if got := all["https://example.com/posts/a/"]; got != "2026-01-01" {
		t.Errorf("post lastmod = %q", got)
	}

	some := read(&config.Config{TagIndexMinPosts: 2})
	if _, ok := some["https://example.com/tag/solo/"]; ok {
		t.Error("min 2: the one-post tag must leave the sitemap")
	}
	if _, ok := some["https://example.com/tag/go/"]; !ok {
		t.Error("min 2: the two-post tag must stay in the sitemap")
	}
}
