package catalog_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/storage"
	"temu.in/backend/internal/testutil"
)

type object = map[string]any

func newEngine(t *testing.T) (*gin.Engine, *models.User, *models.ServiceProvider) {
	db, s := newService(t)
	owner := testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	engine := gin.New()
	catalog.NewHandlers(s, catalog.NewPhotos(db, storage.NewMemory()), ratelimit.New(nil)).
		Register(engine.Group("/api"), engine.Group("/api", authtest.Stub()))
	return engine, owner, p
}

func TestPriceValidation(t *testing.T) {
	engine, owner, p := newEngine(t)
	path := "/providers/" + p.ID + "/services"
	for _, price := range []any{0, 1, 150000, 99999999} {
		code, body := authtest.Call(t, engine, owner, "POST", path, object{"name": "Potong", "duration": 30, "price": price})
		if code != 201 || body["service"].(object)["price"] != float64(price.(int)) {
			t.Errorf("price %v = %d %v", price, code, body)
		}
	}
	for _, price := range []any{nil, -1, 1000.5, "150000", 100000000} {
		if code, _ := authtest.Call(t, engine, owner, "POST", path, object{"name": "Potong", "duration": 30, "price": price}); code != 400 {
			t.Errorf("price %v = %d, want 400", price, code)
		}
	}
}

func TestServiceEndpoints(t *testing.T) {
	engine, owner, p := newEngine(t)
	path := "/providers/" + p.ID + "/services"
	_, body := authtest.Call(t, engine, owner, "POST", path, object{"name": "Potong", "duration": 30, "price": 1000})
	one := path + "/" + body["service"].(object)["id"].(string)
	if code, body := authtest.Call(t, engine, owner, "PUT", one, object{"name": "Potong & cuci", "duration": 45, "price": 2000, "is_active": false}); code != 200 || body["service"].(object)["is_active"] != false {
		t.Errorf("update = %d %v", code, body)
	}
	if _, body := authtest.Call(t, engine, owner, "GET", path, nil); body["pagination"].(object)["total"] != 1.0 {
		t.Errorf("the owner does not see the inactive service: %v", body)
	}
	if _, body := authtest.Call(t, engine, nil, "GET", "/providers/"+p.Slug, nil); len(body["provider"].(object)["services"].([]any)) != 0 {
		t.Errorf("the public sees an inactive service: %v", body)
	}
	for _, bad := range []object{{"name": "", "duration": 30, "price": 1}, {"name": "A", "duration": 0, "price": 1}, {"name": "A", "duration": 1441, "price": 1}} {
		if code, _ := authtest.Call(t, engine, owner, "PUT", one, bad); code != 400 {
			t.Errorf("%v = %d, want 400", bad, code)
		}
	}
	for _, want := range []int{200, 404} {
		if code, _ := authtest.Call(t, engine, owner, "DELETE", one, nil); code != want {
			t.Errorf("delete = %d, want %d", code, want)
		}
	}
}

func TestProfileEndpoints(t *testing.T) {
	engine, owner, p := newEngine(t)
	path := "/providers/" + p.ID
	profile := object{"business_name": "Salon Baru", "category": "kecantikan", "address": "Jl. B", "city": "Makassar", "phone": "0812 345 678"}
	if code, body := authtest.Call(t, engine, owner, "PUT", path, profile); code != 200 || body["provider"].(object)["business_name"] != "Salon Baru" {
		t.Errorf("profile = %d %v", code, body)
	}
	if code, body := authtest.Call(t, engine, owner, "GET", "/providers/me", nil); code != 200 || body["provider"].(object)["id"] != p.ID {
		t.Errorf("me = %d %v", code, body)
	}
	rules := object{"min_notice_minutes": 60, "max_advance_days": 30, "buffer_minutes": 15, "cancellation_cutoff_hours": 48}
	if code, body := authtest.Call(t, engine, owner, "PUT", path+"/rules", rules); code != 200 || body["provider"].(object)["rules"].(object)["buffer_minutes"] != 15.0 {
		t.Errorf("rules = %d %v", code, body)
	}
	for name, change := range map[string]object{"notice": {"min_notice_minutes": -1}, "advance": {"max_advance_days": 0}, "buffer": {"buffer_minutes": 241}, "cutoff": {"cancellation_cutoff_hours": 721}} {
		bad := object{}
		for k, v := range rules {
			bad[k] = v
		}
		for k, v := range change {
			bad[k] = v
		}
		if code, _ := authtest.Call(t, engine, owner, "PUT", path+"/rules", bad); code != 400 {
			t.Errorf("%s out of range = %d, want 400", name, code)
		}
	}
	if code, body := authtest.Call(t, engine, owner, "POST", path+"/resubmit", nil); code != 409 {
		t.Errorf("an approved business applied again: %d %v", code, body)
	}
	if code, body := authtest.Call(t, engine, owner, "POST", "/providers", profile); code != 409 || body["code"] != "already_provider" {
		t.Errorf("a second business = %d %v", code, body)
	}
}

