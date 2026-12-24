package service

import (
	"errors"
	"fmt"
	"net/http"

	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

// ErrNotFound also answers for a service of another provider.
var ErrNotFound = apierr.New(http.StatusNotFound, "service_not_found", "service not found")

func notFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return fmt.Errorf("load service: %w", err)
}

type Service interface {
	CreateService(providerID string, req *CreateServiceRequest) (*models.Service, error)
	GetService(id string) (*models.Service, error)
	GetServicesByProvider(providerID string, activeOnly bool) ([]models.Service, error)
	UpdateService(id string, providerID string, req *UpdateServiceRequest) (*models.Service, error)
	DeleteService(id string, providerID string) error
	SearchServices(filter ServiceFilter) ([]models.Service, error)
}

type CreateServiceRequest struct {
	Name        string `json:"name" binding:"required"`
	Description string `json:"description"`
	Duration    int    `json:"duration" binding:"required,min=1"`
	Price       *int64 `json:"price" binding:"required,min=0,max=99999999"` // whole rupiah; 0 is a free service
}

type UpdateServiceRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Duration    *int    `json:"duration" binding:"omitempty,min=1"`
	Price       *int64  `json:"price" binding:"omitempty,min=0,max=99999999"`
	IsActive    *bool   `json:"is_active"`
}

type service struct {
	repo Repository
}

func NewService(repo Repository) Service {
	return &service{repo: repo}
}

func (s *service) CreateService(providerID string, req *CreateServiceRequest) (*models.Service, error) {
	service := &models.Service{
		ProviderID:  providerID,
		Name:        req.Name,
		Description: req.Description,
		Duration:    req.Duration,
		Price:       *req.Price,
		IsActive:    true,
	}

	err := s.repo.Create(service)
	if err != nil {
		return nil, fmt.Errorf("failed to create service: %w", err)
	}

	return service, nil
}

func (s *service) GetService(id string) (*models.Service, error) {
	service, err := s.repo.FindByID(id)
	if err != nil {
		return nil, notFound(err)
	}
	return service, nil
}

func (s *service) GetServicesByProvider(providerID string, activeOnly bool) ([]models.Service, error) {
	return s.repo.ListByProvider(providerID, activeOnly)
}

func (s *service) UpdateService(id string, providerID string, req *UpdateServiceRequest) (*models.Service, error) {
	service, err := s.repo.FindByID(id)
	if err != nil {
		return nil, notFound(err)
	}

	// Check ownership
	if service.ProviderID != providerID {
		return nil, ErrNotFound
	}

	// Update fields if provided
	if req.Name != nil {
		service.Name = *req.Name
	}
	if req.Description != nil {
		service.Description = *req.Description
	}
	if req.Duration != nil {
		service.Duration = *req.Duration
	}
	if req.Price != nil {
		service.Price = *req.Price
	}
	if req.IsActive != nil {
		service.IsActive = *req.IsActive
	}

	err = s.repo.Update(service)
	if err != nil {
		return nil, fmt.Errorf("failed to update service: %w", err)
	}

	return service, nil
}

func (s *service) DeleteService(id string, providerID string) error {
	service, err := s.repo.FindByID(id)
	if err != nil {
		return notFound(err)
	}

	// Check ownership
	if service.ProviderID != providerID {
		return ErrNotFound
	}

	return s.repo.Delete(id)
}

func (s *service) SearchServices(filter ServiceFilter) ([]models.Service, error) {
	return s.repo.Search(filter)
}
