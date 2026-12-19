// Package render parses theme templates and executes them with site data.
package render

import (
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"

	"github.com/yuin/goldmark"

	"github.com/jbrodriguez/ssg/internal/content"
	"github.com/jbrodriguez/ssg/internal/images"
)

// Renderer holds parsed templates and shared rendering state.
type Renderer struct {
	siteURL       string
	tmpl          *template.Template
	md            goldmark.Markdown
	covers        map[string]*images.Variants
	fallbackCover *images.Variants
	chromaLight   string
	chromaDark    string

	// Set by SetAssets, for the picture and asset template functions.
	pipeline    *images.Pipeline
	staticDir   string
	distDir     string
	assetHashes map[string]string
}

// New parses every *.html under templatesDir (recursively) into one template
// set so partials can be invoked via {{template "name" .}}.  chromaLight and
// chromaDark name chroma styles emitted by WriteChromaCSS.
func New(templatesDir, siteURL, chromaLight, chromaDark string) (*Renderer, error) {
	r := &Renderer{
		siteURL:     siteURL,
		md:          newMarkdown(chromaDark),
		covers:      map[string]*images.Variants{},
		chromaLight: chromaLight,
		chromaDark:  chromaDark,
		assetHashes: map[string]string{},
	}
	t := template.New("").Funcs(r.funcMap())
	if err := parseTree(t, templatesDir); err != nil {
		return nil, err
	}
	r.tmpl = t
	return r, nil
}

// SetAssets wires what the picture and asset template functions read:
// the image pipeline, the theme's static folder and the built site's folder.
func (r *Renderer) SetAssets(pipeline *images.Pipeline, staticDir, distDir string) {
	r.pipeline = pipeline
	r.staticDir = staticDir
	r.distDir = distDir
}

// RenderMarkdown exposes the goldmark conversion so the build orchestrator
// can prerender post bodies before template execution.
func (r *Renderer) RenderMarkdown(body []byte) (template.HTML, error) {
	return r.renderMarkdown(body)
}

// ExecuteToFile renders the named template to outPath, creating parent dirs.
func (r *Renderer) ExecuteToFile(name, outPath string, data any) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return r.Execute(f, name, data)
}

// Execute renders the named template to w.
func (r *Renderer) Execute(w io.Writer, name string, data any) error {
	if r.tmpl.Lookup(name) == nil {
		return fmt.Errorf("template %q not found", name)
	}
	return r.tmpl.ExecuteTemplate(w, name, data)
}

func parseTree(t *template.Template, dir string) error {
	return filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Ext(path) != ".html" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if _, err := t.Parse(string(b)); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		return nil
	})
}

var _ = (*content.Post)(nil)
