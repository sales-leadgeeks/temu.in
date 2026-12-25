package promo_test

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/promo"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestDiscount(t *testing.T) {
	for _, tc := range []struct {
		p           models.PromoCode
		price, want int64
	}{
		{models.PromoCode{Kind: "percent", Value: 10}, 150000, 15000},
		{models.PromoCode{Kind: "percent", Value: 33}, 100, 33},
		{models.PromoCode{Kind: "percent", Value: 1}, 99, 0},
		{models.PromoCode{Kind: "percent", Value: 100}, 99999999, 99999999},
		{models.PromoCode{Kind: "percent", Value: 50, MaxDiscount: new(int64(20000))}, 150000, 20000},
		{models.PromoCode{Kind: "fixed", Value: 25000}, 150000, 25000},
		{models.PromoCode{Kind: "fixed", Value: 25000}, 10000, 10000},
	} {
		if got := tc.p.Discount(tc.price); got != tc.want {
			t.Errorf("%s %d off %d = %d, want %d", tc.p.Kind, tc.p.Value, tc.price, got, tc.want)
		}
	}
}

func create(t *testing.T, w *testworld.World, p models.PromoCode) *promo.Usage {
	t.Helper()
	if p.Kind == "" {
		p.Kind, p.Value = models.PromoPercent, 10
	}
	p.IsActive = true
	if p.ProviderID == nil { // Temu.in limits what its codes can cost
		if p.MaxUses == nil {
			p.MaxUses = new(1000)
		}
		if p.MaxDiscount == nil {
			p.MaxDiscount = new(int64(10_000_000))
		}
	}
	out, err := promo.NewService(w.DB).Create(w.Ctx, w.Owner.ID, p)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func with(w *testworld.World, u *models.User, date, start, code string) booking.CreateInput {
	in := w.Input(w.Paid, date, start)
	in.UserID, in.PromoCode = u.ID, code
	return in
}

func TestBookingWithACode(t *testing.T) {
	w := testworld.New(t)
	create(t, w, models.PromoCode{ProviderID: &w.Provider.ID, Code: "hemat 10"})
	b, err := w.Bookings.Create(w.Ctx, with(w, w.Customer, testworld.Tomorrow, "10:00", " Hemat10 "))
	if err != nil || b.Price != 135000 || b.Discount != 15000 || b.Payment.Amount != 135000 || b.PromoCode.Code != "HEMAT10" {
		t.Fatalf("booking = %+v %v", b, err)
	}
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	// Only what was paid goes back.
	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByProvider, "x"); err != nil {
		t.Fatal(err)
	}
	if r := w.RefundsOf(b); len(r) != 1 || r[0].Amount != 135000 {
		t.Errorf("refunds = %+v", r)
	}

	create(t, w, models.PromoCode{Code: "GRATIS", Kind: models.PromoPercent, Value: 100})
	free, err := w.Bookings.Create(w.Ctx, with(w, w.Customer, testworld.Tomorrow, "12:00", "gratis"))
	if err != nil || free.Status != models.BookingStatusConfirmed || free.PaymentStatus != models.BookingPaymentNotRequired || free.Payment != nil {
		t.Fatalf("a booking for nothing = %+v %v", free, err)
	}
}

