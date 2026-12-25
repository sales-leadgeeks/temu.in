// Package site serves what machines read about the web app: robots.txt, the
// sitemap, and the tags of a shared link. The app itself writes such tags in the
// browser, but the services that show a preview of a link do not run it.
package site

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/models"
)

type Handlers struct {
	db      *gorm.DB
	baseURL string
	// index is false for test installations, which search engines should ignore.
	index bool
}

func NewHandlers(db *gorm.DB, baseURL string, index bool) *Handlers {
	return &Handlers{db: db, baseURL: strings.TrimRight(baseURL, "/"), index: index}
}

func (h *Handlers) Register(public *gin.RouterGroup) {
	g := public.Group("/site")
	g.GET("/robots.txt", h.Robots)
	g.GET("/sitemap.xml", h.Sitemap)
	g.GET("/preview", h.Preview)
}

// private pages have nothing for search engines. /api/ is not among them: they
// run the app, which loads its content from there.
var private = []string{"/admin", "/dashboard", "/account", "/bookings", "/favorites", "/notifications", "/embed/", "/api/calendar/"}

func (h *Handlers) Robots(c *gin.Context) {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	if !h.index {
		b.WriteString("Disallow: /\n")
	} else {
		for _, path := range private {
			b.WriteString("Disallow: " + path + "\n")
		}
		b.WriteString("\nSitemap: " + h.baseURL + "/sitemap.xml\n")
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.String(http.StatusOK, b.String())
}

type page struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// maxPages is the limit of the sitemap format.
const maxPages = 50_000

// visible selects businesses that customers can find.
func (h *Handlers) visible(c *gin.Context) *gorm.DB {
	return h.db.WithContext(c.Request.Context()).Model(&models.ServiceProvider{}).Where("status = ? AND is_active", models.ProviderApproved)
}

func (h *Handlers) Sitemap(c *gin.Context) {
	pages := []page{}
	for _, path := range []string{"/", "/search", "/for-business", "/terms", "/privacy", "/refunds"} {
		pages = append(pages, page{Loc: h.baseURL + path})
	}
	var categories []string
	if err := h.db.WithContext(c.Request.Context()).Model(&models.Category{}).
		Where("id IN (?)", h.visible(c).Select("category_id")).Order("slug").Pluck("slug", &categories).Error; err != nil {
		apierr.Respond(c, fmt.Errorf("list categories for the sitemap: %w", err))
		return
	}
	for _, slug := range categories {
		pages = append(pages, page{Loc: h.baseURL + "/search?category=" + url.QueryEscape(slug)})
	}
	var providers []struct {
		Slug      string
		UpdatedAt time.Time
	}
	if err := h.visible(c).Select("slug, updated_at").Order("created_at").Limit(maxPages - len(pages)).Scan(&providers).Error; err != nil {
		apierr.Respond(c, fmt.Errorf("list providers for the sitemap: %w", err))
		return
	}
	for _, p := range providers {
		pages = append(pages, page{Loc: h.baseURL + "/p/" + url.PathEscape(p.Slug), LastMod: p.UpdatedAt.UTC().Format("2006-01-02")})
	}
	out, err := xml.Marshal(struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		Pages   []page   `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9", Pages: pages})
	if err != nil {
		apierr.Respond(c, fmt.Errorf("write sitemap: %w", err))
		return
	}
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "application/xml; charset=utf-8", append([]byte(xml.Header), out...))
}

var preview = template.Must(template.New("preview").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><title>{{.Title}}</title>
<meta name="description" content="{{.Description}}">
<link rel="canonical" href="{{.URL}}">
<meta property="og:site_name" content="Temu.in"><meta property="og:type" content="website"><meta property="og:locale" content="id_ID">
<meta property="og:title" content="{{.Title}}"><meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.URL}}"><meta property="og:image" content="{{.Image}}">
<meta name="twitter:card" content="summary_large_image"></head>
<body><h1>{{.Title}}</h1><p>{{.Description}}</p><p><a href="{{.URL}}">Temu.in</a></p></body></html>
`))

// Preview is a page with nothing but the tags of a link. Nginx sends the services
// that show link previews here; people and search engines get the app.
func (h *Handlers) Preview(c *gin.Context) {
	path := c.Query("path")
	if !strings.HasPrefix(path, "/") || len(path) > 300 {
		path = "/"
	}
	data := struct{ Title, Description, URL, Image string }{"Temu.in: booking janji temu di Indonesia",
		"Cari salon, klinik, studio, dan jasa lain di kota Anda, lihat jadwal yang masih kosong, lalu booking dan bayar online.",
		h.baseURL + (&url.URL{Path: path}).EscapedPath(), h.baseURL + "/og.png"}
	if slug, ok := strings.CutPrefix(path, "/p/"); ok {
		slug, _, _ = strings.Cut(slug, "/")
		var p models.ServiceProvider
		err := h.visible(c).Preload("Photos", func(db *gorm.DB) *gorm.DB { return db.Order("sort_order, created_at") }).First(&p, "slug = ?", slug).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			apierr.Respond(c, fmt.Errorf("load provider for a preview: %w", err))
			return
		}
		if err == nil {
			// Businesses from before cities were asked for have none.
			title, where := p.BusinessName, ""
			if p.City != "" {
				title, where = title+", "+p.City, " di "+p.City
			}
			data.Title = title
			data.Description = "Lihat layanan, harga, dan jadwal kosong " + p.BusinessName + where + ", lalu booking online."
			if text := []rune(strings.Join(strings.Fields(p.Description), " ")); len(text) > 0 {
				data.Description = string(text[:min(len(text), 200)])
			}
			if len(p.Photos) > 0 {
				data.Image = fmt.Sprintf("%s/api/photos/%s/%d", h.baseURL, p.Photos[0].ID, catalog.PhotoSizes[1])
			}
		}
	}
	var out strings.Builder
	if err := preview.Execute(&out, data); err != nil {
		apierr.Respond(c, fmt.Errorf("render preview: %w", err))
		return
	}
	c.Header("Cache-Control", "public, max-age=600")
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(out.String()))
}
