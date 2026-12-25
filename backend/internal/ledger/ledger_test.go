package ledger_test

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/ledger"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/promo"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/secretbox"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestMain(m *testing.M) {
	auth.HashCost = 4
	os.Exit(testutil.Main(m))
}

const password = "kucing terbang tinggi"

type fixture struct {
	*testworld.World
	books *ledger.Service
	admin *models.User
}

// setup gives Temu.in a fee in hundredths of a percent.
func setup(t *testing.T, fee int) *fixture {
	w := testworld.New(t)
	l := &ledger.Ledger{FeeBPS: fee}
	w.Payments.WithLedger(l)
	box, err := secretbox.New("test key")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	w.DB.Model(w.Owner).Update("password", hash)
	return &fixture{World: w, books: ledger.NewService(w.DB, box, w.Outbox, l).WithClock(w.Clock.Now), admin: testutil.CreateUser(t, w.DB, "admin")}
}

func (f *fixture) balance(what string, available, pending int64) {
	f.T.Helper()
	got, err := f.books.Balance(f.Ctx, f.Provider.ID)
	if err != nil || got.Available != available || got.Pending != pending {
		f.T.Errorf("%s: %d available and %d pending, want %d and %d (%v)", what, got.Available, got.Pending, available, pending, err)
	}
}

func (f *fixture) entries(b *models.Booking) string {
	f.T.Helper()
	var out []string
	if err := f.DB.Model(&models.LedgerEntry{}).Where("booking_id = ?", b.ID).Order("id").Pluck("kind || ' ' || amount", &out).Error; err != nil {
		f.T.Fatal(err)
	}
	return strings.Join(out, ", ")
}

func (f *fixture) code(kind string, value int64, mine bool) string {
	f.T.Helper()
	p := models.PromoCode{Code: fmt.Sprintf("KODE%d%t", value, mine), Kind: kind, Value: value, IsActive: true, MaxUses: new(100), MaxDiscount: new(int64(1000000))}
	if mine {
		p.ProviderID = &f.Provider.ID
	}
	made, err := promo.NewService(f.DB).Create(f.Ctx, f.admin.ID, p)
	if err != nil {
		f.T.Fatal(err)
	}
	return made.Code
}

func (f *fixture) paid(date, start, code string) *models.Booking {
	f.T.Helper()
	in := f.Input(f.Paid, date, start)
	in.PromoCode = code
	b, err := f.Bookings.Create(f.Ctx, in)
	if err != nil {
		f.T.Fatal(err)
	}
	if b.Payment != nil {
		f.Pay(b.Payment.OrderID, "settlement", "qris")
	}
	return b
}

func (f *fixture) cancel(b *models.Booking, by string) {
	f.T.Helper()
	if err := f.Bookings.Cancel(f.Ctx, b.ID, by, "x"); err != nil {
		f.T.Fatal(err)
	}
}

func TestMoneyOfABooking(t *testing.T) {
	f := setup(t, 1000) // 10%
	b := f.paid(testworld.NextWeek, "10:00", "")
	if got := f.entries(b); got != "payment 150000, fee -15000" {
		t.Errorf("paid = %s", got)
	}
	f.balance("before the appointment", 0, 135000)
	// Nothing changes when the same news arrives again.
	if err := f.DB.Transaction(func(tx *gorm.DB) error { return f.Payments.Ledger().Sync(tx, b.ID, f.Clock.Now()) }); err != nil {
		t.Fatal(err)
	}
	f.Pay(b.Payment.OrderID, "settlement", "qris")

	// A new fee counts for new bookings only, also when an old one is refunded.
	f.Payments.Ledger().FeeBPS = 2000
	other := f.paid(testworld.NextWeek, "12:00", "")
	f.balance("two bookings", 0, 135000+120000)
	f.cancel(b, models.CancelledByCustomer)
	if got := f.entries(b); got != "payment 150000, fee -15000, refund -150000, fee 15000" {
		t.Errorf("refunded = %s", got)
	}
	f.balance("after a refund", 0, 120000)
	f.Clock.Advance(9 * 24 * time.Hour)
	f.Run(f.Bookings.Housekeep)
	f.balance("after the appointment", 120000, 0)
	if got := f.entries(other); got != "payment 150000, fee -30000" {
		t.Errorf("the other = %s", got)
	}
}