func TestWhoMayUseACode(t *testing.T) {
	w := testworld.New(t)
	other := testutil.CreateProvider(t, w.DB, testutil.CreateUser(t, w.DB, "user").ID)
	day := func(s string) *time.Time { return new(testutil.MustDate(t, s)) }
	create(t, w, models.PromoCode{ProviderID: &other.ID, Code: "TETANGGA"})
	create(t, w, models.PromoCode{Code: "BESOK", StartsOn: day(testworld.Tomorrow)})
	create(t, w, models.PromoCode{Code: "KEMARIN", EndsOn: day("2030-01-06")})
	create(t, w, models.PromoCode{Code: "HARIINI", StartsOn: day(testworld.Today), EndsOn: day(testworld.Today)})
	create(t, w, models.PromoCode{Code: "MAHAL", MinPrice: 150001})
	off := create(t, w, models.PromoCode{Code: "MATI"})
	w.DB.Model(&models.PromoCode{}).Where("id = ?", off.ID).Update("is_active", false)
	// The same name twice: the business's own wins.
	create(t, w, models.PromoCode{Code: "SAMA", Kind: models.PromoFixed, Value: 1})
	create(t, w, models.PromoCode{ProviderID: &w.Provider.ID, Code: "SAMA", Kind: models.PromoFixed, Value: 2})

	for code, want := range map[string]error{"TIDAKADA": promo.ErrInvalid, "TETANGGA": promo.ErrInvalid, "BESOK": promo.ErrInvalid, "KEMARIN": promo.ErrInvalid, "MATI": promo.ErrInvalid, "MAHAL": promo.ErrMinPrice} {
		_, err := w.Bookings.Create(w.Ctx, with(w, w.Customer, testworld.Tomorrow, "10:00", code))
		testworld.WantErr(t, code, err, want)
	}
	if n := len(w.Slots(w.Paid, testworld.Tomorrow)); n != 8 {
		t.Errorf("a refused code holds a time: %d left", n)
	}
	for i, code := range []string{"HARIINI", "SAMA"} {
		b, err := w.Bookings.Create(w.Ctx, with(w, w.Customer, testworld.Tomorrow, fmt.Sprintf("1%d:00", i), code))
		if err != nil || b.Discount != []int64{15000, 2}[i] {
			t.Errorf("%s = %+v %v", code, b, err)
		}
	}
}

// Limits hold however many customers try at once, at one business and across
// businesses.
func TestLimitsUnderLoad(t *testing.T) {
	w := testworld.New(t)
	create(t, w, models.PromoCode{Code: "TIGA", MaxUses: new(3)})
	create(t, w, models.PromoCode{Code: "SEKALI", MaxUsesPerCustomer: new(1)})
	type attempt struct {
		in   booking.CreateInput
		want string
	}
	var attempts []attempt
	for i := range 20 {
		p := testutil.CreateProvider(t, w.DB, testutil.CreateUser(t, w.DB, "user").ID)
		s := testutil.CreateService(t, w.DB, p.ID, 60, 100000)
		for day := range 7 {
			testutil.CreateSchedule(t, w.DB, p.ID, day, "09:00", "17:00")
		}
		in := w.Input(s, testworld.Tomorrow, "10:00")
		in.ProviderID, in.PromoCode, in.UserID = p.ID, "TIGA", testutil.CreateUser(t, w.DB, "user").ID
		if i%2 == 1 {
			in.PromoCode, in.UserID = "SEKALI", w.Customer.ID
		}
		attempts = append(attempts, attempt{in: in})
	}
	var mu sync.Mutex
	booked := map[string]int{}
	var wg sync.WaitGroup
	for _, a := range attempts {
		wg.Go(func() {
			_, err := w.Bookings.Create(w.Ctx, a.in)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				booked[a.in.PromoCode]++
			} else if !errors.Is(err, promo.ErrUsedUp) && !errors.Is(err, promo.ErrAlreadyUsed) && !errors.Is(err, booking.ErrTooManyHolds) {
				t.Errorf("%s: %v", a.in.PromoCode, err)
			}
		})
	}
	wg.Wait()
	if booked["TIGA"] != 3 || booked["SEKALI"] != 1 {
		t.Errorf("used %v, want 3 and 1", booked)
	}
}

