// Package build orchestrates the full site build.
package build

import (
	"context"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/disintegration/imaging"

	"github.com/jbrodriguez/ssg/internal/config"
	"github.com/jbrodriguez/ssg/internal/content"
	"github.com/jbrodriguez/ssg/internal/feed"
	"github.com/jbrodriguez/ssg/internal/images"
	"github.com/jbrodriguez/ssg/internal/render"
	"github.com/jbrodriguez/ssg/internal/serve"
	"github.com/jbrodriguez/ssg/internal/tailwind"
)

// Options controls runtime behavior of a build.
type Options struct {
	Serve bool
	Watch bool
	Port  int
}

// Run executes the build pipeline once, plus optionally serve and watch.
func Run(cfg *config.Config, opts Options) error {
	if err := buildOnce(cfg); err != nil {
		return err
	}
	if !opts.Serve {
		return nil
	}

	addr := fmt.Sprintf(":%d", opts.Port)
	if opts.Port == 0 {
		addr = ":4321"
	}
	srv := serve.New(cfg.DistDir, addr)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Run(ctx); err != nil {
			log.Printf("ssg: server: %v", err)
		}
	}()

	if opts.Watch {
		go func() {
			watchDirs := []string{cfg.ContentDir, cfg.ThemeDir, cfg.PublicDir}
			err := serve.Watch(watchDirs, 200*time.Millisecond, func() {
				log.Println("ssg: rebuilding (file change)")
				if err := buildOnce(cfg); err != nil {
					log.Printf("ssg: rebuild failed: %v", err)
					return
				}
				srv.Reload()
			})
			if err != nil {
				log.Printf("ssg: watcher: %v", err)
			}
		}()
	}

	wg.Wait()
	return nil
}

// buildOnce runs the full build pipeline a single time.
func buildOnce(cfg *config.Config) error {
	start := time.Now()

	if _, err := tailwind.Check(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DistDir, 0o755); err != nil {
		return err
	}

	posts, err := content.LoadPosts(cfg.PostsDir(), cfg.FilterDrafts)
	if err != nil {
		return err
	}
	log.Printf("ssg: loaded %d posts", len(posts))

	r, err := render.New(cfg.TemplatesDir(), cfg.SiteURL, cfg.ChromaLight, cfg.ChromaDark)
	if err != nil {
		return fmt.Errorf("parse templates: %w", err)
	}

	// Render markdown bodies up-front.
	for _, p := range posts {
		body, err := content.Body(p.Path)
		if err != nil {
			return fmt.Errorf("read body %s: %w", p.Path, err)
		}
		html, err := r.RenderMarkdown(body)
		if err != nil {
			return fmt.Errorf("render markdown %s: %w", p.Path, err)
		}
		p.HTML = html
	}

	// Image pipeline: process every post cover plus the site-wide default.
	pipeline := images.New(cfg.ImagesOutDir(), cfg.ImageWidths)
	covers := map[string]*images.Variants{}
	for _, p := range posts {
		if p.Cover == "" {
			continue
		}
		coverSrc := filepath.Join(filepath.Dir(p.Path), p.Cover)
		v, err := pipeline.Process(coverSrc)
		if err != nil {
			log.Printf("ssg: cover for %s (%s): %v", p.Slug, p.Cover, err)
			continue
		}
		covers[p.Slug] = v
	}

	defaultCoverSrc := filepath.Join(cfg.StaticDir(), "default-post-header-img.jpg")
	fallback, err := pipeline.Process(defaultCoverSrc)
	if err != nil {
		log.Printf("ssg: default cover: %v", err)
	}
	r.SetCovers(covers, fallback)
	r.SetAssets(pipeline, cfg.StaticDir(), cfg.DistDir)
	log.Printf("ssg: processed %d covers (+ default)", len(covers))

	// CSS. The stylesheet, static files and fonts are written before the
	// pages, so the asset template function can hash them.
	cssOut := filepath.Join(cfg.DistDir, "styles.css")
	if err := tailwind.Build(cfg.CSSEntry(), cssOut); err != nil {
		return fmt.Errorf("tailwind: %w", err)
	}
	cssFile, err := os.OpenFile(cssOut, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open css for chroma append: %w", err)
	}
	if _, err := cssFile.WriteString("\n/* syntax highlighting */\n"); err != nil {
		cssFile.Close()
		return err
	}
	if err := r.WriteChromaCSS(cssFile); err != nil {
		cssFile.Close()
		return fmt.Errorf("chroma css: %w", err)
	}
	cssFile.Close()
	log.Printf("ssg: built %s", cssOut)

	// Static assets and fonts
	if err := copyDir(cfg.StaticDir(), filepath.Join(cfg.DistDir, "static")); err != nil {
		return fmt.Errorf("copy static: %w", err)
	}
	if err := copyDir(cfg.FontsDir(), filepath.Join(cfg.DistDir, "fonts")); err != nil {
		return fmt.Errorf("copy fonts: %w", err)
	}

	site := siteFromConfig(cfg)
	tags := content.TagsFromPosts(posts)
	byTag := content.PostsByTag(posts)

	if err := renderPosts(r, cfg, site, posts, byTag, covers); err != nil {
		return err
	}
	if err := renderHome(r, cfg, site, posts, tags); err != nil {
		return err
	}
	if err := renderPostsIndex(r, cfg, site, posts, tags); err != nil {
		return err
	}
	if err := renderTagPages(r, cfg, site, byTag, tags); err != nil {
		return err
	}
	if err := renderTagsIndex(r, cfg, site, posts, tags); err != nil {
		return err
	}
	singles, err := discoverSingles(cfg.ContentDir)
	if err != nil {
		return fmt.Errorf("discover pages: %w", err)
	}
	for _, name := range singles {
		out := filepath.Join(cfg.DistDir, name, "index.html")
		if err := renderSingle(r, cfg, site, name, filepath.Join(name, "index.md"), out); err != nil {
			log.Printf("ssg: %s: %v", name, err)
		}
	}
	if err := render404(r, cfg, site); err != nil {
		return err
	}
	if err := writeRSS(cfg, site, posts, covers); err != nil {
		return err
	}
	if err := writeSitemap(cfg, site, posts, byTag); err != nil {
		return err
	}

	if err := copyDir(cfg.PublicDir, cfg.DistDir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("copy public: %w", err)
	}

	log.Printf("ssg: build complete in %s", time.Since(start).Round(time.Millisecond))
	return nil
}