func TestLateCancellationBelongsToTheBusiness(t *testing.T) {
	f := setup(t, 0)
	b := f.paid(testworld.Tomorrow, "10:00", "")
	f.Clock.Advance(10 * time.Hour) // less than a day ahead
	f.cancel(b, models.CancelledByCustomer)
	f.balance("late cancellation", 150000, 0)
}

func TestDiscountsOfTemuIn(t *testing.T) {
	f := setup(t, 1000)
	half, all := f.code(models.PromoPercent, 50, false), f.code(models.PromoPercent, 100, false)
	own := f.code(models.PromoFixed, 30000, true)

	a := f.paid(testworld.NextWeek, "10:00", half)
	if got := f.entries(a); got != "payment 75000, subsidy 75000, fee -15000" {
		t.Errorf("half price = %s", got)
	}
	free := f.paid(testworld.NextWeek, "11:00", all)
	if got := f.entries(free); got != "subsidy 150000, fee -15000" {
		t.Errorf("for nothing = %s", got)
	}
	// The business bears its own discount.
	c := f.paid(testworld.NextWeek, "12:00", own)
	if got := f.entries(c); got != "payment 120000, fee -12000" {
		t.Errorf("own code = %s", got)
	}
	f.balance("all three", 0, 135000+135000+108000)

	f.cancel(a, models.CancelledByCustomer)
	f.cancel(free, models.CancelledByCustomer)
	f.cancel(c, models.CancelledByProvider)
	f.balance("all cancelled in time", 0, 0)

}

// A code of Temu.in is worth money to the business, so nobody may get it twice,
// or without a customer who pays or comes.
func TestDiscountsCannotBeFarmed(t *testing.T) {
	f := setup(t, 0)
	once := func(code string, percent int64) string {
		t.Helper()
		if _, err := promo.NewService(f.DB).Create(f.Ctx, f.admin.ID, models.PromoCode{Code: code, Kind: models.PromoPercent, Value: percent, MaxDiscount: new(int64(1000000)), MaxUses: new(1), MaxUsesPerCustomer: new(1), IsActive: true}); err != nil {
			t.Fatal(err)
		}
		return code
	}
	f.DB.Model(f.Provider).Update("cancellation_cutoff_hours", 720) // every cancellation is late
	all, half := once("SEMUA", 100), once("SEPARUH", 50)
	for range 3 {
		f.cancel(f.paid(testworld.Tomorrow, "10:00", all), models.CancelledByCustomer)
	}
	f.balance("free bookings that never happened", 0, 0)
	f.cancel(f.paid(testworld.Tomorrow, "10:00", half), models.CancelledByCustomer)
	f.balance("one late cancellation", 150000, 0)
	in := f.Input(f.Paid, testworld.Tomorrow, "11:00")
	in.PromoCode = half
	_, err := f.Bookings.Create(f.Ctx, in)
	testworld.WantErr(t, "the same code again", err, promo.ErrAlreadyUsed)

	in.UserID, in.PromoCode = f.Owner.ID, once("LAGI", 100)
	_, err = f.Bookings.Create(f.Ctx, in)
	testworld.WantErr(t, "an owner books themselves", err, promo.ErrInvalid)

	for what, p := range map[string]models.PromoCode{
		"without an end":    {Code: "TANPA1", Kind: models.PromoFixed, Value: 1000},
		"without a ceiling": {Code: "TANPA2", Kind: models.PromoPercent, Value: 10, MaxUses: new(5)},
	} {
		_, err := promo.NewService(f.DB).Create(f.Ctx, f.admin.ID, p)
		testworld.WantErr(t, "a code of Temu.in "+what, err, promo.ErrOpenEnded)
	}
}

