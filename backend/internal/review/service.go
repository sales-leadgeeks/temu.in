package review

import (
	"net/http"
	"time"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/models"
)

var (
	ErrBookingNotFound = apierr.New(http.StatusNotFound, "booking_not_found", "booking not found")
	ErrNotCompleted    = apierr.New(http.StatusConflict, "booking_not_completed", "only a completed booking can be reviewed")
	ErrReviewExists    = apierr.New(http.StatusConflict, "review_exists", "this booking already has a review")
)

type Service struct {
	repo        *Repository
	bookingRepo *booking.Repository
}

func NewService(repo *Repository, bookingRepo *booking.Repository) *Service {
	return &Service{
		repo:        repo,
		bookingRepo: bookingRepo,
	}
}

type CreateReviewRequest struct {
	Rating  int    `json:"rating" binding:"required,min=1,max=5"`
	Comment string `json:"comment"`
}

func (s *Service) CreateReview(userID uint, bookingID uint, req CreateReviewRequest) (*models.Review, error) {
	// 1. Get booking and validate ownership
	b, err := s.bookingRepo.FindByIDForUser(bookingID, userID)
	if err != nil {
		return nil, ErrBookingNotFound
	}

	// 2. Validate booking status
	if b.Status != "completed" {
		return nil, ErrNotCompleted
	}

	// 3. Check if review already exists
	existing, err := s.repo.FindByBookingID(bookingID)
	if err == nil && existing != nil {
		return nil, ErrReviewExists
	}

	// 4. Create review
	review := &models.Review{
		BookingID:  bookingID,
		ProviderID: b.ProviderID,
		UserID:     userID,
		Rating:     req.Rating,
		Comment:    req.Comment,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	if err := s.repo.Create(review); err != nil {
		return nil, err
	}

	return review, nil
}

func (s *Service) ListProviderReviews(providerID string, limit, offset int) ([]models.Review, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	return s.repo.ListByProvider(providerID, limit, offset)
}

func (s *Service) ListUserReviews(userID uint, limit, offset int) ([]models.Review, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	return s.repo.ListByUser(userID, limit, offset)
}

func (s *Service) GetProviderStats(providerID string) (*ProviderReviewStats, error) {
	return s.repo.GetProviderStats(providerID)
}
