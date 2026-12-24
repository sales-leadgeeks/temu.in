package seeder

import (
	"errors"
	"fmt"
	"net/mail"
	"os"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
)

// SeedAdmin creates the first administrator from ADMIN_EMAIL and
// ADMIN_PASSWORD when ADMIN_SEED=true. An existing account is left alone.
func SeedAdmin(db *gorm.DB) error {
	if os.Getenv("ADMIN_SEED") != "true" {
		return nil
	}
	email, password := models.NormalizeEmail(os.Getenv("ADMIN_EMAIL")), os.Getenv("ADMIN_PASSWORD")
	if _, err := mail.ParseAddress(email); err != nil {
		return errors.New("ADMIN_SEED=true needs a valid ADMIN_EMAIL")
	}
	var count int64
	if err := db.Model(&models.User{}).Where("email = ?", email).Count(&count).Error; err != nil || count > 0 {
		return err
	}
	if err := auth.CheckPassword(password, email); err != nil {
		return fmt.Errorf("ADMIN_PASSWORD: %w", err)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	// Several replicas may start at once.
	return db.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.User{Email: email, Password: hash, Name: "Admin", Role: models.RoleAdmin, IsVerified: true}).Error
}
