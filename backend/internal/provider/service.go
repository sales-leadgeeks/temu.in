package provider

import (
	"errors"
	"fmt"
	"net/http"

	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// ErrAlreadyProvider: an account can own one provider profile.
var ErrAlreadyProvider = apierr.New(http.StatusConflict, "already_provider", "this account already has a provider profile")

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return auth.ErrProviderNotFound
	}
	return fmt.Errorf("load provider: %w", err)
}

type Service interface {
	CreateProvider(userID uint, req *CreateProviderRequest) (*models.ServiceProvider, error)
	GetProvider(id string) (*models.ServiceProvider, error)
	GetProviderByUserID(userID uint) (*models.ServiceProvider, error)
	UpdateProvider(id string, userID uint, isAdmin bool, req *UpdateProviderRequest) (*models.ServiceProvider, error)
	DeleteProvider(id string, userID uint, isAdmin bool) error
	ListProviders(filters ProviderFilters) ([]models.ServiceProvider, int64, error)
}

type CreateProviderRequest struct {
	BusinessName string   `json:"business_name" binding:"required"`
	BusinessType string   `json:"business_type" binding:"required,oneof=doctor salon consultant studio"`
	Description  string   `json:"description"`
	Address      string   `json:"address" binding:"required"`
	Latitude     *float64 `json:"latitude"`
	Longitude    *float64 `json:"longitude"`
	PricingInfo  string   `json:"pricing_info"`
}

type UpdateProviderRequest struct {
	BusinessName *string  `json:"business_name"`
	BusinessType *string  `json:"business_type" binding:"omitempty,oneof=doctor salon consultant studio"`
	Description  *string  `json:"description"`
	Address      *string  `json:"address"`
	Latitude     *float64 `json:"latitude"`
	Longitude    *float64 `json:"longitude"`
	PricingInfo  *string  `json:"pricing_info"`
	IsActive     *bool    `json:"is_active"`
}

type service struct {
	repo Repository
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) CreateProvider(userID uint, req *CreateProviderRequest) (*models.ServiceProvider, error) {
	// Check if user already has a provider profile
	existing, err := s.repo.FindByUserID(userID)
	if err == nil && existing != nil {
		return nil, ErrAlreadyProvider
	}

	provider := &models.ServiceProvider{
		UserID:       userID,
		BusinessName: req.BusinessName,
		BusinessType: req.BusinessType,
		Description:  req.Description,
		Address:      req.Address,
		Latitude:     req.Latitude,
		Longitude:    req.Longitude,
		PricingInfo:  req.PricingInfo,
		IsActive:     true,
		Timezone:     localtime.Jakarta, MinNoticeMinutes: models.DefaultMinNoticeMinutes,
		MaxAdvanceDays: models.DefaultMaxAdvanceDays, CancellationCutoffHours: models.DefaultCancellationCutoffHours,
	}

	err = s.repo.Create(provider)
	if err != nil {
		return nil, fmt.Errorf("failed to create provider: %w", err)
	}

	return provider, nil
}

func (s *service) GetProvider(id string) (*models.ServiceProvider, error) {
	provider, err := s.repo.FindByID(id)
	if err != nil {
		return nil, notFound(err)
	}
	return provider, nil
}

func (s *service) GetProviderByUserID(userID uint) (*models.ServiceProvider, error) {
	provider, err := s.repo.FindByUserID(userID)
	if err != nil {
		return nil, notFound(err)
	}
	return provider, nil
}

func (s *service) UpdateProvider(id string, userID uint, isAdmin bool, req *UpdateProviderRequest) (*models.ServiceProvider, error) {
	provider, err := s.repo.FindByID(id)
	if err != nil {
		return nil, notFound(err)
	}

	// Check ownership
	if !isAdmin && provider.UserID != userID {
		return nil, apierr.Forbidden
	}

	if req.BusinessName != nil {
		provider.BusinessName = *req.BusinessName
	}
	if req.BusinessType != nil {
		provider.BusinessType = *req.BusinessType
	}
	if req.Description != nil {
		provider.Description = *req.Description
	}
	if req.Address != nil {
		provider.Address = *req.Address
	}
	if req.Latitude != nil {
		provider.Latitude = req.Latitude
	}
	if req.Longitude != nil {
		provider.Longitude = req.Longitude
	}
	if req.PricingInfo != nil {
		provider.PricingInfo = *req.PricingInfo
	}
	if req.IsActive != nil {
		provider.IsActive = *req.IsActive
	}

	err = s.repo.Update(provider)
	if err != nil {
		return nil, fmt.Errorf("failed to update provider: %w", err)
	}

	return provider, nil
}

func (s *service) DeleteProvider(id string, userID uint, isAdmin bool) error {
	provider, err := s.repo.FindByID(id)
	if err != nil {
		return notFound(err)
	}

	// Check ownership
	if !isAdmin && provider.UserID != userID {
		return apierr.Forbidden
	}

	return s.repo.Delete(id)
}

func (s *service) ListProviders(filters ProviderFilters) ([]models.ServiceProvider, int64, error) {
	return s.repo.List(filters)
}