func renderPosts(r *render.Renderer, cfg *config.Config, site *render.Site, posts []*content.Post, byTag map[string][]*content.Post, covers map[string]*images.Variants) error {
	for _, p := range posts {
		similar := content.SimilarPosts(p, byTag, 6)
		out := filepath.Join(cfg.DistDir, "posts", p.Slug, "index.html")
		// Copy co-located body images and rewrite their src to absolute
		// /posts/<slug>/foo.png so they resolve regardless of trailing slash.
		if rewritten, err := localizeInlineImages(string(p.HTML), filepath.Dir(p.Path), filepath.Dir(out), p.URL()); err != nil {
			log.Printf("ssg: copy post %s images: %v", p.Slug, err)
		} else {
			p.HTML = template.HTML(rewritten)
		}
		data := render.PageData{
			Site:    site,
			Section: "posts",
			SEO:     seoForPost(site, p, covers[p.Slug]),
			Post:    p,
			Cover:   covers[p.Slug],
			Similar: similar,
		}
		if err := r.ExecuteToFile("post", out, data); err != nil {
			return fmt.Errorf("render post %s: %w", p.Slug, err)
		}
	}
	log.Printf("ssg: rendered %d post pages", len(posts))
	return nil
}

func renderHome(r *render.Renderer, cfg *config.Config, site *render.Site, posts []*content.Post, tags []content.TagCount) error {
	latest := posts
	if len(latest) > cfg.PostsPerPage {
		latest = latest[:cfg.PostsPerPage]
	}
	topTags := tags
	if len(topTags) > 20 {
		topTags = topTags[:20]
	}
	data := render.PageData{
		Site:    site,
		Section: "",
		SEO:     seoForHome(site),
		Posts:   latest,
		Tags:    topTags,
	}
	out := filepath.Join(cfg.DistDir, "index.html")
	if err := r.ExecuteToFile("index", out, data); err != nil {
		return fmt.Errorf("render home: %w", err)
	}
	log.Printf("ssg: rendered home")
	return nil
}

