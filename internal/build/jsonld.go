package build

import (
	"encoding/json"
	"html/template"
	"time"

	"github.com/jbrodriguez/ssg/internal/content"
	"github.com/jbrodriguez/ssg/internal/render"
)

// The types below are the parts of the schema.org vocabulary the site uses.
// They are written as JSON-LD inside <script type="application/ld+json">.

const schemaContext = "https://schema.org"

type ldPerson struct {
	Type   string   `json:"@type"`
	Name   string   `json:"name"`
	URL    string   `json:"url,omitempty"`
	SameAs []string `json:"sameAs,omitempty"`
}

type ldWebSite struct {
	Type        string `json:"@type"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

type ldBlogPosting struct {
	Context          string   `json:"@context"`
	Type             string   `json:"@type"`
	Headline         string   `json:"headline"`
	Description      string   `json:"description,omitempty"`
	Image            string   `json:"image,omitempty"`
	DatePublished    string   `json:"datePublished"`
	DateModified     string   `json:"dateModified,omitempty"`
	URL              string   `json:"url"`
	MainEntityOfPage string   `json:"mainEntityOfPage"`
	Author           ldPerson `json:"author"`
}

type ldGraph struct {
	Context string `json:"@context"`
	Graph   []any  `json:"@graph"`
}

// author describes the site's author as a schema.org Person, linked to the
// author's page and social profiles.
func author(site *render.Site) ldPerson {
	p := ldPerson{Type: "Person", Name: site.Author, URL: site.AuthorURL}
	for _, s := range site.Socials {
		p.SameAs = append(p.SameAs, s.URL)
	}
	return p
}

// homeJSONLD describes the home page: the site and its author.
func homeJSONLD(site *render.Site, description string) template.JS {
	return toJSONLD(ldGraph{
		Context: schemaContext,
		Graph: []any{
			ldWebSite{Type: "WebSite", Name: site.Title, URL: site.URL + "/", Description: description},
			author(site),
		},
	})
}

// postJSONLD describes a post as a BlogPosting. seo holds the post's
// already computed description, image and canonical URL.
func postJSONLD(site *render.Site, p *content.Post, seo render.SEO) template.JS {
	post := ldBlogPosting{
		Context:          schemaContext,
		Type:             "BlogPosting",
		Headline:         p.Title,
		Description:      seo.Description,
		Image:            seo.Image,
		DatePublished:    seo.Published,
		DateModified:     seo.Modified,
		URL:              seo.Canonical,
		MainEntityOfPage: seo.Canonical,
		Author:           author(site),
	}
	return toJSONLD(post)
}

// toJSONLD encodes v for a script element. encoding/json escapes <, > and &,
// so the text cannot close the script element early. The error is ignored
// because only unsupported Go types fail to encode, and the types above
// have none.
func toJSONLD(v any) template.JS {
	b, _ := json.Marshal(v)
	return template.JS(b)
}

// rfc3339 formats t for meta tags and JSON-LD, or returns "" for a zero time.
func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339)
}
