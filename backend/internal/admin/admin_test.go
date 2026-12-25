package admin_test

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/admin"
	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

var ctx = context.Background()

func newService(t *testing.T) (*gorm.DB, *auth.Service, *admin.Service) {
	db := testutil.DB(t)
	outbox := notification.NewOutbox("https://app.example.test")
	accounts := auth.NewService(db, outbox, auth.Config{Secret: "admin-test"})
	return db, accounts, admin.NewService(db, accounts, outbox)
}

func TestSuspension(t *testing.T) {
	db, accounts, s := newService(t)
	boss, user := testutil.CreateUser(t, db, "admin"), testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, user.ID)
	tokens, err := accounts.StartSession(ctx, user, auth.Device{})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Suspend(ctx, boss.ID, boss.ID, "x"); !errors.Is(err, admin.ErrOwnAccount) {
		t.Errorf("suspending oneself: %v", err)
	}
	if _, err := s.Suspend(ctx, boss.ID, 999, "x"); !errors.Is(err, admin.ErrUserNotFound) {
		t.Errorf("suspending nobody: %v", err)
	}
	u, err := s.Suspend(ctx, boss.ID, user.ID, "penipuan")
	if err != nil || u.SuspendedAt == nil || u.SuspensionReason != "penipuan" || u.Password != "" {
		t.Fatalf("suspended = %+v %v", u, err)
	}
	if _, err := s.Suspend(ctx, boss.ID, user.ID, "x"); !errors.Is(err, admin.ErrAlreadySuspended) {
		t.Errorf("suspending twice: %v", err)
	}
	// The open access token stops working at once, and the business is offline.
	if _, err := accounts.Authenticate(ctx, tokens.Access); !errors.Is(err, auth.ErrSessionInvalid) {
		t.Errorf("a suspended account still gets in: %v", err)
	}
	if err := db.First(p, "id = ?", p.ID).Error; err != nil || p.Bookable() {
		t.Errorf("the business is still bookable: %v", err)
	}

	// Nobody could look after a business whose owner is locked out.
	shop := catalog.NewService(db, notification.NewOutbox("https://app.example.test"))
	if _, err := shop.Decide(ctx, boss.ID, p.ID, catalog.DecisionRestore, ""); !errors.Is(err, catalog.ErrOwnerSuspended) {
		t.Errorf("restoring the business of a suspended owner: %v", err)
	}
	if u, err = s.Restore(ctx, boss.ID, user.ID); err != nil || u.SuspendedAt != nil {
		t.Fatalf("restored = %+v %v", u, err)
	}
	if _, err := s.Restore(ctx, boss.ID, user.ID); !errors.Is(err, admin.ErrNotSuspended) {
		t.Errorf("restoring twice: %v", err)
	}
	if err := db.First(p, "id = ?", p.ID).Error; err != nil || p.Status != models.ProviderSuspended {
		t.Errorf("the business came back by itself: %s %v", p.Status, err)
	}
	entries, total, err := s.Audit(ctx, admin.AuditFilter{Query: "user:" + strconv.Itoa(int(user.ID)), Page: 1, Limit: 10})
	if err != nil || total != 2 || entries[1].Action != "user.suspend" || entries[1].Details != "penipuan" || entries[0].Actor.Email != boss.Email {
		t.Errorf("audit = %+v %v", entries, err)
	}
}

// Suspending an account and its business at the same moment takes the same
// locks in the same order.
func TestDecisionsDoNotDeadlock(t *testing.T) {
	db, _, s := newService(t)
	shop := catalog.NewService(db, notification.NewOutbox("https://app.example.test"))
	boss, other := testutil.CreateUser(t, db, "admin"), testutil.CreateUser(t, db, "admin")
	for range 25 {
		owner := testutil.CreateUser(t, db, "user")
		p := testutil.CreateProvider(t, db, owner.ID)
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := s.Suspend(ctx, boss.ID, owner.ID, "x"); err != nil {
				t.Errorf("suspend account: %v", err)
			}
		})
		wg.Go(func() {
			if _, err := shop.Decide(ctx, other.ID, p.ID, catalog.DecisionSuspend, "x"); err != nil && !errors.Is(err, catalog.ErrDecision) {
				t.Errorf("suspend business: %v", err)
			}
		})
		wg.Wait()
	}
}

// Two administrators who demote each other at the same moment must not leave
// the platform without one.
func TestOneAdministratorAlwaysRemains(t *testing.T) {
	db, _, s := newService(t)
	for range 10 {
		a, b := testutil.CreateUser(t, db, "admin"), testutil.CreateUser(t, db, "admin")
		var wg sync.WaitGroup
		errs := make([]error, 2)
		wg.Go(func() { _, errs[0] = s.SetRole(ctx, a.ID, b.ID, models.RoleUser) })
		wg.Go(func() { _, errs[1] = s.SetRole(ctx, b.ID, a.ID, models.RoleUser) })
		wg.Wait()
		var admins int64
		db.Model(&models.User{}).Where("id IN ? AND role = 'admin'", []uint{a.ID, b.ID}).Count(&admins)
		if admins != 1 || (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("%d administrators left, errors %v", admins, errs)
		}
		if loser := errors.Join(errs...); !errors.Is(loser, apierr.Forbidden) {
			t.Fatalf("the demoted administrator got %v", loser)
		}
	}
}

