package testutil

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

var fixtureSeq atomic.Uint64

func nextSeq() uint64 { return fixtureSeq.Add(1) }

// CreateUser inserts a verified user with a unique email and the given role
// ("user", "provider", "admin").
func CreateUser(t *testing.T, db *gorm.DB, role string) *models.User {
	t.Helper()
	n := nextSeq()
	u := &models.User{
		Email:      fmt.Sprintf("user%d@example.test", n),
		Password:   "not-a-real-hash",
		Name:       fmt.Sprintf("User %d", n),
		Role:       role,
		IsVerified: true,
	}
	if err := db.Omit(clause.Associations).Create(u).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	return u
}

// CreateProvider inserts an approved, active provider owned by userID, with one
// unnamed person.
func CreateProvider(t *testing.T, db *gorm.DB, userID uint) *models.ServiceProvider {
	t.Helper()
	n := nextSeq()
	p := &models.ServiceProvider{
		UserID:       userID,
		BusinessName: fmt.Sprintf("Provider %d", n),
		CategoryID:   1, // seeded by the migrations
		Slug:         fmt.Sprintf("provider-%d", n),
		City:         "Jakarta Selatan",
		Status:       models.ProviderApproved,
		Description:  "test provider",
		Address:      "Jl. Test No. 1",
		Timezone:     localtime.Jakarta, MinNoticeMinutes: models.DefaultMinNoticeMinutes,
		MaxAdvanceDays: models.DefaultMaxAdvanceDays, CancellationCutoffHours: models.DefaultCancellationCutoffHours,
		IsActive: true,
	}
	if err := db.Omit(clause.Associations).Create(p).Error; err != nil {
		t.Fatalf("create provider: %v", err)
	}
	CreateStaff(t, db, p.ID, "")
	return p
}

// CreateStaff inserts an active person who does every service the business has
// so far.
func CreateStaff(t *testing.T, db *gorm.DB, providerID, name string) *models.Staff {
	t.Helper()
	m := &models.Staff{ProviderID: providerID, Name: name, IsActive: true, SortOrder: int(nextSeq())}
	if err := db.Omit(clause.Associations).Create(m).Error; err != nil {
		t.Fatalf("create staff: %v", err)
	}
	if err := db.Exec("INSERT INTO staff_services (staff_id, service_id, provider_id) SELECT ?, id, provider_id FROM services WHERE provider_id = ?", m.ID, providerID).Error; err != nil {
		t.Fatalf("create staff services: %v", err)
	}
	return m
}

// FirstStaff returns the person CreateProvider added.
func FirstStaff(t *testing.T, db *gorm.DB, providerID string) *models.Staff {
	t.Helper()
	var m models.Staff
	if err := db.Order("created_at, id").First(&m, "provider_id = ?", providerID).Error; err != nil {
		t.Fatalf("load staff: %v", err)
	}
	return &m
}

// CreateService inserts an active service for providerID that everybody there
// does.
func CreateService(t *testing.T, db *gorm.DB, providerID string, durationMinutes int, price int64) *models.Service {
	t.Helper()
	n := nextSeq()
	s := &models.Service{
		ProviderID: providerID,
		Name:       fmt.Sprintf("Service %d", n),
		Duration:   durationMinutes,
		Price:      price,
		IsActive:   true,
	}
	if err := db.Omit(clause.Associations).Create(s).Error; err != nil {
		t.Fatalf("create service: %v", err)
	}
	if err := db.Exec("INSERT INTO staff_services (staff_id, service_id, provider_id) SELECT id, ?, provider_id FROM staff WHERE provider_id = ?", s.ID, providerID).Error; err != nil {
		t.Fatalf("create staff services: %v", err)
	}
	return s
}

// CreateSchedule inserts a weekly availability window ("HH:MM" times) for the
// first person of a business.
func CreateSchedule(t *testing.T, db *gorm.DB, providerID string, dayOfWeek int, start, end string) *models.AvailabilitySchedule {
	t.Helper()
	s := &models.AvailabilitySchedule{
		ProviderID:  providerID,
		StaffID:     FirstStaff(t, db, providerID).ID,
		DayOfWeek:   dayOfWeek,
		StartTime:   start,
		EndTime:     end,
		IsAvailable: true,
	}
	if err := db.Omit(clause.Associations).Create(s).Error; err != nil {
		t.Fatalf("create schedule: %v", err)
	}
	return s
}

// MustClock parses an "HH:MM" clock string into the time.Time form the
// booking model stores in its start_time/end_time columns.
func MustClock(t *testing.T, hhmm string) time.Time {
	t.Helper()
	v, err := models.ParseClock(hhmm)
	if err != nil {
		t.Fatalf("parse clock %q: %v", hhmm, err)
	}
	return v
}

// MustDate parses a "YYYY-MM-DD" date.
func MustDate(t *testing.T, ymd string) time.Time {
	t.Helper()
	v, err := time.Parse("2006-01-02", ymd)
	if err != nil {
		t.Fatalf("parse date %q: %v", ymd, err)
	}
	return v
}

// CreateBooking inserts a booking for userID at providerID on date
// ("YYYY-MM-DD") from start to end ("HH:MM", provider's wall clock) with the
// given status, with the first person. serviceID may be nil.
func CreateBooking(t *testing.T, db *gorm.DB, userID uint, providerID string, serviceID *string, date, start, end, status string) *models.Booking {
	t.Helper()
	var p models.ServiceProvider
	if err := db.First(&p, "id = ?", providerID).Error; err != nil {
		t.Fatalf("load provider: %v", err)
	}
	day, from, to := MustDate(t, date), MustClock(t, start), MustClock(t, end)
	b := &models.Booking{
		UserID:        &userID,
		ProviderID:    providerID,
		StaffID:       FirstStaff(t, db, providerID).ID,
		ServiceID:     serviceID,
		CustomerName:  fmt.Sprintf("Customer %d", nextSeq()),
		BookingDate:   day,
		StartTime:     from,
		EndTime:       to,
		StartsAt:      localtime.Instant(day, from, p.Timezone),
		EndsAt:        localtime.Instant(day, to, p.Timezone),
		Status:        status,
		PaymentStatus: models.BookingPaymentNotRequired,

		CancellationCutoffHours: p.CancellationCutoffHours,
	}
	b.BlockedUntil = b.EndsAt.Add(time.Duration(p.BufferMinutes) * time.Minute)
	if status == models.BookingStatusPending {
		b.PaymentStatus = models.BookingPaymentUnpaid
		b.ExpiresAt = new(time.Now().Add(30 * time.Minute))
	}
	if err := db.Omit(clause.Associations).Create(b).Error; err != nil {
		t.Fatalf("create booking: %v", err)
	}
	return b
}
