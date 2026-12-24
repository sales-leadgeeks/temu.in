package catalog_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"slices"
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

func TestStaffEndpoints(t *testing.T) {
	db, s := newService(t)
	owner := testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	cut, dye := testutil.CreateService(t, db, p.ID, 30, 0), testutil.CreateService(t, db, p.ID, 60, 0)
	foreign := testutil.CreateService(t, db, testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID).ID, 30, 0)
	engine := gin.New()
	catalog.NewHandlers(s, catalog.NewPhotos(db, storage.NewMemory()), ratelimit.New(nil)).
		Register(engine.Group("/api"), engine.Group("/api", authtest.Stub()))
	path := "/providers/" + p.ID + "/staff"
	call := func(method, path string, payload any, want int, code any) object {
		t.Helper()
		status, body := authtest.Call(t, engine, owner, method, path, payload)
		if status != want || body["code"] != code {
			t.Errorf("%s %s %v = %d %v, want %d %v", method, path, payload, status, body, want, code)
		}
		return body
	}
	first := path + "/" + testutil.FirstStaff(t, db, p.ID).ID
	all := []string{cut.ID, dye.ID}

	// One person needs no name and cannot be removed.
	call("PUT", first, object{"name": " ", "service_ids": all}, 200, nil)
	call("PUT", first, object{"name": "", "is_active": false, "service_ids": all}, 409, "last_staff")
	call("DELETE", first, nil, 409, "last_staff")
	// A second person needs names for both.
	call("POST", path, object{"name": "Budi", "service_ids": all}, 400, "staff_name_required")
	call("PUT", first, object{"name": "Ani", "service_ids": all}, 200, nil)
	call("POST", path, object{"name": " ", "service_ids": all}, 400, "staff_name_required")
	call("POST", path, object{"name": "Budi", "service_ids": []string{foreign.ID}}, 404, "service_not_found")
	call("POST", path, object{"name": "Budi", "service_ids": []string{"x"}}, 400, "validation_failed")
	added, _ := call("POST", path, object{"name": " Budi ", "service_ids": []string{cut.ID, cut.ID}}, 201, nil)["staff"].(object)
	if added["name"] != "Budi" || len(added["service_ids"].([]any)) != 1 {
		t.Errorf("added = %v", added)
	}
	second := path + "/" + added["id"].(string)
	call("PUT", first, object{"name": "", "service_ids": all}, 400, "staff_name_required")

	page := func() object {
		_, body := authtest.Call(t, engine, nil, "GET", "/providers/"+p.Slug, nil)
		return body["provider"].(object)
	}
	if people := page()["staff"].([]any); len(people) != 2 || people[1].(object)["name"] != "Budi" || people[1].(object)["is_active"] != nil {
		t.Errorf("public staff = %v", people)
	}
	// Somebody on leave is not shown and may come back.
	call("PUT", second, object{"name": "Budi", "is_active": false, "service_ids": []string{dye.ID}}, 200, nil)
	if people := page()["staff"].([]any); len(people) != 1 {
		t.Errorf("the public sees somebody who is not active: %v", people)
	}
	call("DELETE", first, nil, 409, "last_staff")
	call("PUT", second, object{"name": "Budi", "is_active": true, "service_ids": all}, 200, nil)

	// A new service is done by everybody at first.
	created, _ := call("POST", "/providers/"+p.ID+"/services", object{"name": "Cuci", "duration": 15, "price": 0}, 201, nil)["service"].(object)
	list, _ := call("GET", path, nil, 200, nil)["staff"].([]any)
	for _, m := range list {
		if !slices.Contains(m.(object)["service_ids"].([]any), any(created["id"])) {
			t.Errorf("%v does not do the new service", m)
		}
	}

	// A deleted service leaves nobody's list, so the list can be saved again.
	call("DELETE", "/providers/"+p.ID+"/services/"+created["id"].(string), nil, 200, nil)
	list, _ = call("GET", path, nil, 200, nil)["staff"].([]any)
	call("PUT", first, object{"name": "Ani", "service_ids": list[0].(object)["service_ids"]}, 200, nil)

	db.Exec("INSERT INTO availability_exceptions (provider_id, staff_id, date) VALUES (?, ?, '2035-02-01')", p.ID, first[len(path)+1:])
	b := testutil.CreateBooking(t, db, owner.ID, p.ID, nil, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	call("DELETE", first, nil, 409, "staff_has_bookings")
	db.Model(b).Update("status", models.BookingStatusCancelled)
	call("DELETE", first, nil, 200, nil)
	call("DELETE", first, nil, 404, "staff_not_found")
	var left int64
	if db.Model(&models.AvailabilityException{}).Count(&left); left != 0 {
		t.Errorf("the days off of somebody who left are still there")
	}
	call("PUT", path+"/x", object{"name": "A", "service_ids": all}, 404, "staff_not_found")
	if code, _ := authtest.Call(t, engine, testutil.CreateUser(t, db, "user"), "GET", path, nil); code != 403 {
		t.Errorf("a stranger sees the staff: %d", code)
	}
}

// The public sees one set of opening hours, whoever works.
func TestOpeningHoursOfATeam(t *testing.T) {
	db, s := newService(t)
	p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	other, away := testutil.CreateStaff(t, db, p.ID, "Budi"), testutil.CreateStaff(t, db, p.ID, "Cici")
	db.Model(away).Update("is_active", false)
	testutil.CreateSchedule(t, db, p.ID, 1, "09:00", "12:00")
	testutil.CreateSchedule(t, db, p.ID, 1, "14:00", "16:00")
	for _, w := range []models.AvailabilitySchedule{{StaffID: other.ID, StartTime: "11:00", EndTime: "13:00"}, {StaffID: other.ID, StartTime: "14:30", EndTime: "15:00"}, {StaffID: away.ID, StartTime: "06:00", EndTime: "24:00"}} {
		w.ProviderID, w.DayOfWeek, w.IsAvailable = p.ID, 1, true
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	engine := gin.New()
	catalog.NewHandlers(s, catalog.NewPhotos(db, storage.NewMemory()), ratelimit.New(nil)).Register(engine.Group("/api"), engine.Group("/api", authtest.Stub()))
	_, body := authtest.Call(t, engine, nil, "GET", "/providers/"+p.Slug, nil)
	raw, _ := json.Marshal(body["provider"].(object)["opening_hours"])
	if want := `[{"day_of_week":1,"end_time":"13:00","start_time":"09:00"},{"day_of_week":1,"end_time":"16:00","start_time":"14:00"}]`; string(raw) != want {
		t.Errorf("opening hours = %s, want %s", raw, want)
	}
}