func renderPostsIndex(r *render.Renderer, cfg *config.Config, site *render.Site, posts []*content.Post, tags []content.TagCount) error {
	per := cfg.PostsPerPage
	total := (len(posts) + per - 1) / per
	topTags := tags
	if len(topTags) > 20 {
		topTags = topTags[:20]
	}
	for i := 0; i < total; i++ {
		startIdx := i * per
		endIdx := startIdx + per
		if endIdx > len(posts) {
			endIdx = len(posts)
		}
		pageNum := i + 1
		var prev, next string
		if pageNum > 1 {
			if pageNum == 2 {
				prev = "/posts/"
			} else {
				prev = fmt.Sprintf("/posts/page/%d/", pageNum-1)
			}
		}
		if pageNum < total {
			next = fmt.Sprintf("/posts/page/%d/", pageNum+1)
		}
		data := render.PageData{
			Site:       site,
			Section:    "posts",
			SEO:        seoForPostsPage(site, pageNum, total),
			Posts:      posts[startIdx:endIdx],
			PageNum:    pageNum,
			TotalPages: total,
			PrevURL:    prev,
			NextURL:    next,
			Tags:       topTags,
		}
		var out string
		if pageNum == 1 {
			out = filepath.Join(cfg.DistDir, "posts", "index.html")
		} else {
			out = filepath.Join(cfg.DistDir, "posts", "page", fmt.Sprintf("%d", pageNum), "index.html")
		}
		if err := r.ExecuteToFile("posts_index", out, data); err != nil {
			return fmt.Errorf("render posts page %d: %w", pageNum, err)
		}
	}
	log.Printf("ssg: rendered %d posts-index pages", total)
	return nil
}

func renderTagPages(r *render.Renderer, cfg *config.Config, site *render.Site, byTag map[string][]*content.Post, allTags []content.TagCount) error {
	for tag, posts := range byTag {
		// "Other common tags" excludes the current one
		others := make([]content.TagCount, 0, len(allTags))
		for _, t := range allTags {
			if t.Name != tag {
				others = append(others, t)
			}
		}
		if len(others) > 20 {
			others = others[:20]
		}
		data := render.PageData{
			Site:       site,
			Section:    "posts",
			SEO:        seoForTag(site, tag, tagIndexed(cfg, posts)),
			Posts:      posts,
			CurrentTag: tag,
			Tags:       others,
		}
		out := filepath.Join(cfg.DistDir, "tag", tag, "index.html")
		if err := r.ExecuteToFile("tag", out, data); err != nil {
			return fmt.Errorf("render tag %s: %w", tag, err)
		}
	}
	log.Printf("ssg: rendered %d tag pages", len(byTag))
	return nil
}

func renderTagsIndex(r *render.Renderer, cfg *config.Config, site *render.Site, posts []*content.Post, tags []content.TagCount) error {
	recent := posts
	if len(recent) > 4 {
		recent = recent[:4]
	}
	data := render.PageData{
		Site:    site,
		Section: "",
		SEO:     seoForTagsIndex(site),
		Posts:   recent,
		Tags:    tags,
	}
	out := filepath.Join(cfg.DistDir, "tag", "index.html")
	if err := r.ExecuteToFile("tags_index", out, data); err != nil {
		return fmt.Errorf("render tags index: %w", err)
	}
	log.Printf("ssg: rendered tags index")
	return nil
}

// reservedSections are content-dir names that are not standalone pages: posts
// is the blog tree; tag and page are generated route namespaces.
var reservedSections = map[string]bool{"posts": true, "tag": true, "page": true}