func TestFilters(t *testing.T) {
	db, _, s := newService(t)
	boss, budi := testutil.CreateUser(t, db, "admin"), testutil.CreateUser(t, db, "user")
	db.Model(budi).Updates(map[string]any{"name": "Budi_100", "email": "budi@example.test"})
	p := testutil.CreateProvider(t, db, budi.ID)
	b := testutil.CreateBooking(t, db, budi.ID, p.ID, nil, "2030-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	payment := &models.Payment{UserID: &budi.ID, BookingID: &b.ID, OrderID: "temu_abc", Amount: 1000, Currency: "IDR", Status: models.PaymentStatusSucceeded}
	if err := db.Create(payment).Error; err != nil {
		t.Fatal(err)
	}
	count := func(what string, total int64, err error, want int64) {
		t.Helper()
		if err != nil || total != want {
			t.Errorf("%s: %d, %v; want %d", what, total, err, want)
		}
	}
	yes, no := true, false
	for name, tc := range map[string]struct {
		f    admin.UserFilter
		want int64
	}{"all": {admin.UserFilter{}, 2}, "underscore": {admin.UserFilter{Query: "i_1"}, 1}, "email": {admin.UserFilter{Query: "BUDI@"}, 1}, "role": {admin.UserFilter{Role: "admin"}, 1},
		"suspended": {admin.UserFilter{Suspended: &yes}, 0}, "active": {admin.UserFilter{Suspended: &no}, 2}} {
		tc.f.Page, tc.f.Limit = 1, 10
		users, total, err := s.Users(ctx, tc.f)
		count("users "+name, total, err, tc.want)
		for _, u := range users {
			if u.Password != "" {
				t.Error("a password hash was loaded")
			}
		}
	}
	day := testutil.MustDate(t, "2030-01-08")
	for name, tc := range map[string]struct {
		f    admin.BookingFilter
		want int64
	}{"number": {admin.BookingFilter{Query: strconv.Itoa(int(b.ID))}, 1}, "email": {admin.BookingFilter{Query: "budi@example"}, 1}, "business": {admin.BookingFilter{Query: p.BusinessName}, 1},
		"status": {admin.BookingFilter{Status: "cancelled"}, 0}, "from": {admin.BookingFilter{From: &day}, 0}, "to": {admin.BookingFilter{To: &day, ProviderID: p.ID}, 1},
		// The search must stay inside the other conditions.
		"combined": {admin.BookingFilter{Query: "budi", Status: "cancelled"}, 0}} {
		tc.f.Page, tc.f.Limit = 1, 10
		_, total, err := s.Bookings(ctx, tc.f)
		count("bookings "+name, total, err, tc.want)
	}
	_, total, err := s.Payments(ctx, admin.PaymentFilter{Query: "ABC", Status: "succeeded", Page: 1, Limit: 10})
	count("payments", total, err, 1)
	_, total, err = s.Payments(ctx, admin.PaymentFilter{Query: "abc", Status: "pending", Page: 1, Limit: 10})
	count("pending payments", total, err, 0)
	_, total, err = s.Providers(ctx, admin.ProviderFilter{Query: "budi", Status: models.ProviderPending, Page: 1, Limit: 10})
	count("pending providers", total, err, 0)
	_, total, err = s.Providers(ctx, admin.ProviderFilter{Query: "budi", Page: 1, Limit: 10})
	count("providers", total, err, 1)
	_ = boss
}

func TestCategoriesAndNotifications(t *testing.T) {
	db, _, s := newService(t)
	boss := testutil.CreateUser(t, db, "admin")
	in := admin.CategoryInput{Slug: "Musik Rock", NameID: "Musik", NameEN: "Music", IsActive: new(true)}
	if _, err := s.CreateCategory(ctx, boss.ID, in); !errors.Is(err, admin.ErrCategorySlug) {
		t.Errorf("bad slug: %v", err)
	}
	in.Slug = "musik"
	created, err := s.CreateCategory(ctx, boss.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCategory(ctx, boss.ID, in); !errors.Is(err, admin.ErrCategoryExists) {
		t.Errorf("same slug again: %v", err)
	}
	in.Slug, in.NameID, in.IsActive = "lain", "Musik baru", new(false)
	if c, err := s.UpdateCategory(ctx, boss.ID, created.ID, in); err != nil || c.Slug != "musik" || c.NameID != "Musik baru" || c.IsActive {
		t.Errorf("updated = %+v %v", c, err)
	}
	if _, err := s.UpdateCategory(ctx, boss.ID, 9999, in); !errors.Is(err, admin.ErrCategoryNotFound) {
		t.Errorf("unknown category: %v", err)
	}
	if list, total, err := s.Categories(ctx, 1, 3); err != nil || total != 10 || len(list) != 3 {
		t.Errorf("categories = %d of %d %v", len(list), total, err)
	}

	n := &models.Notification{Type: "password_changed", Template: "password_changed", DeduplicationKey: "k", RecipientEmail: "a@example.test", Subject: "s", Payload: "{}", Status: models.NotificationStatusSent, Attempts: 8, NextAttemptAt: new(time.Now())}
	if err := db.Create(n).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.RetryNotification(ctx, boss.ID, n.ID); !errors.Is(err, admin.ErrNotificationNotDead) {
		t.Errorf("retry a sent message: %v", err)
	}
	db.Model(n).Update("status", models.NotificationStatusDeadLetter)
	if got, err := s.RetryNotification(ctx, boss.ID, n.ID); err != nil || got.Status != models.NotificationStatusPending || got.Attempts != 0 {
		t.Errorf("retried = %+v %v", got, err)
	}
	db.Model(n).Updates(map[string]any{"status": models.NotificationStatusDeadLetter, "channel": models.NotificationChannelWhatsApp})
	if _, err := s.RetryNotification(ctx, boss.ID, n.ID); !errors.Is(err, admin.ErrChannelOff) {
		t.Errorf("retry while WhatsApp is off: %v", err)
	}
	if _, err := s.RetryNotification(ctx, boss.ID, 9999); !errors.Is(err, admin.ErrNotificationNotFound) {
		t.Errorf("retry nothing: %v", err)
	}
}
