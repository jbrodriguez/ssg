package build

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

func TestSeoForPostDatesAndJSONLD(t *testing.T) {
	p := &content.Post{
		Slug:        "hello",
		Title:       "Hello </script>",
		Description: "First post",
		Date:        time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC),
	}
	s := seoForPost(testSite, p, nil)
	if s.Published != "2026-03-01T10:00:00Z" {
		t.Errorf("Published = %q", s.Published)
	}
	if s.Modified != "" {
		t.Errorf("Modified = %q, want empty without an updated date", s.Modified)
	}
	if strings.Contains(string(s.JSONLD), "</script>") {
		t.Errorf("JSON-LD can close its script element: %s", s.JSONLD)
	}

	var got map[string]any
	if err := json.Unmarshal([]byte(s.JSONLD), &got); err != nil {
		t.Fatalf("JSON-LD does not parse: %v\n%s", err, s.JSONLD)
	}
	want := map[string]any{
		"@context":         "https://schema.org",
		"@type":            "BlogPosting",
		"headline":         "Hello </script>",
		"description":      "First post",
		"image":            "https://example.com/static/jb.png",
		"datePublished":    "2026-03-01T10:00:00Z",
		"url":              "https://example.com/posts/hello/",
		"mainEntityOfPage": "https://example.com/posts/hello/",
		"author": map[string]any{
			"@type":  "Person",
			"name":   "Ana Example",
			"url":    "https://example.com/about/",
			"sameAs": []any{"https://github.com/ana"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("BlogPosting =\n%v\nwant\n%v", got, want)
	}

	p.Updated = time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC)
	s = seoForPost(testSite, p, nil)
	if s.Modified != "2026-04-02T00:00:00Z" || !strings.Contains(string(s.JSONLD), `"dateModified":"2026-04-02T00:00:00Z"`) {
		t.Errorf("updated post: Modified = %q, JSON-LD %s", s.Modified, s.JSONLD)
	}
}

func TestSeoForHomeJSONLD(t *testing.T) {
	s := seoForHome(testSite)
	var got struct {
		Context string           `json:"@context"`
		Graph   []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal([]byte(s.JSONLD), &got); err != nil {
		t.Fatalf("JSON-LD does not parse: %v\n%s", err, s.JSONLD)
	}
	if got.Context != "https://schema.org" || len(got.Graph) != 2 {
		t.Fatalf("home JSON-LD = %s", s.JSONLD)
	}
	if got.Graph[0]["@type"] != "WebSite" || got.Graph[0]["url"] != "https://example.com/" {
		t.Errorf("WebSite = %v", got.Graph[0])
	}
	if got.Graph[1]["@type"] != "Person" || got.Graph[1]["name"] != "Ana Example" {
		t.Errorf("Person = %v", got.Graph[1])
	}
	if s.Published != "" {
		t.Errorf("home Published = %q, want empty", s.Published)
	}
}

func TestWriteRSSLimit(t *testing.T) {
	posts := []*content.Post{
		{Slug: "c", Title: "C", Date: day("2026-03-01")},
		{Slug: "b", Title: "B", Date: day("2026-02-01")},
		{Slug: "a", Title: "A", Date: day("2026-01-01")},
	}
	count := func(cfg *config.Config) (int, string) {
		t.Helper()
		cfg.DistDir = t.TempDir()
		if err := writeRSS(cfg, testSite, posts, nil); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(cfg.DistDir, "posts", "rss.xml"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(b), "<item>"), string(b)
	}
	if n, _ := count(&config.Config{}); n != 3 {
		t.Errorf("rss_items 0: %d items, want all 3", n)
	}
	n, feed := count(&config.Config{RSSItems: 2})
	if n != 2 {
		t.Errorf("rss_items 2: %d items, want 2", n)
	}
	if !strings.Contains(feed, "/posts/c/") || strings.Contains(feed, "/posts/a/") {
		t.Errorf("rss_items 2 must keep the newest posts:\n%s", feed)
	}
	if !strings.Contains(feed, "<link>https://example.com/posts/</link>") {
		t.Errorf("channel link must end in a slash:\n%s", feed)
	}
}

func TestTwitterCreator(t *testing.T) {
	for in, want := range map[string]string{"ana": "@ana", "@ana": "@ana", "": ""} {
		if got := twitterCreator(in); got != want {
			t.Errorf("twitterCreator(%q) = %q, want %q", in, got, want)
		}
	}
}