// discoverSingles returns the immediate content-dir subdirectories that hold an
// index.md and aren't reserved route namespaces. Each renders to a standalone
// page at /<name>/, so adding one (e.g. /now/) is just dropping a folder in
// content/ — no code change. Names are sorted for deterministic build order.
func discoverSingles(contentDir string) ([]string, error) {
	entries, err := os.ReadDir(contentDir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() || reservedSections[e.Name()] {
			continue
		}
		if _, err := os.Stat(filepath.Join(contentDir, e.Name(), "index.md")); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func renderSingle(r *render.Renderer, cfg *config.Config, site *render.Site, section, relPath, outPath string) error {
	srcPath := filepath.Join(cfg.ContentDir, relPath)
	page, err := content.LoadSingle(srcPath)
	if err != nil {
		return err
	}
	title := page.Title
	if title == "" {
		title = section
	}
	html, err := r.RenderMarkdown(page.Body)
	if err != nil {
		return err
	}
	// Copy referenced body images and rewrite their src to absolute
	// /<section>/foo.jpg so they resolve regardless of trailing slash.
	if rewritten, err := localizeInlineImages(string(html), filepath.Dir(srcPath), filepath.Dir(outPath), "/"+section+"/"); err != nil {
		log.Printf("ssg: copy %s assets: %v", section, err)
	} else {
		html = template.HTML(rewritten)
	}
	data := render.PageData{
		Site:     site,
		Section:  section,
		SEO:      seoForSingle(site, title+" :: "+site.Title, "/"+section+"/", page.Description),
		Title:    title,
		BodyHTML: html,
	}
	if err := r.ExecuteToFile("markdown_page", outPath, data); err != nil {
		return fmt.Errorf("render %s: %w", section, err)
	}
	log.Printf("ssg: rendered %s", section)
	return nil
}

var (
	// imgTagRe matches a whole <img> tag in rendered HTML.
	imgTagRe = regexp.MustCompile(`<img\b[^>]*>`)
	// srcAttrRe captures the src attribute of an <img> tag.
	srcAttrRe = regexp.MustCompile(`\ssrc="([^"]+)"`)
	// sizeAttrRe finds a width or height attribute in an <img> tag.
	sizeAttrRe = regexp.MustCompile(`\s(?:width|height)=`)
)

// localizeInlineImages copies the relative-path images referenced by <img>
// tags in a rendered body from srcDir into dstDir, and rewrites their src to
// an absolute URL (basePath + name). Relative srcs like ./foo.png only
// resolve when the page is served with a trailing slash, which neither the
// dev server nor Cloudflare guarantees; absolute paths are slash-agnostic.
// A copied image whose tag has neither width nor height gets both, read
// from the file, plus loading="lazy" and decoding="async", so the page does
// not shift as images arrive.
//
// It returns the rewritten body. Only co-located references are touched:
// absolute, remote, and data: sources are left alone, and only referenced
// files are copied (so unreferenced multi-MB cover sources don't bloat
// dist). basePath must end with "/".
func localizeInlineImages(body, srcDir, dstDir, basePath string) (string, error) {
	copied := make(map[string]bool)
	var copyErr error
	out := imgTagRe.ReplaceAllStringFunc(body, func(tag string) string {
		m := srcAttrRe.FindStringSubmatch(tag)
		if m == nil {
			return tag
		}
		src := m[1]
		if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") ||
			strings.HasPrefix(src, "//") || strings.HasPrefix(src, "/") ||
			strings.HasPrefix(src, "data:") {
			return tag
		}
		rel := filepath.FromSlash(strings.TrimPrefix(src, "./"))
		from := filepath.Join(srcDir, rel)
		if !copied[src] {
			if _, err := os.Stat(from); err != nil {
				log.Printf("ssg: referenced image not found: %s", from)
				return tag
			}
			if err := copyFile(from, filepath.Join(dstDir, rel)); err != nil {
				copyErr = err
				return tag
			}
			copied[src] = true
		}
		tag = strings.Replace(tag, m[0], ` src="`+basePath+filepath.ToSlash(rel)+`"`, 1)
		if sizeAttrRe.MatchString(tag) {
			return tag
		}
		w, h, err := imageSize(from)
		if err != nil {
			// SVG and other formats Go cannot decode keep their tag as is.
			return tag
		}
		return strings.Replace(tag, "<img", fmt.Sprintf(`<img width="%d" height="%d" loading="lazy" decoding="async"`, w, h), 1)
	})
	if copyErr != nil {
		return body, copyErr
	}
	return out, nil
}

// imageSize returns the width and height an image is displayed at, after
// its EXIF orientation is applied.
func imageSize(path string) (int, int, error) {
	img, err := imaging.Open(path, imaging.AutoOrientation(true))
	if err != nil {
		return 0, 0, err
	}
	b := img.Bounds()
	return b.Dx(), b.Dy(), nil
}

func writeRSS(cfg *config.Config, site *render.Site, posts []*content.Post, covers map[string]*images.Variants) error {
	f := &feed.Feed{
		Title:       site.Title,
		Description: "Recent content in Posts on " + site.Title,
		Link:        site.URL + "/posts/",
		SelfLink:    site.URL + "/posts/rss.xml",
		Language:    "en-us",
		LastBuild:   time.Now(),
	}
	if cfg.RSSItems > 0 && len(posts) > cfg.RSSItems {
		posts = posts[:cfg.RSSItems]
	}
	for _, p := range posts {
		var imgTag string
		if v := covers[p.Slug]; v != nil && len(v.Sizes) > 0 {
			largest := v.Largest()
			imgTag = fmt.Sprintf(
				`<img src="%s%s" alt="%s feature image" width="%d" height="%d" loading="lazy" decoding="async"/>`,
				site.URL, largest.URL, p.Title, largest.Width, v.AspectHeight(largest.Width))
		}
		f.Items = append(f.Items, feed.Item{
			Title:       p.Title,
			Link:        p.AbsURL(site.URL),
			PubDate:     p.Date,
			Description: p.Description,
			Content:     imgTag + string(p.HTML),
		})
	}
	out := filepath.Join(cfg.DistDir, "posts", "rss.xml")
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	fout, err := os.Create(out)
	if err != nil {
		return err
	}
	defer fout.Close()
	if err := f.WriteRSS(fout); err != nil {
		return fmt.Errorf("rss: %w", err)
	}
	log.Printf("ssg: wrote rss.xml (%d items)", len(f.Items))
	return nil
}

func writeSitemap(cfg *config.Config, site *render.Site, posts []*content.Post, byTag map[string][]*content.Post) error {
	urls := []feed.SitemapURL{
		{Loc: site.URL + "/"},
		{Loc: site.URL + "/posts/"},
		{Loc: site.URL + "/about/"},
		{Loc: site.URL + "/unbalanced/"},
		{Loc: site.URL + "/tag/"},
	}
	for _, p := range posts {
		urls = append(urls, feed.SitemapURL{Loc: p.AbsURL(site.URL), LastMod: p.Date})
	}
	tags := make([]string, 0, len(byTag))
	for tag := range byTag {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		tagged := byTag[tag]
		if !tagIndexed(cfg, tagged) {
			continue
		}
		// PostsByTag keeps posts newest first, so the first is the tag's latest.
		urls = append(urls, feed.SitemapURL{Loc: tagURL(site.URL, tag), LastMod: tagged[0].Date})
	}

	out0 := filepath.Join(cfg.DistDir, "sitemap-0.xml")
	f0, err := os.Create(out0)
	if err != nil {
		return err
	}
	if err := feed.WriteSitemap(f0, urls); err != nil {
		f0.Close()
		return fmt.Errorf("sitemap-0: %w", err)
	}
	f0.Close()

	outIdx := filepath.Join(cfg.DistDir, "sitemap-index.xml")
	fIdx, err := os.Create(outIdx)
	if err != nil {
		return err
	}
	if err := feed.WriteSitemapIndex(fIdx, []string{site.URL + "/sitemap-0.xml"}); err != nil {
		fIdx.Close()
		return fmt.Errorf("sitemap-index: %w", err)
	}
	fIdx.Close()
	log.Printf("ssg: wrote sitemap (%d urls)", len(urls))
	return nil
}

func render404(r *render.Renderer, cfg *config.Config, site *render.Site) error {
	data := render.PageData{
		Site:    site,
		Section: "",
		SEO:     seoFor404(site),
	}
	out := filepath.Join(cfg.DistDir, "404.html")
	if err := r.ExecuteToFile("notfound", out, data); err != nil {
		return fmt.Errorf("render 404: %w", err)
	}
	log.Printf("ssg: rendered 404")
	return nil
}

func siteFromConfig(cfg *config.Config) *render.Site {
	socials := make([]render.Social, len(cfg.Socials))
	for i, s := range cfg.Socials {
		socials[i] = render.Social{Title: s.Title, URL: s.URL}
	}
	return &render.Site{
		URL:         cfg.SiteURL,
		Domain:      cfg.SiteDomain,
		Title:       cfg.SiteTitle,
		Author:      cfg.SiteAuthor,
		Description: cfg.SiteDescription,
		Twitter:     cfg.TwitterHandle,
		Socials:     socials,
		AuthorURL:   cfg.AuthorURL,
	}
}

// SEO helpers --------------------------------------------------------------

func defaultSEO(site *render.Site) render.SEO {
	return render.SEO{
		Title:           site.Title,
		Description:     site.Description,
		Image:           site.URL + "/static/jb.png",
		ImageWidth:      512,
		ImageHeight:     512,
		ImageAlt:        "Cover picture for " + site.Title,
		Canonical:       site.URL + "/",
		OGType:          "website",
		Generator:       "ssg",
		Sitemap:         site.URL + "/sitemap-index.xml",
		RSSURL:          site.URL + "/posts/rss.xml",
		RSSTitle:        site.Title,
		TwitterHandle:   twitterCreator(site.Twitter),
		TwitterCardType: "summary_large_image",
	}
}

// twitterCreator returns the handle as twitter:creator expects it, with a
// leading @. An empty handle stays empty.
func twitterCreator(handle string) string {
	if handle == "" || strings.HasPrefix(handle, "@") {
		return handle
	}
	return "@" + handle
}

func seoForHome(site *render.Site) render.SEO {
	s := defaultSEO(site)
	s.Description = "The website of " + site.Author + ": " + site.Description
	s.JSONLD = homeJSONLD(site, s.Description)
	return s
}

func seoForPost(site *render.Site, p *content.Post, cover *images.Variants) render.SEO {
	s := defaultSEO(site)
	s.Title = fmt.Sprintf("%s :: %s", p.Title, site.Title)
	if p.Description != "" {
		s.Description = p.Description
	} else {
		s.Description = "A post published by " + site.Title
	}
	s.OGType = "article"
	s.Canonical = p.AbsURL(site.URL)
	// Use the post's own cover as the social-share image (og/twitter), so
	// shared links show the post image rather than the generic site logo.
	if cover != nil {
		largest := cover.Largest()
		s.Image = site.URL + largest.URL
		s.ImageWidth = largest.Width
		s.ImageHeight = cover.AspectHeight(largest.Width)
		s.ImageAlt = p.Title
	}
	s.Published = rfc3339(p.Date)
	s.Modified = rfc3339(p.Updated)
	s.JSONLD = postJSONLD(site, p, s)
	return s
}

func seoForPostsPage(site *render.Site, pageNum, total int) render.SEO {
	s := defaultSEO(site)
	s.Title = fmt.Sprintf("%s's Blog - Page %d", site.Title, pageNum)
	s.Description = fmt.Sprintf("Page %d of %d of %s's blog. Here you will find all the articles published by %s in the last years.", pageNum, total, site.Title, site.Title)
	if pageNum == 1 {
		s.Canonical = site.URL + "/posts/"
	} else {
		s.Canonical = fmt.Sprintf("%s/posts/page/%d/", site.URL, pageNum)
	}
	return s
}

// seoForTag describes one tag page. A tag that is not indexed keeps its
// page, but asks search engines not to index it while following its links.
func seoForTag(site *render.Site, tag string, indexed bool) render.SEO {
	s := defaultSEO(site)
	s.Title = fmt.Sprintf("Posts tagged #%s :: %s", tag, site.Title)
	s.Description = fmt.Sprintf("%s's posts under the tag %q.", site.Title, tag)
	s.Canonical = tagURL(site.URL, tag)
	if !indexed {
		s.Robots = "noindex,follow"
	}
	return s
}

// tagIndexed reports whether a tag with these posts has enough of them to be
// indexed and listed in the sitemap.
func tagIndexed(cfg *config.Config, posts []*content.Post) bool {
	return len(posts) >= cfg.TagIndexMinPosts
}

// tagURL builds the absolute URL for a tag page, percent-encoding the tag so
// multi-word tags (e.g. "open source") yield a valid /tag/open%20source/ —
// matching how the pages are served and the URLs Astro emitted.
func tagURL(siteURL, tag string) string {
	return siteURL + "/tag/" + url.PathEscape(tag) + "/"
}

func seoForTagsIndex(site *render.Site) render.SEO {
	s := defaultSEO(site)
	s.Title = fmt.Sprintf("Tags :: %s", site.Title)
	s.Description = fmt.Sprintf("Page containing the list of tags and recent posts from %s.", site.Title)
	s.Canonical = site.URL + "/tag/"
	return s
}

// seoForSingle describes a standalone page such as /about/. path is the
// page's site-relative URL. description replaces the site's description
// when the page's front matter has one.
func seoForSingle(site *render.Site, title, path, description string) render.SEO {
	s := defaultSEO(site)
	s.Title = title
	s.Canonical = site.URL + path
	if description != "" {
		s.Description = description
	}
	return s
}

// seoFor404 describes the not-found page. It is served for any missing URL,
// so it has no canonical URL of its own and is never indexed.
func seoFor404(site *render.Site) render.SEO {
	s := defaultSEO(site)
	s.Title = "404 :: " + site.Title
	s.Canonical = ""
	s.Robots = "noindex"
	return s
}

// File copy ----------------------------------------------------------------

func copyDir(srcDir, dstDir string) error {
	info, err := os.Stat(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", srcDir)
	}
	return filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(dstDir, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		return copyFile(path, dst)
	})
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
