package seeder

import (
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/logging"
	"temu.in/backend/internal/models"
)

// DevPassword is the password of every development account.
const DevPassword = "kata-sandi-lokal"

// ErrNotDevelopment is returned when the development seed is asked to run
// outside a development environment.
var ErrNotDevelopment = errors.New("the development seed only runs with APP_ENV=development, dev, local or test")

type devService struct {
	name, description, category string
	minutes                     int
	price                       int64
}

type devProvider struct {
	email, owner, business, kind, description, address, timezone string
	services                                                     []devService
}

var devProviders = []devProvider{
	{"sari@temu.test", "Sari Wulandari", "Salon Melati", "salon", "Potong, warnai, dan perawatan rambut di Kebayoran Baru.", "Jl. Melawai Raya No. 21, Jakarta Selatan", localtime.Jakarta, []devService{
		{"Potong rambut", "Konsultasi, cuci, potong, dan blow.", "Rambut", 45, 120000},
		{"Creambath", "Creambath dengan pijat kepala.", "Rambut", 60, 150000},
		{"Warna rambut", "Pewarnaan penuh, termasuk perawatan.", "Rambut", 120, 650000},
	}},
	{"andi@temu.test", "dr. Andi Pratama", "Klinik Gigi Pratama", "doctor", "Klinik gigi keluarga di pusat Makassar.", "Jl. Penghibur No. 8, Makassar", localtime.Makassar, []devService{
		{"Konsultasi gigi", "Pemeriksaan dan rencana perawatan.", "Kesehatan", 30, 0},
		{"Scaling", "Pembersihan karang gigi.", "Kesehatan", 45, 350000},
	}},
	{"rina@temu.test", "Rina Kaisiepo", "Studio Foto Cenderawasih", "studio", "Studio foto untuk keluarga, wisuda, dan produk.", "Jl. Koti No. 3, Jayapura", localtime.Jayapura, []devService{
		{"Foto keluarga", "Satu jam sesi dengan 10 foto edit.", "Fotografi", 60, 750000},
		{"Foto produk", "Hingga 15 produk dengan latar polos.", "Fotografi", 90, 900000},
	}},
}

var devCustomers = []struct{ email, name string }{
	{"budi@temu.test", "Budi Santoso"},
	{"dewi@temu.test", "Dewi Lestari"},
}

// SeedDevelopment creates a usable data set: an admin, customers, and
// providers with services, schedules, bookings and reviews. Existing accounts
// are left alone, so it can run on every start.
func SeedDevelopment(db *gorm.DB, appEnv string, now time.Time) error {
	if !logging.IsDevEnv(appEnv) {
		return ErrNotDevelopment
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(DevPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash development password: %w", err)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if _, _, err := devUser(tx, "admin@temu.test", "Admin Temu.in", "admin", string(hash)); err != nil {
			return err
		}
		customers := make([]*models.User, 0, len(devCustomers))
		for _, c := range devCustomers {
			u, _, err := devUser(tx, c.email, c.name, "user", string(hash))
			if err != nil {
				return err
			}
			customers = append(customers, u)
		}
		for i, p := range devProviders {
			owner, created, err := devUser(tx, p.email, p.owner, "user", string(hash))
			if err != nil {
				return err
			}
			if !created {
				continue
			}
			if err := seedProvider(tx, p, owner, customers, now.AddDate(0, 0, i)); err != nil {
				return fmt.Errorf("seed provider %s: %w", p.business, err)
			}
		}
		return nil
	})
}

func devUser(tx *gorm.DB, email, name, role, hash string) (*models.User, bool, error) {
	var u models.User
	err := tx.Where("email = ?", email).First(&u).Error
	if err == nil {
		return &u, false, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}
	u = models.User{Email: email, Name: name, Role: role, Password: hash, IsVerified: true}
	return &u, true, tx.Create(&u).Error
}