func TestSearchEndpoint(t *testing.T) {
	engine, _, p := newEngine(t)
	if code, body := authtest.Call(t, engine, nil, "GET", "/providers?sort=price&min_price=0&max_price=5000&min_rating=0", nil); code != 200 || body["pagination"].(object)["total"] != 0.0 {
		t.Errorf("a business without services was found: %d %v", code, body)
	}
	for _, query := range []string{"sort=random", "min_price=-1", "max_price=1.5", "min_rating=6", "q=" + string(bytes.Repeat([]byte("a"), 101))} {
		if code, _ := authtest.Call(t, engine, nil, "GET", "/providers?"+query, nil); code != 400 {
			t.Errorf("%s = %d, want 400", query, code)
		}
	}
	for path, key := range map[string]string{"/categories": "categories", "/cities": "cities", "/providers/" + p.Slug: "provider"} {
		if code, body := authtest.Call(t, engine, nil, "GET", path, nil); code != 200 || body[key] == nil {
			t.Errorf("GET %s = %d %v", path, code, body)
		}
	}
}

func TestFavoriteEndpoints(t *testing.T) {
	engine, owner, p := newEngine(t)
	path := "/favorites/" + p.ID
	for _, step := range []struct {
		method string
		want   bool
	}{{"GET", false}, {"PUT", true}, {"PUT", true}, {"GET", true}, {"DELETE", false}, {"GET", false}} {
		if code, body := authtest.Call(t, engine, owner, step.method, path, nil); code != 200 || body["favorite"] != step.want {
			t.Errorf("%s = %d %v, want %v", step.method, code, body, step.want)
		}
	}
	if code, body := authtest.Call(t, engine, owner, "GET", "/favorites", nil); code != 200 || len(body["providers"].([]any)) != 0 {
		t.Errorf("list = %d %v", code, body)
	}
}

func TestPhotoEndpoints(t *testing.T) {
	engine, owner, p := newEngine(t)
	path := "/api/providers/" + p.ID + "/photos"
	upload := func(field string, data []byte) (int, object) {
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		part, err := form.CreateFormFile(field, "../../etc/passwd.jpg")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write(data)
		form.Close()
		req := httptest.NewRequest("POST", path, &buf)
		req.Header.Set("Content-Type", form.FormDataContentType())
		authtest.As(req, owner.ID, owner.Role)
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, req)
		var out object
		_ = json.Unmarshal(res.Body.Bytes(), &out)
		return res.Code, out
	}
	var ids []string
	for range 2 {
		code, body := upload("photo", picture(t))
		if code != 201 {
			t.Fatalf("upload = %d %v", code, body)
		}
		ids = append(ids, body["photo"].(object)["id"].(string))
	}
	if code, _ := upload("file", picture(t)); code != 400 {
		t.Errorf("wrong field = %d", code)
	}
	if code, _ := upload("photo", []byte("<svg onload=alert(1)>")); code != 400 {
		t.Errorf("not a picture = %d", code)
	}
	if code, body := authtest.Call(t, engine, owner, "PUT", path[len("/api"):], object{"ids": []string{ids[1], ids[0]}}); code != 200 || body["provider"].(object)["photos"].([]any)[0].(object)["id"] != ids[1] {
		t.Errorf("order = %d %v", code, body)
	}
	get := func(path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		engine.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		return res
	}
	if res := get("/api/photos/" + ids[0] + "/320"); res.Code != 200 || res.Header().Get("Content-Type") != "image/jpeg" || res.Header().Get("Cache-Control") == "" {
		t.Errorf("photo = %d %v", res.Code, res.Header())
	}
	for _, bad := range []string{"/api/photos/" + ids[0] + "/321", "/api/photos/" + ids[0] + "/x", "/api/photos/../320", "/api/photos/00000000-0000-0000-0000-000000000000/320"} {
		if res := get(bad); res.Code != 404 {
			t.Errorf("GET %s = %d, want 404", bad, res.Code)
		}
	}
	if code, _ := authtest.Call(t, engine, owner, "DELETE", path[len("/api"):]+"/"+ids[0], nil); code != 200 {
		t.Errorf("delete = %d", code)
	}
}
