// Package spa serves the built single-page app (web/apps/auto/dist) from this binary: its static
// files, and its index.html for every page URL with the page's title, description and Open
// Graph tags written into <head>. Link previews (messengers, social networks) and search engines
// read those tags without running JavaScript, so an auction link shows the car without SSR.
package spa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
)

// ErrNotFound is returned by a MetaFunc for a page URL that names nothing (an unknown auction):
// the app is still served, with status 404 and a noindex tag.
var ErrNotFound = errors.New("spa: page not found")

// Meta is what a page tells link previews and search engines. Empty fields take the defaults.
type Meta struct {
	Title       string
	Description string
	Image       string // absolute URL of the preview image; empty: none
	Type        string // og:type; default "website"
	NoIndex     bool   // ask search engines not to index the page
}

// MetaFunc returns the meta of a page path (already cleaned, without the query). The zero Meta
// with a nil error means "nothing special": the defaults are used.
type MetaFunc func(ctx context.Context, path string) (Meta, error)

// Handler serves the app. Create it with New.
type Handler struct {
	files     fs.FS
	static    http.Handler
	head      string // index.html up to </head>, its <title> removed
	tail      string // </head> and the rest
	publicURL string
	defaults  Meta
	meta      MetaFunc
	logger    *slog.Logger
}

// titleElement is the <title> Vite copies from web/apps/auto/index.html; the handler writes
// its own.
var titleElement = regexp.MustCompile(`(?is)<title>.*?</title>\s*`)

// New reads dir/index.html once and returns the handler. publicURL is the site's address
// (PUBLIC_URL, no trailing slash) for the absolute og:url and canonical link; defaults must
// have a Title and a Description.
func New(dir, publicURL string, defaults Meta, meta MetaFunc, logger *slog.Logger) (*Handler, error) {
	if defaults.Title == "" || defaults.Description == "" {
		return nil, errors.New("spa: the default title and description are required")
	}
	files := os.DirFS(dir)
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, fmt.Errorf("spa: read index.html (is WEB_DIR the built app?): %w", err)
	}
	page := titleElement.ReplaceAllString(string(index), "")
	cut := strings.Index(strings.ToLower(page), "</head>")
	if cut < 0 {
		return nil, errors.New("spa: index.html has no </head>")
	}
	if defaults.Type == "" {
		defaults.Type = "website"
	}
	return &Handler{
		files: files, static: http.FileServerFS(files),
		head: page[:cut], tail: page[cut:],
		publicURL: publicURL, defaults: defaults, meta: meta, logger: logger,
	}, nil
}

// ServeHTTP serves a file of the build when the path names one, 404 for a missing file (a path
// with an extension, such as an old /assets/index-abc.js), and index.html for anything else:
// the client-side router decides what the page shows.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	p := path.Clean("/" + r.URL.Path)
	name := strings.TrimPrefix(p, "/")
	if name != "" && name != "index.html" {
		if info, err := fs.Stat(h.files, name); err == nil && !info.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				// Vite puts a content hash in every file name under assets/: it never changes.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			h.static.ServeHTTP(w, r)
			return
		}
		if path.Ext(name) != "" {
			http.NotFound(w, r)
			return
		}
	}
	h.page(w, r, p)
}

// page writes index.html with the page's tags.
func (h *Handler) page(w http.ResponseWriter, r *http.Request, p string) {
	status := http.StatusOK
	m, err := h.meta(r.Context(), p)
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
		m = Meta{NoIndex: true}
	case err != nil:
		// The page still works: the app loads its data itself. Only the preview is generic.
		h.logger.ErrorContext(r.Context(), "spa: page meta", "path", p, "err", err)
		m = Meta{}
	}
	var buf bytes.Buffer
	buf.WriteString(h.head)
	if err := headTags.Execute(&buf, h.fill(m, p)); err != nil {
		h.logger.ErrorContext(r.Context(), "spa: render head", "err", err)
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	buf.WriteString(h.tail)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Always revalidated: a new deploy must load its new asset names at once.
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

// tags is the data of headTags.
type tags struct {
	Meta
	URL      string
	SiteName string
}

func (h *Handler) fill(m Meta, p string) tags {
	if m.Title == "" {
		m.Title = h.defaults.Title
	}
	if m.Description == "" {
		m.Description = h.defaults.Description
	}
	if m.Image == "" {
		m.Image = h.defaults.Image
	}
	if m.Type == "" {
		m.Type = h.defaults.Type
	}
	m.NoIndex = m.NoIndex || h.defaults.NoIndex
	return tags{Meta: m, URL: h.publicURL + p, SiteName: h.defaults.Title}
}

// headTags are written just before </head>. html/template escapes every value for its place
// (text in <title>, attribute values, URLs), so a listing title can't inject markup.
var headTags = template.Must(template.New("head").Parse(`<title>{{.Title}}</title>
    <meta name="description" content="{{.Description}}" />
    <link rel="canonical" href="{{.URL}}" />
    <meta property="og:site_name" content="{{.SiteName}}" />
    <meta property="og:type" content="{{.Type}}" />
    <meta property="og:title" content="{{.Title}}" />
    <meta property="og:description" content="{{.Description}}" />
    <meta property="og:url" content="{{.URL}}" />
{{- if .Image}}
    <meta property="og:image" content="{{.Image}}" />
    <meta name="twitter:card" content="summary_large_image" />
{{- else}}
    <meta name="twitter:card" content="summary" />
{{- end}}
{{- if .NoIndex}}
    <meta name="robots" content="noindex" />
{{- end}}
  `))