func TestUnusedDiscountsComeBack(t *testing.T) {
	w := testworld.New(t)
	create(t, w, models.PromoCode{Code: "SATU", MaxUses: new(1)})
	first, second := w.Customer, testutil.CreateUser(t, w.DB, "user")
	b, err := w.Bookings.Create(w.Ctx, with(w, first, testworld.Tomorrow, "10:00", "SATU"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.Bookings.Create(w.Ctx, with(w, second, testworld.Tomorrow, "11:00", "SATU"))
	testworld.WantErr(t, "used up", err, promo.ErrUsedUp)
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	if _, err := w.Bookings.Create(w.Ctx, with(w, second, testworld.Tomorrow, "11:00", "SATU")); err != nil {
		t.Fatalf("the use of an expired booking is lost: %v", err)
	}
	// The first one pays after all. The time is free, the discount is not.
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusExpired, models.BookingPaymentRefundPending)
	if r := w.RefundsOf(b); len(r) != 1 || r[0].Amount != 135000 {
		t.Errorf("refunds = %+v", r)
	}
}

func TestCodeInASeries(t *testing.T) {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.AllowSeries = true })
	create(t, w, models.PromoCode{Code: "GRATIS", Kind: models.PromoPercent, Value: 100})
	create(t, w, models.PromoCode{Code: "SEPARUH", Kind: models.PromoPercent, Value: 50, MaxUses: new(1)})
	in := with(w, w.Customer, testworld.Tomorrow, "10:00", "GRATIS")
	in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 7)}}
	// Nothing would be paid, but a calendar would be held for weeks.
	_, err := w.Bookings.Create(w.Ctx, in)
	testworld.WantErr(t, "a free start", err, promo.ErrSeries)
	in.PromoCode = "SEPARUH"
	b, err := w.Bookings.Create(w.Ctx, in)
	if err != nil || b.Price != 75000 {
		t.Fatalf("booking = %+v %v", b, err)
	}
	all, err := w.Bookings.SeriesOf(w.Ctx, b.ID, w.Customer.ID)
	if err != nil || len(all) != 2 || all[1].Price != 150000 || all[1].Discount != 0 {
		t.Errorf("series = %+v %v", all, err)
	}
}

func TestCodesOutOfUseDoNotGetInTheWay(t *testing.T) {
	w := testworld.New(t)
	service := promo.NewService(w.DB).WithClock(w.Clock.Now)
	old := create(t, w, models.PromoCode{ProviderID: &w.Provider.ID, Code: "MERDEKA", Kind: models.PromoFixed, Value: 1000})
	create(t, w, models.PromoCode{Code: "MERDEKA", Kind: models.PromoFixed, Value: 7000})
	off := promo.Limits{IsActive: false}
	if _, err := service.Update(w.Ctx, w.Owner.ID, &w.Provider.ID, old.ID, off); err != nil {
		t.Fatal(err)
	}
	if b, err := w.Bookings.Create(w.Ctx, with(w, w.Customer, testworld.Tomorrow, "10:00", "MERDEKA")); err != nil || b.Discount != 7000 {
		t.Errorf("a switched-off code of the business hides the one of Temu.in: %+v %v", b, err)
	}
	// 100 codes in use are the limit, not 100 codes ever.
	for i := range 100 {
		create(t, w, models.PromoCode{ProviderID: &w.Provider.ID, Code: fmt.Sprintf("KODE%d", i)})
	}
	next := models.PromoCode{ProviderID: &w.Provider.ID, Code: "BARU", Kind: models.PromoFixed, Value: 1, IsActive: true}
	_, err := service.Create(w.Ctx, w.Owner.ID, next)
	testworld.WantErr(t, "101 codes", err, promo.ErrTooMany)
	_, err = service.Update(w.Ctx, w.Owner.ID, &w.Provider.ID, old.ID, promo.Limits{IsActive: true})
	testworld.WantErr(t, "switching one back on", err, promo.ErrTooMany)
	var some models.PromoCode
	w.DB.First(&some, "code = 'KODE5'")
	if _, err := service.Update(w.Ctx, w.Owner.ID, &w.Provider.ID, some.ID, off); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(w.Ctx, w.Owner.ID, next); err != nil {
		t.Errorf("after switching one off: %v", err)
	}
}

func TestCodesCannotBeGuessedByBooking(t *testing.T) {
	w := testworld.New(t)
	payload := map[string]any{"provider_id": w.Provider.ID, "service_id": w.Paid.ID, "customer_name": "x", "promo_code": "TEBAK",
		"slot": map[string]any{"date": testworld.Tomorrow, "start_time": "10:00", "end_time": "11:00"}}
	for range 25 {
		if status, _ := w.Call(w.Customer, "POST", "/bookings", payload); status == 429 {
			return
		}
	}
	t.Error("no limit")
}

