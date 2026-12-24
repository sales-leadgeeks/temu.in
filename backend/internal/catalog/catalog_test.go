package catalog_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"slices"
	"sync"
	"testing"

	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/storage"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

var ctx = context.Background()

func wantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: err = %v, want %v", what, err, want)
	}
}

func newService(t *testing.T) (*gorm.DB, *catalog.Service) {
	db := testutil.DB(t)
	return db, catalog.NewService(db, notification.NewOutbox("https://app.example.test"))
}

func profile(name string) catalog.Profile {
	return catalog.Profile{BusinessName: name, Category: "kecantikan", Address: "Jl. A", City: "Bandung", Phone: "0812345678"}
}

func mails(t *testing.T, db *gorm.DB, kind string) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&models.Notification{}).Where("type = ?", kind).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestApplication(t *testing.T) {
	db, s := newService(t)
	admin, user, second := testutil.CreateUser(t, db, "admin"), testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	db.Model(user).Update("is_verified", false)
	_, err := s.Apply(ctx, user.ID, profile("Salon"))
	wantErr(t, "unverified applicant", err, catalog.ErrEmailNotVerified)
	db.Model(user).Update("is_verified", true)
	for name, change := range map[string]func(*catalog.Profile){"category": func(p *catalog.Profile) { p.Category = "x" }, "city": func(p *catalog.Profile) { p.City = "Atlantis" }} {
		in := profile("Salon")
		change(&in)
		if _, err := s.Apply(ctx, user.ID, in); err == nil {
			t.Errorf("unknown %s was accepted", name)
		}
	}

	// Double submission creates one profile.
	var wg sync.WaitGroup
	results := make([]error, 5)
	for i := range results {
		wg.Go(func() { _, results[i] = s.Apply(ctx, user.ID, profile("Salon Kemang!")) })
	}
	wg.Wait()
	created := 0
	for _, err := range results {
		if err == nil {
			created++
		} else if !errors.Is(err, catalog.ErrAlreadyProvider) {
			t.Errorf("concurrent application: %v", err)
		}
	}
	p, err := s.GetProviderByUserID(user.ID)
	if err != nil || created != 1 || p.Slug != "salon-kemang" || p.Status != models.ProviderPending || p.Timezone != "Asia/Jakarta" {
		t.Fatalf("created %d profiles: %+v %v", created, p, err)
	}
	other, err := s.Apply(ctx, second.ID, profile("Salon Kemang"))
	if err != nil || other.Slug == p.Slug {
		t.Errorf("two businesses share a slug: %q %v", other.Slug, err)
	}
	// The same name at the same moment is not a conflict between two people.
	slugs := make([]string, 4)
	for i := range slugs {
		applicant := testutil.CreateUser(t, db, "user")
		wg.Go(func() {
			got, err := s.Apply(ctx, applicant.ID, profile("Klinik Sehat"))
			if err != nil {
				t.Errorf("same name: %v", err)
				return
			}
			slugs[i] = got.Slug
		})
	}
	wg.Wait()
	slices.Sort(slugs)
	if len(slices.Compact(slugs)) != 4 {
		t.Errorf("slugs = %v", slugs)
	}
	db.Exec("DELETE FROM notifications WHERE payload->>'business_name' = 'Klinik Sehat'")
	if n := mails(t, db, models.NotificationTypeProviderApplied); n != 2 {
		t.Errorf("the administrator got %d messages, want 2", n)
	}

	_, err = s.Resubmit(ctx, p.ID)
	wantErr(t, "resubmit while pending", err, catalog.ErrNotRejected)
	for _, step := range []struct {
		decision, reason, want string
		err                    error
	}{
		{"suspend", "x", "", catalog.ErrDecision}, {"reject", "", "", catalog.ErrReasonRequired}, {"reject", "alamat", models.ProviderRejected, nil},
		{"approve", "", "", catalog.ErrDecision}, {"resubmit", "", models.ProviderPending, nil}, {"approve", "", models.ProviderApproved, nil},
		{"approve", "", "", catalog.ErrDecision}, {"suspend", "", "", catalog.ErrReasonRequired}, {"suspend", "keluhan", models.ProviderSuspended, nil}, {"restore", "", models.ProviderApproved, nil},
	} {
		var got *models.ServiceProvider
		if step.decision == "resubmit" {
			got, err = s.Resubmit(ctx, p.ID)
		} else {
			got, err = s.Decide(ctx, admin.ID, p.ID, step.decision, step.reason)
		}
		if step.err != nil {
			wantErr(t, step.decision, err, step.err)
		} else if err != nil || got.Status != step.want || got.StatusReason != step.reason {
			t.Fatalf("%s: %+v %v", step.decision, got, err)
		}
	}
	var audited int64
	db.Model(&models.AdminAudit{}).Where("target = ?", "provider:"+p.ID).Count(&audited)
	if audited != 4 {
		t.Errorf("%d decisions in the audit log, want 4", audited)
	}
	if n := mails(t, db, models.NotificationTypeProviderApproved); n != 2 {
		t.Errorf("%d approval messages, want 2 (approved and restored)", n)
	}
}