// Money that can still be refunded is not paid out.
func TestPayoutWaitsUntilTheBookingIsClosed(t *testing.T) {
	f := setup(t, 0)
	f.account("1234567890")
	b := f.paid(testworld.Tomorrow, "10:00", "")
	f.Clock.Advance(34 * time.Hour) // just over
	f.Run(f.Bookings.Housekeep)
	f.balance("the business can still cancel", 0, 150000)
	_, err := f.books.CreatePayout(f.Ctx, f.admin.ID, f.Provider.ID, 1)
	testworld.WantErr(t, "payout", err, ledger.ErrBalance)
	f.Clock.Advance(24 * time.Hour)
	f.Run(f.Bookings.Housekeep)
	f.balance("closed", 150000, 0)
	if err := f.Bookings.Cancel(f.Ctx, b.ID, models.CancelledByProvider, "x"); err == nil {
		t.Error("a closed booking was cancelled")
	}
}

// The bank takes back what is left after an earlier refund, no more and no less.
func TestChargebackAfterAPartialRefund(t *testing.T) {
	f := setup(t, 0)
	b := f.paid(testworld.NextWeek, "10:00", "")
	if err := f.Gateway.RefundInDashboard(b.Payment.OrderID, 50000); err != nil {
		t.Fatal(err)
	}
	sync := func(status string) {
		t.Helper()
		if err := f.Gateway.SetStatus(b.Payment.OrderID, status, "credit_card"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Payments.Sync(f.Ctx, b.Payment.OrderID); err != nil {
			t.Fatal(err)
		}
	}
	f.balance("paid", 0, 150000)
	sync("partial_refund")
	f.balance("partly refunded", 0, 100000)
	sync("partial_chargeback") // Midtrans does not say how much; a person has to look
	f.balance("disputed", 0, 100000)
	sync("chargeback")
	f.balance("taken back", 0, 0)
	if got := f.Reload(b); got.Status != models.BookingStatusCancelled || got.PaymentStatus != models.BookingPaymentRefunded {
		t.Errorf("booking = %s/%s", got.Status, got.PaymentStatus)
	}
}

// After a restore the customer may have their money back already, although the
// rows say paid. The restore asks for every payment to be checked again.
func TestPaymentsAreCheckedAgainAfterARestore(t *testing.T) {
	f := setup(t, 0)
	b := f.paid(testworld.NextWeek, "10:00", "")
	kept := f.paid(testworld.NextWeek, "13:00", "")
	if err := f.Gateway.RefundInDashboard(b.Payment.OrderID, 150000); err != nil {
		t.Fatal(err)
	}
	f.Run(f.Payments.Reconcile)
	f.balance("nobody asked again", 0, 300000)
	script, err := os.ReadFile("../../../deploy/temu")
	if err != nil {
		t.Fatal(err)
	}
	statement := regexp.MustCompile(`"(UPDATE payments SET next_check_at[^"]+)"`).FindSubmatch(script)
	if statement == nil {
		t.Fatal("deploy/temu restore does not ask for payments to be checked")
	}
	if err := f.DB.Exec(string(statement[1])).Error; err != nil {
		t.Fatal(err)
	}
	f.DB.Model(&models.Payment{}).Where("next_check_at IS NOT NULL").Update("next_check_at", f.Clock.Now())
	f.Run(f.Payments.Reconcile)
	f.balance("the refund is known", 0, 150000)
	if got := f.Reload(b); got.Status != models.BookingStatusCancelled {
		t.Errorf("refunded booking is %s", got.Status)
	}
	if got := f.Reload(kept); got.Status != models.BookingStatusConfirmed {
		t.Errorf("the other booking is %s", got.Status)
	}
	var open int64
	if f.DB.Model(&models.Payment{}).Where("next_check_at IS NOT NULL").Count(&open); open != 0 {
		t.Errorf("%d payments are checked for ever", open)
	}
}

func TestNewKeysForBankAccounts(t *testing.T) {
	f := setup(t, 0)
	f.account("1234567890")
	f.cancel(f.lateBooking(), models.CancelledByCustomer)
	with := func(keys ...string) *ledger.Service {
		box, err := secretbox.New(keys[0], keys[1:]...)
		if err != nil {
			t.Fatal(err)
		}
		return ledger.NewService(f.DB, box, f.Outbox, &ledger.Ledger{}).WithClock(f.Clock.Now)
	}
	_, err := with("third key").CreatePayout(f.Ctx, f.admin.ID, f.Provider.ID, 1000)
	testworld.WantErr(t, "without the old key", err, ledger.ErrUnreadableAccount)
	f.balance("nothing was set aside", 150000, 0)
	if _, err := f.books.CreatePayout(f.Ctx, f.admin.ID, f.Provider.ID, 1000); err != nil {
		t.Fatal(err)
	}
	if err := with("second key", "test key").Reseal(f.Ctx); err != nil {
		t.Fatal(err)
	}
	books := with("second key") // the first one is gone now
	p, err := books.CreatePayout(f.Ctx, f.admin.ID, f.Provider.ID, 2000)
	if err != nil {
		t.Fatal(err)
	}
	found, _, err := books.Payouts(f.Ctx, ledger.PayoutFilter{Page: 1, Limit: 10})
	if err != nil || len(found) != 2 {
		t.Fatalf("payouts = %v %v", found, err)
	}
	for i := range found {
		if number, err := books.Number(&found[i]); err != nil || number != "1234567890" {
			t.Errorf("payout %d of %d: %q %v", found[i].ID, p.ID, number, err)
		}
	}
}

// lateBooking is paid and starts too soon for a refund.
func (f *fixture) lateBooking() *models.Booking {
	f.T.Helper()
	b := f.paid(testworld.Tomorrow, "10:00", "")
	f.Clock.Advance(10 * time.Hour)
	return b
}

// Money that was never the business's leaves no trace in its balance.
func TestPaymentsWithoutAnAppointment(t *testing.T) {
	f := setup(t, 1000)
	b := f.Book(f.Paid, testworld.NextWeek, "10:00")
	f.Clock.Advance(31 * time.Minute)
	f.Run(f.Bookings.ExpireHolds)
	in := f.Input(f.Paid, testworld.NextWeek, "10:00")
	in.UserID = testutil.CreateUser(t, f.DB, "user").ID
	if _, err := f.Bookings.Create(f.Ctx, in); err != nil {
		t.Fatal(err)
	}
	f.Pay(b.Payment.OrderID, "settlement", "bank_transfer")
	if got := f.entries(b); got != "payment 150000, refund -150000" {
		t.Errorf("paid too late = %s", got)
	}
	f.balance("paid too late", 0, 0)
	// An administrator finds that the refund is not owed.
	r := f.RefundsOf(b)[0]
	if err := f.Payments.DismissRefund(f.Ctx, r.ID, f.admin.ID, "x", func(*gorm.DB, *models.Refund) error { return nil }); err != nil {
		t.Fatal(err)
	}
	f.balance("dismissed refund", 135000, 0)
}

func (f *fixture) account(number string) {
	f.T.Helper()
	if _, err := f.books.SetAccount(f.Ctx, f.Provider, password, ledger.Bank{Name: "BCA", Holder: "PT Melati", Number: number}); err != nil {
		f.T.Fatal(err)
	}
}

func TestPayouts(t *testing.T) {
	f := setup(t, 0)
	b := f.paid(testworld.Tomorrow, "10:00", "")
	f.paid(testworld.NextWeek, "10:00", "")
	f.Clock.Advance(60 * time.Hour) // the first appointment is over
	f.Run(f.Bookings.Housekeep)
	f.balance("one is over", 150000, 150000)

	pay := func(amount int64) (*models.Payout, error) {
		return f.books.CreatePayout(f.Ctx, f.admin.ID, f.Provider.ID, amount)
	}
	_, err := pay(1000)
	testworld.WantErr(t, "without a bank account", err, ledger.ErrNoAccount)
	f.account("123-456-7890")
	_, err = pay(150001)
	testworld.WantErr(t, "more than is available", err, ledger.ErrBalance)

	// Everybody clicks at once: the money goes out once.
	var made atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := pay(150000); err == nil {
				made.Add(1)
			} else if !errors.Is(err, ledger.ErrBalance) {
				t.Errorf("payout: %v", err)
			}
		})
	}
	wg.Wait()
	if made.Load() != 1 {
		t.Fatalf("%d payouts of the same money", made.Load())
	}
	f.balance("set aside", 0, 150000)
	found, _, err := f.books.Payouts(f.Ctx, ledger.PayoutFilter{Status: models.PayoutPending, Page: 1, Limit: 10})
	if err != nil || len(found) != 1 {
		t.Fatalf("payouts = %v %v", found, err)
	}
	// Changing the account later does not redirect a transfer that is on its way.
	f.Clock.Advance(time.Second)
	f.account("999999999")
	if number, err := f.books.Number(&found[0]); err != nil || number != "1234567890" {
		t.Errorf("account number = %q %v", number, err)
	}
	if _, err := f.books.ClosePayout(f.Ctx, f.admin.ID, found[0].ID, models.PayoutCancelled, "rekening salah"); err != nil {
		t.Fatal(err)
	}
	f.balance("cancelled", 150000, 150000)
	p, err := pay(150000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.books.ClosePayout(f.Ctx, f.admin.ID, p.ID, models.PayoutPaid, "TRX-1"); err != nil {
		t.Fatal(err)
	}
	_, err = f.books.ClosePayout(f.Ctx, f.admin.ID, p.ID, models.PayoutCancelled, "x")
	testworld.WantErr(t, "cancel what was transferred", err, ledger.ErrPayoutClosed)
	// The bank sends it back; then the second attempt works.
	if _, err := f.books.ClosePayout(f.Ctx, f.admin.ID, p.ID, models.PayoutReturned, "rekening tutup"); err != nil {
		t.Fatal(err)
	}
	f.balance("returned by the bank", 150000, 150000)
	if p, err = pay(150000); err != nil {
		t.Fatal(err)
	}
	if _, err := f.books.ClosePayout(f.Ctx, f.admin.ID, p.ID, models.PayoutPaid, "TRX-2"); err != nil {
		t.Fatal(err)
	}
	if f.Mails(models.NotificationTypePayoutPaid) != 2 || f.Mails(models.NotificationTypePayoutReturned) != 1 || f.Mails(models.NotificationTypeSecurityChanged) != 2 {
		t.Error("the owner was not told")
	}

	// A chargeback after the payout leaves a debt, settled by later bookings.
	if err := f.Gateway.SetStatus(b.Payment.OrderID, "chargeback", "qris"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Payments.Sync(f.Ctx, b.Payment.OrderID); err != nil {
		t.Fatal(err)
	}
	f.balance("after a chargeback", -150000, 150000)
	_, err = pay(1)
	testworld.WantErr(t, "a payout from a debt", err, ledger.ErrBalance)
	f.Clock.Advance(10 * 24 * time.Hour)
	f.Run(f.Bookings.Housekeep)
	f.balance("settled", 0, 0)
}

func TestBankAccount(t *testing.T) {
	f := setup(t, 0)
	_, err := f.books.SetAccount(f.Ctx, f.Provider, "wrong", ledger.Bank{Name: "BCA", Holder: "x", Number: "1234567890"})
	testworld.WantErr(t, "wrong password", err, auth.ErrWrongPassword)
	for _, number := range []string{"12345", "12345678901234567890123", "12345x789", ""} {
		_, err := f.books.SetAccount(f.Ctx, f.Provider, password, ledger.Bank{Name: "BCA", Holder: "x", Number: number})
		testworld.WantErr(t, number, err, ledger.ErrAccountNumber)
	}
	f.account("1234567890")
	var stored []byte
	f.DB.Raw("SELECT account_number FROM payout_accounts").Scan(&stored)
	if strings.Contains(string(stored), "1234567890") {
		t.Error("the number is stored as it is")
	}
}

func TestEntriesCannotBeChanged(t *testing.T) {
	f := setup(t, 0)
	f.paid(testworld.Tomorrow, "10:00", "")
	for _, query := range []string{"UPDATE ledger_entries SET amount = 1", "DELETE FROM ledger_entries"} {
		if err := f.DB.Exec(query).Error; err == nil || !strings.Contains(err.Error(), "cannot be changed") {
			t.Errorf("%s: %v", query, err)
		}
	}
}

func TestEndpoints(t *testing.T) {
	f := setup(t, 250)
	f.paid(testworld.Tomorrow, "10:00", "")
	f.Clock.Advance(60 * time.Hour)
	f.Run(f.Bookings.Housekeep)
	engine := gin.New()
	private := engine.Group("/api", authtest.Stub())
	ledger.NewHandlers(f.books, authtest.Providers{DB: f.DB}, ratelimit.New(nil)).Register(private, private.Group("/admin", auth.RequireRole(models.RoleAdmin)))
	type object = map[string]any
	call := func(u *models.User, method, path string, payload any, want int, code any) object {
		t.Helper()
		status, body := authtest.Call(t, engine, u, method, path, payload)
		if status != want || (code != nil && body["code"] != code) {
			t.Errorf("%s %s = %d %v, want %d %v", method, path, status, body, want, code)
		}
		return body
	}
	mine := "/providers/" + f.Provider.ID
	bank := object{"bank_name": "BCA", "account_holder": "PT Melati", "account_number": "1234567890", "password": password}
	call(f.admin, "PUT", mine+"/payout-account", bank, 403, nil) // not even an administrator
	call(f.Customer, "PUT", mine+"/payout-account", bank, 403, nil)
	call(f.Customer, "GET", mine+"/balance", nil, 403, nil)
	call(f.Customer, "GET", mine+"/ledger", nil, 403, nil)
	call(f.Customer, "GET", mine+"/payouts", nil, 403, nil)
	call(f.Owner, "POST", "/admin/payouts", object{"provider_id": f.Provider.ID, "amount": 1}, 403, nil)
	if got := call(f.Owner, "PUT", mine+"/payout-account", bank, 200, nil)["account"].(object); got["last4"] != "7890" || got["account_number"] != nil {
		t.Errorf("account = %v", got)
	}
	got := call(f.Owner, "GET", mine+"/balance", nil, 200, nil)
	if got["available"] != 146250.0 || got["fee_percent"] != 2.5 || got["account"].(object)["bank_name"] != "BCA" {
		t.Errorf("balance = %v", got)
	}
	if list := call(f.Owner, "GET", mine+"/ledger", nil, 200, nil)["entries"].([]any); len(list) != 2 || list[1].(object)["booking"].(object)["customer_name"] == "" {
		t.Errorf("entries = %v", list)
	}
	if list := call(f.admin, "GET", "/admin/balances", nil, 200, nil)["balances"].([]any); len(list) != 1 || list[0].(object)["available"] != 146250.0 || list[0].(object)["account_changed_at"] == nil {
		t.Errorf("balances = %v", list)
	}
	if list := call(f.admin, "GET", "/admin/balances?q=100%25", nil, 200, nil)["balances"].([]any); len(list) != 0 {
		t.Errorf("searching for something else finds %v", list)
	}
	call(f.admin, "POST", "/admin/payouts", object{"provider_id": f.Provider.ID, "amount": 146251}, 409, "payout_exceeds_balance")
	call(f.admin, "POST", "/admin/payouts", object{"provider_id": "00000000-0000-0000-0000-000000000000", "amount": 1}, 404, nil)
	made := call(f.admin, "POST", "/admin/payouts", object{"provider_id": f.Provider.ID, "amount": 146250}, 201, nil)["payout"].(object)
	if made["account_number"] != "1234567890" || made["business_name"] == "" {
		t.Errorf("payout = %v", made)
	}
	one := fmt.Sprintf("/admin/payouts/%.0f", made["id"])
	call(f.admin, "POST", one+"/paid", object{}, 400, nil)
	if paid := call(f.admin, "POST", one+"/paid", object{"note": "TRX-9"}, 200, nil)["payout"].(object); paid["status"] != "paid" || paid["account_number"] != nil {
		t.Errorf("paid = %v", paid)
	}
	call(f.admin, "POST", one+"/cancel", object{"note": "x"}, 409, "payout_closed")
	if back := call(f.admin, "POST", one+"/returned", object{"note": "rekening tutup"}, 200, nil)["payout"].(object); back["status"] != "returned" || back["note"] != "TRX-9; rekening tutup" {
		t.Errorf("returned = %v", back)
	}
	call(f.admin, "POST", "/admin/payouts/999/paid", object{"note": "x"}, 404, nil)
	call(f.admin, "GET", "/admin/payouts?status=returned", nil, 200, nil)
	call(f.admin, "GET", "/admin/payouts?status=x", nil, 400, nil)
	if list := call(f.Owner, "GET", mine+"/payouts", nil, 200, nil)["payouts"].([]any); len(list) != 1 || list[0].(object)["account_number"] != nil || list[0].(object)["status"] != "returned" {
		t.Errorf("own payouts = %v", list)
	}
}
