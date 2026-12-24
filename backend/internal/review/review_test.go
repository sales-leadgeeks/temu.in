package review_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"gorm.io/gorm"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/review"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

var ctx = context.Background()

func rating(t *testing.T, db *gorm.DB, id string) (int, float64) {
	t.Helper()
	var p models.ServiceProvider
	if err := db.First(&p, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return p.RatingCount, p.RatingAvg
}

func TestReviews(t *testing.T) {
	db := testutil.DB(t)
	s := review.NewService(db, notification.NewOutbox("https://app.example.test"))
	owner, customer, stranger, admin := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "admin")
	p := testutil.CreateProvider(t, db, owner.ID)
	booking := func(start, end, status string) uint {
		return testutil.CreateBooking(t, db, customer.ID, p.ID, nil, "2030-01-07", start, end, status).ID
	}
	done, open := booking("09:00", "10:00", models.BookingStatusCompleted), booking("11:00", "12:00", models.BookingStatusConfirmed)

	for name, tc := range map[string]struct {
		user, booking uint
		want          error
	}{
		"somebody else's booking": {stranger.ID, done, review.ErrBookingNotFound},
		"unknown booking":         {customer.ID, 999, review.ErrBookingNotFound},
		"unfinished booking":      {customer.ID, open, review.ErrNotCompleted},
	} {
		if _, err := s.Create(ctx, tc.user, tc.booking, 5, ""); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}

	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.Create(ctx, customer.ID, done, 4, "bagus") })
	}
	wg.Wait()
	created := 0
	for _, err := range errs {
		if err == nil {
			created++
		} else if !errors.Is(err, review.ErrReviewExists) {
			t.Error(err)
		}
	}
	if count, average := rating(t, db, p.ID); created != 1 || count != 1 || average != 4 {
		t.Fatalf("created %d, rating %d × %.2f", created, count, average)
	}

	// Reviews of different bookings at the same moment all count.
	var ids []uint
	for hour := range 5 {
		ids = append(ids, testutil.CreateBooking(t, db, customer.ID, p.ID, nil, "2030-01-08", []string{"09:00", "10:00", "11:00", "12:00", "13:00"}[hour], []string{"10:00", "11:00", "12:00", "13:00", "14:00"}[hour], models.BookingStatusCompleted).ID)
	}
	for i, id := range ids {
		wg.Go(func() {
			if _, err := s.Create(ctx, customer.ID, id, i%2+1, ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if count, average := rating(t, db, p.ID); count != 6 || average != 1.83 {
		t.Errorf("rating %d × %.2f, want 6 × 1.83", count, average)
	}
	stars, err := s.Distribution(ctx, p.ID)
	if err != nil || stars != [5]int64{3, 2, 0, 1, 0} {
		t.Errorf("distribution = %v %v", stars, err)
	}

	list, total, err := s.List(ctx, review.Filter{ProviderID: p.ID, Rating: 4, Page: 1, Limit: 10})
	if err != nil || total != 1 || list[0].User.Name != customer.Name {
		t.Fatalf("list = %v %v", list, err)
	}
	id := list[0].ID

	for range 2 {
		if r, err := s.Reply(ctx, id, "Terima kasih"); err != nil || r.Reply != "Terima kasih" || r.RepliedAt == nil {
			t.Fatalf("reply = %+v %v", r, err)
		}
	}
	var mails int64
	db.Model(&models.Notification{}).Where("type = ?", models.NotificationTypeReviewReply).Count(&mails)
	if mails != 1 {
		t.Errorf("an edited reply sent %d messages, want 1", mails)
	}
	if r, err := s.Reply(ctx, id, ""); err != nil || r.RepliedAt != nil {
		t.Errorf("removed reply = %+v %v", r, err)
	}

	if _, err := s.Moderate(ctx, admin.ID, id, true, " "); !errors.Is(err, review.ErrReasonRequired) {
		t.Errorf("hidden without a reason: %v", err)
	}
	if _, err := s.Moderate(ctx, admin.ID, id, true, "kasar"); err != nil {
		t.Fatal(err)
	}
	if count, average := rating(t, db, p.ID); count != 5 || average != 1.4 {
		t.Errorf("rating with a hidden review: %d × %.2f, want 5 × 1.40", count, average)
	}
	if _, total, _ := s.List(ctx, review.Filter{ProviderID: p.ID, Status: models.ReviewPublished, Page: 1, Limit: 10}); total != 5 {
		t.Errorf("%d published reviews, want 5", total)
	}
	if r, err := s.Moderate(ctx, admin.ID, id, false, ""); err != nil || r.HiddenReason != "" {
		t.Errorf("published again: %+v %v", r, err)
	}
	if count, _ := rating(t, db, p.ID); count != 6 {
		t.Errorf("%d reviews count, want 6", count)
	}
	for _, unknown := range []string{"x", "00000000-0000-0000-0000-000000000000"} {
		if _, err := s.Get(ctx, unknown); !errors.Is(err, review.ErrNotFound) {
			t.Errorf("review %q: %v", unknown, err)
		}
	}
}

func TestAuthorsAreShortened(t *testing.T) {
	for full, want := range map[string]string{"": "", "Budi": "Budi", "Siti Nur Aisyah": "Siti A.", "  Éva  Ångström ": "Éva Å."} {
		if got := review.NewDTO(&models.Review{User: models.User{Name: full}}).AuthorName; got != want {
			t.Errorf("%q is shown as %q, want %q", full, got, want)
		}
	}
}