func TestProfileKeepsTheTimeZoneOfBookings(t *testing.T) {
	db, s := newService(t)
	owner, customer := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	b := testutil.CreateBooking(t, db, customer.ID, p.ID, nil, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	in := profile("Pindah")
	in.City = "Makassar"
	_, err := s.UpdateProfile(ctx, p.ID, in)
	wantErr(t, "new zone with upcoming bookings", err, catalog.ErrTimezoneLocked)
	in.Timezone = "Asia/Jakarta"
	if got, err := s.UpdateProfile(ctx, p.ID, in); err != nil || got.City != "Makassar" || got.Slug != p.Slug {
		t.Errorf("same zone: %+v %v", got, err)
	}
	db.Model(b).Update("status", models.BookingStatusCancelled)
	in.Timezone, in.City = "", "Jayapura"
	if got, err := s.UpdateProfile(ctx, p.ID, in); err != nil || got.Timezone != "Asia/Jayapura" {
		t.Errorf("without bookings: %+v %v", got, err)
	}
}

func TestSearch(t *testing.T) {
	db, s := newService(t)
	add := func(name, city string, category uint, rating float64, reviews int, prices ...int64) *models.ServiceProvider {
		p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
		db.Model(p).Updates(map[string]any{"business_name": name, "city": city, "category_id": category, "rating_avg": rating, "rating_count": reviews})
		for _, price := range prices {
			testutil.CreateService(t, db, p.ID, 60, price)
		}
		return p
	}
	add("Salon Melati", "Bandung", 1, 4.6, 80, 50000, 200000)
	add("Salon Baru", "Bandung", 1, 5, 1, 80000)
	add("Klinik 100%", "Makassar", 2, 3, 10, 300000)
	empty := add("Salon Kosong", "Bandung", 1, 5, 100)
	hidden := add("Salon Tutup", "Bandung", 1, 5, 100, 1000)
	db.Model(hidden).Update("status", models.ProviderSuspended)
	archived := testutil.CreateService(t, db, empty.ID, 60, 1)
	if err := s.DeleteService(ctx, archived.ID, empty.ID); err != nil {
		t.Fatal(err)
	}
	inactive := testutil.CreateService(t, db, empty.ID, 60, 1)
	db.Model(inactive).Update("is_active", false)
	named := testutil.CreateService(t, db, hidden.ID, 60, 1)
	db.Model(named).Update("name", "Creambath")
	db.Model(&models.Service{}).Where("price = 80000").Update("name", "Creambath")

	price := func(n int64) *int64 { return &n }
	for name, tc := range map[string]struct {
		filter catalog.Filter
		want   []string
	}{
		"rating is weighted": {catalog.Filter{}, []string{"Salon Melati", "Salon Baru", "Klinik 100%"}},
		"name":               {catalog.Filter{Query: "salon"}, []string{"Salon Melati", "Salon Baru"}},
		"service name":       {catalog.Filter{Query: "CREAM"}, []string{"Salon Baru"}},
		"percent sign":       {catalog.Filter{Query: "0%"}, []string{"Klinik 100%"}},
		"category":           {catalog.Filter{Category: "kesehatan"}, []string{"Klinik 100%"}},
		"city":               {catalog.Filter{City: "Makassar"}, []string{"Klinik 100%"}},
		"cheapest first":     {catalog.Filter{Sort: catalog.SortPrice}, []string{"Salon Melati", "Salon Baru", "Klinik 100%"}},
		"price range":        {catalog.Filter{MinPrice: price(60000), MaxPrice: price(100000)}, []string{"Salon Baru"}},
		"above":              {catalog.Filter{MinPrice: price(150000), Sort: catalog.SortPrice}, []string{"Salon Melati", "Klinik 100%"}},
		"minimum rating":     {catalog.Filter{MinRating: 4}, []string{"Salon Melati", "Salon Baru"}},
		"nothing":            {catalog.Filter{Query: "'; DROP TABLE users; --"}, nil},
	} {
		tc.filter.Page, tc.filter.Limit = 1, 10
		found, total, err := s.Search(ctx, tc.filter)
		var names []string
		for _, f := range found {
			names = append(names, f.BusinessName)
		}
		if err != nil || int(total) != len(tc.want) || len(names) != len(tc.want) {
			t.Errorf("%s: %v (%d), %v; want %v", name, names, total, err, tc.want)
			continue
		}
		for i := range names {
			if names[i] != tc.want[i] {
				t.Errorf("%s: %v, want %v", name, names, tc.want)
				break
			}
		}
	}
	page, total, err := s.Search(ctx, catalog.Filter{Page: 2, Limit: 2})
	if err != nil || total != 3 || len(page) != 1 || page[0].PriceFrom != 300000 || page[0].Category.Slug != "kesehatan" {
		t.Errorf("second page = %+v (%d) %v", page, total, err)
	}
	cities, err := s.Cities(ctx)
	counts := map[string]int{}
	for _, c := range cities {
		counts[c.Name] = c.Providers
	}
	if err != nil || counts["Makassar"] != 1 || counts["Jayapura"] != 0 {
		t.Errorf("cities = %v %v", counts, err)
	}
}

func TestFavorites(t *testing.T) {
	db, s := newService(t)
	user := testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	testutil.CreateService(t, db, p.ID, 60, 1000)
	wantErr(t, "unknown provider", s.SetFavorite(ctx, user.ID, "nope", true), auth.ErrProviderNotFound)
	for range 2 {
		if err := s.SetFavorite(ctx, user.ID, p.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	if list, total, err := s.Favorites(ctx, user.ID, 1, 10); err != nil || total != 1 || list[0].ID != p.ID {
		t.Errorf("favourites = %v %d %v", list, total, err)
	}
	db.Model(p).Update("is_active", false)
	if _, total, _ := s.Favorites(ctx, user.ID, 1, 10); total != 0 {
		t.Error("a closed provider is listed")
	}
	if saved, err := s.IsFavorite(ctx, user.ID, p.ID); err != nil || !saved {
		t.Errorf("the favourite was forgotten: %v", err)
	}
	if err := s.SetFavorite(ctx, user.ID, p.ID, false); err != nil {
		t.Fatal(err)
	}
	if saved, _ := s.IsFavorite(ctx, user.ID, p.ID); saved {
		t.Error("still a favourite")
	}
}

func TestServicesBelongToTheirProvider(t *testing.T) {
	db, s := newService(t)
	p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	other := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	in := catalog.Offer{Name: " Potong ", Duration: 30, Price: new(int64(0))}
	created, err := s.CreateService(ctx, p.ID, in)
	if err != nil || created.Name != "Potong" || !created.IsActive {
		t.Fatalf("created = %+v %v", created, err)
	}
	_, err = s.UpdateService(ctx, created.ID, other.ID, in)
	wantErr(t, "update through another provider", err, catalog.ErrServiceNotFound)
	wantErr(t, "delete through another provider", s.DeleteService(ctx, created.ID, other.ID), catalog.ErrServiceNotFound)
	b := testutil.CreateBooking(t, db, testutil.CreateUser(t, db, "user").ID, p.ID, &created.ID, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	if err := s.DeleteService(ctx, created.ID, p.ID); err != nil {
		t.Fatalf("a booked service cannot be deleted: %v", err)
	}
	wantErr(t, "delete twice", s.DeleteService(ctx, created.ID, p.ID), catalog.ErrServiceNotFound)
	if err := db.First(&models.Booking{}, b.ID).Error; err != nil {
		t.Errorf("the booking is gone: %v", err)
	}
	if list, total, err := s.ListServices(ctx, p.ID, 1, 10); err != nil || total != 0 || len(list) != 0 {
		t.Errorf("list = %v %v", list, err)
	}
}

func picture(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 1000, 800)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPhotos(t *testing.T) {
	db, s := newService(t)
	store := storage.NewMemory()
	photos := catalog.NewPhotos(db, store)
	p := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)
	other := testutil.CreateProvider(t, db, testutil.CreateUser(t, db, "user").ID)

	for name, bad := range map[string][]byte{"script": []byte("<script>"), "empty": nil} {
		if _, err := photos.Add(ctx, p.ID, bad); !errors.Is(err, catalog.ErrPhotoType) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// More uploads at once than there is room for: the limit holds and the
	// refused ones leave nothing behind.
	var wg sync.WaitGroup
	data := picture(t)
	for range 14 {
		wg.Go(func() {
			if _, err := photos.Add(ctx, p.ID, data); err != nil && !errors.Is(err, catalog.ErrTooManyPhotos) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got, err := s.GetProvider(p.ID)
	if err != nil || len(got.Photos) != 12 || store.Len() != 12*len(catalog.PhotoSizes) {
		t.Fatalf("%d photos, %d files, %v", len(got.Photos), store.Len(), err)
	}
	ids := make([]string, 0, 12)
	for _, photo := range got.Photos {
		ids = append([]string{photo.ID}, ids...)
	}
	wantErr(t, "incomplete order", photos.Reorder(ctx, p.ID, ids[:3]), catalog.ErrPhotoOrder)
	wantErr(t, "repeated photo", photos.Reorder(ctx, p.ID, append(append([]string{}, ids[:11]...), ids[0])), catalog.ErrPhotoOrder)
	if err := photos.Reorder(ctx, p.ID, ids); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetProvider(p.ID); got.Photos[0].ID != ids[0] {
		t.Error("the order did not change")
	}
	wantErr(t, "delete through another provider", photos.Delete(ctx, other.ID, ids[0]), catalog.ErrPhotoNotFound)
	if err := photos.Delete(ctx, p.ID, ids[0]); err != nil || store.Len() != 11*len(catalog.PhotoSizes) {
		t.Errorf("delete: %v, %d files left", err, store.Len())
	}
	_, _, err = photos.Open(ctx, ids[0], 320)
	wantErr(t, "open a deleted photo", err, catalog.ErrPhotoNotFound)
	_, _, err = photos.Open(ctx, "../../etc/passwd", 320)
	wantErr(t, "path in the ID", err, catalog.ErrPhotoNotFound)
	if err := photos.DeleteAll(ctx, p.ID); err != nil || store.Len() != 0 {
		t.Errorf("delete all: %v, %d files left", err, store.Len())
	}
}