func seedProvider(tx *gorm.DB, p devProvider, owner *models.User, customers []*models.User, now time.Time) error {
	// Session makes tx reusable; without it GORM would carry one insert's state
	// into the next.
	tx = tx.Omit(clause.Associations).Session(&gorm.Session{})
	provider := &models.ServiceProvider{UserID: owner.ID, BusinessName: p.business, BusinessType: p.kind,
		Description: p.description, Address: p.address, PricingInfo: "{}", IsActive: true, Timezone: p.timezone,
		MinNoticeMinutes: models.DefaultMinNoticeMinutes, MaxAdvanceDays: models.DefaultMaxAdvanceDays, CancellationCutoffHours: models.DefaultCancellationCutoffHours}
	if err := tx.Create(provider).Error; err != nil {
		return err
	}
	services := make([]*models.Service, 0, len(p.services))
	for _, s := range p.services {
		service := &models.Service{ProviderID: provider.ID, Name: s.name, Description: s.description, Category: s.category,
			Duration: s.minutes, Price: s.price, IsActive: true}
		if err := tx.Create(service).Error; err != nil {
			return err
		}
		services = append(services, service)
	}
	for day := 1; day <= 6; day++ {
		if err := tx.Create(&models.AvailabilitySchedule{ProviderID: provider.ID, DayOfWeek: day, StartTime: "09:00", EndTime: "17:00", IsAvailable: true}).Error; err != nil {
			return err
		}
	}

	today := localtime.Date(now, p.timezone)
	for _, b := range []struct {
		days, hour, service, customer, rating int
		status, comment                       string
	}{
		{-14, 10, 0, 0, 5, models.BookingStatusCompleted, "Pelayanan ramah dan tepat waktu."},
		{-7, 13, 1, 1, 4, models.BookingStatusCompleted, "Hasilnya bagus, tempatnya mudah ditemukan."},
		{2, 10, 0, 0, 0, models.BookingStatusConfirmed, ""},
		{3, 14, 1, 1, 0, models.BookingStatusConfirmed, ""},
	} {
		date := today.AddDate(0, 0, b.days)
		if date.Weekday() == time.Sunday {
			date = date.AddDate(0, 0, 1)
		}
		service, customer := services[b.service], customers[b.customer]
		start := time.Date(0, 1, 1, b.hour, 0, 0, 0, time.UTC)
		end := start.Add(time.Duration(service.Duration) * time.Minute)
		booking := &models.Booking{UserID: &customer.ID, ProviderID: provider.ID, ServiceID: &service.ID, CustomerName: customer.Name,
			ServiceName: service.Name, Price: service.Price, CancellationCutoffHours: 24,
			BookingDate: date, StartTime: start, EndTime: end, StartsAt: localtime.Instant(date, start, p.timezone),
			EndsAt: localtime.Instant(date, end, p.timezone), BlockedUntil: localtime.Instant(date, end, p.timezone),
			Status: b.status, PaymentStatus: models.BookingPaymentNotRequired}
		if b.status == models.BookingStatusCompleted {
			booking.CompletedAt = &booking.EndsAt
		}
		if service.Price > 0 {
			booking.PaymentStatus = models.BookingPaymentPaid
		}
		if err := tx.Create(booking).Error; err != nil {
			return err
		}
		if service.Price > 0 {
			payment := &models.Payment{UserID: &customer.ID, BookingID: &booking.ID, Provider: "seed", OrderID: fmt.Sprintf("seed_%d", booking.ID),
				Amount: service.Price, ReceivedAmount: service.Price, Currency: "IDR", PaymentType: "bank_transfer", Status: models.PaymentStatusSucceeded, PaidAt: &booking.CreatedAt}
			if err := tx.Create(payment).Error; err != nil {
				return err
			}
			if err := tx.Model(booking).Update("payment_id", payment.ID).Error; err != nil {
				return err
			}
		}
		if b.rating > 0 {
			if err := tx.Create(&models.Review{BookingID: booking.ID, ProviderID: provider.ID, UserID: customer.ID, Rating: b.rating, Comment: b.comment}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
