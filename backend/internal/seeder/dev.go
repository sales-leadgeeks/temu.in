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
	name, description string
	minutes           int
	price             int64
}

type devProvider struct {
	email, owner, business, slug, category, description, address, city, phone, timezone string
	services                                                                            []devService
	// staff are the people of a business; the first one takes the bookings
	// below. Empty means one person without a name.
	staff []string
}

var devProviders = []devProvider{
	{"sari@temu.test", "Sari Wulandari", "Salon Melati", "salon-melati", "kecantikan", "Potong, warnai, dan perawatan rambut di Kebayoran Baru.", "Jl. Melawai Raya No. 21, Kebayoran Baru", "Jakarta Selatan", "021 5550 1001", localtime.Jakarta, []devService{
		{"Potong rambut", "Konsultasi, cuci, potong, dan blow.", 45, 120000},
		{"Creambath", "Creambath dengan pijat kepala.", 60, 150000},
		{"Warna rambut", "Pewarnaan penuh, termasuk perawatan.", 120, 650000},
	}, []string{"Sari", "Mega", "Tono"}},
	{"andi@temu.test", "dr. Andi Pratama", "Klinik Gigi Pratama", "klinik-gigi-pratama", "kesehatan", "Klinik gigi keluarga di pusat Makassar.", "Jl. Penghibur No. 8", "Makassar", "0411 5550 102", localtime.Makassar, []devService{
		{"Konsultasi gigi", "Pemeriksaan dan rencana perawatan.", 30, 0},
		{"Scaling", "Pembersihan karang gigi.", 45, 350000},
	}, nil},
	{"rina@temu.test", "Rina Kaisiepo", "Studio Foto Cenderawasih", "studio-foto-cenderawasih", "studio", "Studio foto untuk keluarga, wisuda, dan produk.", "Jl. Koti No. 3", "Jayapura", "0967 5550 103", localtime.Jayapura, []devService{
		{"Foto keluarga", "Satu jam sesi dengan 10 foto edit.", 60, 750000},
		{"Foto produk", "Hingga 15 produk dengan latar polos.", 90, 900000},
	}, nil},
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
		// Somebody for the administrator to decide about.
		applicant, created, err := devUser(tx, "hendra@temu.test", "Hendra Gunawan", models.RoleUser, string(hash))
		if err != nil || !created {
			return err
		}
		p := &models.ServiceProvider{UserID: applicant.ID, CategoryID: 1, Slug: "barbershop-gunawan", BusinessName: "Barbershop Gunawan",
			Description: "Barbershop baru di Bandung.", Address: "Jl. Braga No. 40", City: "Bandung", Phone: "022 5550 104", IsActive: true, Status: models.ProviderPending, Timezone: localtime.Jakarta,
			MinNoticeMinutes: models.DefaultMinNoticeMinutes, MaxAdvanceDays: models.DefaultMaxAdvanceDays, CancellationCutoffHours: models.DefaultCancellationCutoffHours}
		if err := tx.Omit(clause.Associations).Create(p).Error; err != nil {
			return err
		}
		return tx.Omit(clause.Associations).Create(&models.Staff{ProviderID: p.ID, IsActive: true}).Error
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
	var category models.Category
	if err := tx.First(&category, "slug = ?", p.category).Error; err != nil {
		return err
	}
	provider := &models.ServiceProvider{UserID: owner.ID, CategoryID: category.ID, Slug: p.slug, BusinessName: p.business,
		Description: p.description, Address: p.address, City: p.city, Phone: p.phone, IsActive: true, Status: models.ProviderApproved, ReviewedAt: &now, Timezone: p.timezone,
		MinNoticeMinutes: models.DefaultMinNoticeMinutes, MaxAdvanceDays: models.DefaultMaxAdvanceDays, CancellationCutoffHours: models.DefaultCancellationCutoffHours}
	if err := tx.Create(provider).Error; err != nil {
		return err
	}
	services := make([]*models.Service, 0, len(p.services))
	for _, s := range p.services {
		service := &models.Service{ProviderID: provider.ID, Name: s.name, Description: s.description,
			Duration: s.minutes, Price: s.price, IsActive: true}
		if err := tx.Create(service).Error; err != nil {
			return err
		}
		services = append(services, service)
	}
	names := p.staff
	if len(names) == 0 {
		names = []string{""}
	}
	var first *models.Staff
	for i, name := range names {
		person := &models.Staff{ProviderID: provider.ID, Name: name, IsActive: true, SortOrder: i}
		if err := tx.Create(person).Error; err != nil {
			return err
		}
		if first == nil {
			first = person
		}
		for n, service := range services {
			// The last person of a team is new and does not do everything yet.
			if len(names) > 1 && i == len(names)-1 && n == len(services)-1 {
				continue
			}
			if err := tx.Create(&models.StaffService{StaffID: person.ID, ServiceID: service.ID, ProviderID: provider.ID}).Error; err != nil {
				return err
			}
		}
		// The others start a little later and work fewer days.
		for day := 1; day <= 6-i; day++ {
			if err := tx.Create(&models.AvailabilitySchedule{ProviderID: provider.ID, StaffID: person.ID, DayOfWeek: day, StartTime: fmt.Sprintf("%02d:00", 9+i), EndTime: "17:00", IsAvailable: true}).Error; err != nil {
				return err
			}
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
		booking := &models.Booking{UserID: &customer.ID, ProviderID: provider.ID, StaffID: first.ID, ServiceID: &service.ID, CustomerName: customer.Name,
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
	return tx.Exec(`UPDATE service_providers p SET (rating_count, rating_avg) =
		(SELECT COUNT(*), COALESCE(AVG(rating), 0) FROM reviews WHERE provider_id = p.id) WHERE id = ?`, provider.ID).Error
}