func TestEndpoints(t *testing.T) {
	w := testworld.New(t)
	engine := gin.New()
	private := engine.Group("/api", authtest.Stub())
	promo.NewHandlers(promo.NewService(w.DB).WithClock(w.Clock.Now), catalog.NewService(w.DB, notification.NewOutbox("")), ratelimit.New(nil)).Register(private, private.Group("/admin"))
	boss := testutil.CreateUser(t, w.DB, "admin")
	call := func(u *models.User, method, path string, payload any, want int, code any) map[string]any {
		t.Helper()
		status, body := authtest.Call(t, engine, u, method, path, payload)
		if status != want || (code != nil && body["code"] != code) {
			t.Errorf("%s %s %v = %d %v, want %d %v", method, path, payload, status, body, want, code)
		}
		return body
	}
	type object = map[string]any
	mine := "/providers/" + w.Provider.ID + "/promo-codes"
	made, _ := call(w.Owner, "POST", mine, object{"code": "hemat-10", "kind": "percent", "value": 10}, 400, "invalid_request")["promo_code"].(object)
	made, _ = call(w.Owner, "POST", mine, object{"code": "hemat 10", "kind": "percent", "value": 10, "starts_on": "2030-01-01", "ends_on": "2030-01-31", "max_uses": 5}, 201, nil)["promo_code"].(object)
	if made["code"] != "HEMAT10" || made["uses"] != 0.0 || made["ends_on"] != "2030-01-31" {
		t.Fatalf("created = %v", made)
	}
	call(w.Owner, "POST", mine, object{"code": "HEMAT10", "kind": "fixed", "value": 10}, 409, "promo_exists")
	call(w.Owner, "POST", mine, object{"code": "BANYAK", "kind": "percent", "value": 101}, 400, "invalid_promo_value")
	call(w.Owner, "POST", mine, object{"code": "BANYAK", "kind": "percent", "value": 0}, 400, nil)
	call(w.Owner, "POST", mine, object{"code": "BANYAK", "kind": "fixed", "value": 1, "starts_on": "2030-02-01", "ends_on": "2030-01-01"}, 400, "invalid_promo_dates")
	call(w.Owner, "POST", mine, object{"code": "BANYAK", "kind": "fixed", "value": 1, "ends_on": "besok"}, 400, nil)
	call(w.Customer, "GET", mine, nil, 403, nil)
	one := fmt.Sprintf("%s/%.0f", mine, made["id"])

	check := object{"provider_id": w.Provider.ID, "service_id": w.Paid.ID, "code": "Hemat 10"}
	if got := call(w.Customer, "POST", "/promo-codes/check", check, 200, nil); got["discount"] != 15000.0 || got["price"] != 135000.0 {
		t.Errorf("check = %v", got)
	}
	if _, err := w.Bookings.Create(w.Ctx, with(w, w.Customer, testworld.Tomorrow, "10:00", "HEMAT10")); err != nil {
		t.Fatal(err)
	}
	if list := call(w.Owner, "GET", mine, nil, 200, nil)["promo_codes"].([]any); len(list) != 1 || list[0].(object)["uses"] != 1.0 || list[0].(object)["discounted"] != 15000.0 {
		t.Errorf("list = %v", list)
	}
	if got := call(w.Owner, "PUT", one, object{"is_active": false}, 200, nil)["promo_code"].(object); got["is_active"] != false || got["max_uses"] != nil {
		t.Errorf("updated = %v", got)
	}
	call(w.Customer, "POST", "/promo-codes/check", check, 409, "promo_invalid")

	// Codes of Temu.in and of a business do not mix.
	call(boss, "PUT", fmt.Sprintf("/admin/promo-codes/%.0f", made["id"]), object{"max_uses": 1}, 404, nil)
	global, _ := call(boss, "POST", "/admin/promo-codes", object{"code": "TEMU", "kind": "fixed", "value": 5000, "max_uses": 5, "max_uses_per_customer": 1}, 201, nil)["promo_code"].(object)
	call(w.Owner, "PUT", fmt.Sprintf("%s/%.0f", mine, global["id"]), object{}, 404, nil)
	call(boss, "PUT", fmt.Sprintf("/admin/promo-codes/%.0f", global["id"]), object{"max_uses": 10}, 200, nil)
	call(boss, "PUT", "/admin/promo-codes/x", object{}, 404, nil)
	var audited int64
	if w.DB.Model(&models.AdminAudit{}).Where("target = 'promo:TEMU'").Count(&audited); audited != 2 {
		t.Errorf("%d audit entries, want 2", audited)
	}
	for range 25 {
		check["code"] = "TEBAK"
		if status, _ := authtest.Call(t, engine, w.Customer, "POST", "/promo-codes/check", check); status == 429 {
			return
		}
	}
	t.Error("codes can be guessed without limit")
}
