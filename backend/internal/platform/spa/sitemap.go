package spa

import (
	"encoding/xml"
	"io"
	"time"
)

// SitemapURL is one page in sitemap.xml. Loc is absolute.
type SitemapURL struct {
	Loc     string
	LastMod time.Time // zero: not written
}

// MaxSitemapURLs is the most URLs one sitemap file may list (sitemaps.org protocol).
const MaxSitemapURLs = 50_000

type urlset struct {
	XMLName xml.Name     `xml:"urlset"`
	NS      string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// WriteSitemap writes urls as a sitemap.xml document (https://www.sitemaps.org/protocol.html).
// encoding/xml escapes the URLs. Callers keep the list within MaxSitemapURLs.
func WriteSitemap(w io.Writer, urls []SitemapURL) error {
	set := urlset{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", URLs: make([]sitemapURL, len(urls))}
	for i, u := range urls {
		set.URLs[i].Loc = u.Loc
		if !u.LastMod.IsZero() {
			set.URLs[i].LastMod = u.LastMod.UTC().Format(time.RFC3339)
		}
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(set); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}
