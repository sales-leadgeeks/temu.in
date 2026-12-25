package site_test

import (
	"encoding/xml"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/site"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func get(t *testing.T, h *site.Handlers, path string) (string, string) {
	t.Helper()
	engine := gin.New()
	h.Register(engine.Group("/api"))
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("GET", "/api/site"+path, nil))
	if w.Code != 200 {
		t.Fatalf("%s = %d %s", path, w.Code, w.Body)
	}
	return w.Body.String(), w.Header().Get("Content-Type")
}

func TestSite(t *testing.T) {
	db := testutil.DB(t)
	h := site.NewHandlers(db, "https://temu.example/", true)
	open := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	closed := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	db.Model(closed).Update("status", models.ProviderSuspended)
	db.Model(open).Updates(map[string]any{"business_name": `Salon "A" & <b>B</b>`, "description": "Potong\nrambut " + strings.Repeat("é", 300)})
	photo := &models.ProviderPhoto{ID: "11111111-1111-4111-8111-111111111111", ProviderID: open.ID, Width: 10, Height: 10}
	if err := db.Create(photo).Error; err != nil {
		t.Fatal(err)
	}

	raw, kind := get(t, h, "/sitemap.xml")
	var parsed struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(raw), &parsed); err != nil || !strings.HasPrefix(kind, "application/xml") {
		t.Fatalf("sitemap: %v %s", err, kind)
	}
	found := map[string]string{}
	for _, u := range parsed.URLs {
		found[u.Loc] = u.LastMod
	}
	if found["https://temu.example/p/"+open.Slug] == "" || len(found) != 8 {
		t.Errorf("sitemap = %v", found)
	}
	if _, ok := found["https://temu.example/p/"+closed.Slug]; ok {
		t.Error("a suspended business is in the sitemap")
	}

	page, _ := get(t, h, "/preview?path="+url.QueryEscape("/p/"+open.Slug+"/book"))
	for _, want := range []string{`content="Salon &#34;A&#34; &amp; &lt;b&gt;B&lt;/b&gt;, Jakarta Selatan"`, `content="https://temu.example/api/photos/` + photo.ID + `/960"`, "Potong rambut é"} {
		if !strings.Contains(page, want) {
			t.Errorf("preview lacks %s:\n%s", want, page)
		}
	}
	db.Model(open).Updates(map[string]any{"business_name": "Salon Lama", "city": "", "description": ""})
	if page, _ := get(t, h, "/preview?path=/p/"+open.Slug); !strings.Contains(page, `og:title" content="Salon Lama"`) || !strings.Contains(page, "jadwal kosong Salon Lama, lalu") {
		t.Errorf("preview without a city:\n%s", page)
	}
	for _, path := range []string{"/", "/p/" + closed.Slug, "/p/tidak-ada", "https://evil.example", ""} {
		if page, _ := get(t, h, "/preview?path="+url.QueryEscape(path)); !strings.Contains(page, "https://temu.example/og.png") || strings.Contains(page, closed.BusinessName) || strings.Contains(page, "evil") {
			t.Errorf("preview of %q:\n%s", path, page)
		}
	}

	if robots, _ := get(t, h, "/robots.txt"); !strings.Contains(robots, "Sitemap: https://temu.example/sitemap.xml") || !strings.Contains(robots, "Disallow: /dashboard") || strings.Contains(robots, "Disallow: /\n") {
		t.Errorf("robots = %s", robots)
	}
	if robots, _ := get(t, site.NewHandlers(db, "https://test.example", false), "/robots.txt"); !strings.Contains(robots, "Disallow: /\n") {
		t.Errorf("robots of a test installation = %s", robots)
	}
}
