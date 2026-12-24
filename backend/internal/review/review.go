// Package review lets customers judge completed appointments, providers answer
// and administrators take unacceptable reviews down.
package review

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

var (
	ErrNotFound        = apierr.New(http.StatusNotFound, "review_not_found", "review not found")
	ErrBookingNotFound = apierr.New(http.StatusNotFound, "booking_not_found", "booking not found")
	ErrNotCompleted    = apierr.New(http.StatusConflict, "booking_not_completed", "only a completed booking can be reviewed")
	ErrReviewExists    = apierr.New(http.StatusConflict, "review_exists", "this booking already has a review")
	ErrReasonRequired  = apierr.New(http.StatusBadRequest, "reason_required", "say why the review is hidden")
)

type Service struct {
	db     *gorm.DB
	outbox *notification.Outbox
}

func NewService(db *gorm.DB, outbox *notification.Outbox) *Service {
	return &Service{db: db, outbox: outbox}
}

// updateRating recomputes a provider's rating from its published reviews. The
// provider row is locked first, so two reviews at once cannot both read the
// old set.
func updateRating(tx *gorm.DB, providerID string) error {
	if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id").First(&models.ServiceProvider{}, "id = ?", providerID).Error; err != nil {
		return fmt.Errorf("lock provider: %w", err)
	}
	return tx.Exec(`UPDATE service_providers p SET rating_count = s.n, rating_avg = s.average
		FROM (SELECT COUNT(*) AS n, COALESCE(AVG(rating), 0) AS average FROM reviews WHERE provider_id = @id AND status = 'published' AND deleted_at IS NULL) s
		WHERE p.id = @id`, map[string]any{"id": providerID}).Error
}

// Create adds the customer's review of one completed booking.
func (s *Service) Create(ctx context.Context, userID, bookingID uint, rating int, comment string) (*models.Review, error) {
	var out *models.Review
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var b models.Booking
		err := tx.First(&b, "id = ? AND user_id = ?", bookingID, userID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrBookingNotFound
		}
		if err != nil {
			return fmt.Errorf("load booking: %w", err)
		}
		if b.Status != models.BookingStatusCompleted {
			return ErrNotCompleted
		}
		out = &models.Review{BookingID: b.ID, ProviderID: b.ProviderID, UserID: userID, Rating: rating, Comment: comment, Status: models.ReviewPublished}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Omit(clause.Associations).Create(out)
		if res.Error != nil {
			return fmt.Errorf("save review: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrReviewExists
		}
		if err := updateRating(tx, b.ProviderID); err != nil {
			return err
		}
		if err := s.outbox.ReviewReceived(tx, out); err != nil {
			return err
		}
		return tx.Preload("User").First(out, "id = ?", out.ID).Error
	})
	return out, err
}

// Get loads a review whatever its status.
func (s *Service) Get(ctx context.Context, id string) (*models.Review, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	var r models.Review
	err := s.db.WithContext(ctx).Preload("User").Preload("Provider", models.WithDeleted).First(&r, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &r, err
}

// Reply sets or replaces the provider's answer. An empty reply removes it.
func (s *Service) Reply(ctx context.Context, id, reply string) (*models.Review, error) {
	r, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"reply": reply, "replied_at": nil}
		if reply != "" {
			updates["replied_at"] = time.Now()
		}
		if err := tx.Model(&models.Review{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return fmt.Errorf("save reply: %w", err)
		}
		if reply == "" {
			return nil
		}
		r.Reply = reply
		return s.outbox.ReviewReplied(tx, r)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Moderate hides or republishes a review on behalf of an administrator.
func (s *Service) Moderate(ctx context.Context, actorID uint, id string, hide bool, reason string) (*models.Review, error) {
	reason = strings.TrimSpace(reason)
	if hide && reason == "" {
		return nil, ErrReasonRequired
	}
	r, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	status, action := models.ReviewPublished, "review.publish"
	if hide {
		status, action = models.ReviewHidden, "review.hide"
	} else {
		reason = ""
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Review{}).Where("id = ?", id).Updates(map[string]any{"status": status, "hidden_reason": reason}).Error; err != nil {
			return fmt.Errorf("moderate review: %w", err)
		}
		if err := updateRating(tx, r.ProviderID); err != nil {
			return err
		}
		return audit.Record(tx, actorID, action, "review:"+id, reason)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Filter selects reviews. Zero values match everything.
type Filter struct {
	ProviderID  string
	Status      string
	Rating      int
	Page, Limit int
}

func (s *Service) List(ctx context.Context, f Filter) ([]models.Review, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Review{})
	if f.ProviderID != "" {
		q = q.Where("provider_id = ?", f.ProviderID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Rating > 0 {
		q = q.Where("rating = ?", f.Rating)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count reviews: %w", err)
	}
	var out []models.Review
	err := q.Preload("User").Preload("Provider", models.WithDeleted).Order("created_at DESC, id").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&out).Error
	return out, total, err
}

// Distribution counts a provider's published reviews per star, one to five.
func (s *Service) Distribution(ctx context.Context, providerID string) ([5]int64, error) {
	var rows []struct {
		Rating int
		N      int64
	}
	var out [5]int64
	err := s.db.WithContext(ctx).Model(&models.Review{}).Select("rating, COUNT(*) AS n").
		Where("provider_id = ? AND status = ?", providerID, models.ReviewPublished).Group("rating").Scan(&rows).Error
	for _, r := range rows {
		if r.Rating >= 1 && r.Rating <= 5 {
			out[r.Rating-1] = r.N
		}
	}
	return out, err
}
