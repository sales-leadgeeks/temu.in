package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/imaging"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/storage"
)

var (
	ErrPhotoType       = apierr.New(http.StatusBadRequest, "unsupported_image", "upload a JPEG, PNG or WebP image")
	ErrPhotoTooBig     = apierr.New(http.StatusBadRequest, "image_too_large", "the image has too many pixels")
	ErrPhotoTooSmall   = apierr.New(http.StatusBadRequest, "image_too_small", "the image must be at least 200 pixels on each side")
	ErrTooManyPhotos   = apierr.New(http.StatusConflict, "too_many_photos", "a provider can have at most 12 photos")
	ErrPhotoNotFound   = apierr.New(http.StatusNotFound, "photo_not_found", "photo not found")
	ErrPhotoOrder      = apierr.New(http.StatusBadRequest, "invalid_photo_order", "list every photo of the provider exactly once")
	ErrBusy            = apierr.New(http.StatusServiceUnavailable, "busy", "too many files are being processed, please try again in a moment")
	ErrStorageDisabled = apierr.New(http.StatusServiceUnavailable, "storage_unavailable", "photos cannot be stored right now, please try again later")
)

const maxPhotos = 12

// PhotoSizes are the squares, in pixels, every photo is fitted into, smallest
// first.
var PhotoSizes = []int{320, 960, 1600}

// PhotoKey is where one size of a photo is stored.
func PhotoKey(id string, size int) string {
	return "photos/" + id + "/" + strconv.Itoa(size) + ".jpg"
}

// Photos stores and serves the pictures of providers.
type Photos struct {
	db    *gorm.DB
	store storage.Store
	// decoding lets one picture at a time use a lot of memory; uploads bounds
	// how many are received and waiting.
	decoding, uploads chan struct{}
}

func NewPhotos(db *gorm.DB, store storage.Store) *Photos {
	return &Photos{db: db, store: store, decoding: make(chan struct{}, 1), uploads: make(chan struct{}, 8)}
}

// Reserve takes a place for one upload. Call it before reading the file and
// release it afterwards; ok is false when too many are under way.
func (p *Photos) Reserve() (release func(), ok bool) {
	select {
	case p.uploads <- struct{}{}:
		return func() { <-p.uploads }, true
	default:
		return nil, false
	}
}

func (p *Photos) process(ctx context.Context, data []byte) ([]imaging.Rendition, error) {
	select {
	case p.decoding <- struct{}{}:
		defer func() { <-p.decoding }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	sizes, err := imaging.Process(data, PhotoSizes...)
	switch {
	case errors.Is(err, imaging.ErrUnsupported):
		return nil, ErrPhotoType
	case errors.Is(err, imaging.ErrTooLarge):
		return nil, ErrPhotoTooBig
	case errors.Is(err, imaging.ErrTooSmall):
		return nil, ErrPhotoTooSmall
	}
	return sizes, err
}

// Add stores a new photo after the existing ones.
func (p *Photos) Add(ctx context.Context, providerID string, data []byte) (*models.ProviderPhoto, error) {
	sizes, err := p.process(ctx, data)
	if err != nil {
		return nil, err
	}
	largest := sizes[len(sizes)-1]
	photo := &models.ProviderPhoto{ID: uuid.NewString(), ProviderID: providerID, Width: largest.Width, Height: largest.Height}
	for i, size := range sizes {
		if err := p.store.Put(ctx, PhotoKey(photo.ID, PhotoSizes[i]), "image/jpeg", size.Data); err != nil {
			slog.ErrorContext(ctx, "store photo failed", "error", err)
			p.removeFiles(ctx, photo.ID)
			return nil, ErrStorageDisabled
		}
	}
	err = p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialises uploads, so the limit and the order hold.
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id").First(&models.ServiceProvider{}, "id = ?", providerID).Error; err != nil {
			return err
		}
		var existing struct{ N, Last int }
		if err := tx.Model(&models.ProviderPhoto{}).Select("COUNT(*) AS n, COALESCE(MAX(sort_order), 0) AS last").Where("provider_id = ?", providerID).Scan(&existing).Error; err != nil {
			return err
		}
		if existing.N >= maxPhotos {
			return ErrTooManyPhotos
		}
		photo.SortOrder = existing.Last + 1
		return tx.Create(photo).Error
	})
	if err != nil {
		p.removeFiles(ctx, photo.ID)
		return nil, err
	}
	return photo, nil
}

func (p *Photos) removeFiles(ctx context.Context, id string) {
	ctx = context.WithoutCancel(ctx)
	for _, width := range PhotoSizes {
		if err := p.store.Delete(ctx, PhotoKey(id, width)); err != nil {
			slog.ErrorContext(ctx, "delete photo file failed", "key", PhotoKey(id, width), "error", err)
		}
	}
}

func (p *Photos) Delete(ctx context.Context, providerID, photoID string) error {
	if !ids.Valid(photoID) {
		return ErrPhotoNotFound
	}
	res := p.db.WithContext(ctx).Delete(&models.ProviderPhoto{}, "id = ? AND provider_id = ?", photoID, providerID)
	if res.Error != nil {
		return fmt.Errorf("delete photo: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrPhotoNotFound
	}
	p.removeFiles(ctx, photoID)
	return nil
}

// DeleteAll removes every photo of a provider.
func (p *Photos) DeleteAll(ctx context.Context, providerID string) error {
	var photos []models.ProviderPhoto
	if err := p.db.WithContext(ctx).Clauses(clause.Returning{}).Where("provider_id = ?", providerID).Delete(&photos).Error; err != nil {
		return fmt.Errorf("delete photos: %w", err)
	}
	for _, photo := range photos {
		p.removeFiles(ctx, photo.ID)
	}
	return nil
}

// Reorder puts the photos in the given order. The first one is the cover.
func (p *Photos) Reorder(ctx context.Context, providerID string, ids []string) error {
	return p.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var photos []models.ProviderPhoto
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Find(&photos, "provider_id = ?", providerID).Error; err != nil {
			return err
		}
		known := make(map[string]bool, len(photos))
		for _, photo := range photos {
			known[photo.ID] = true
		}
		if len(ids) != len(photos) {
			return ErrPhotoOrder
		}
		for i, id := range ids {
			if !known[id] {
				return ErrPhotoOrder
			}
			delete(known, id)
			if err := tx.Model(&models.ProviderPhoto{}).Where("id = ?", id).Update("sort_order", i+1).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// Open returns one stored size of a photo.
func (p *Photos) Open(ctx context.Context, id string, width int) (io.ReadCloser, int64, error) {
	if !ids.Valid(id) {
		return nil, 0, ErrPhotoNotFound
	}
	body, size, err := p.store.Get(ctx, PhotoKey(id, width))
	if errors.Is(err, storage.ErrNotFound) {
		return nil, 0, ErrPhotoNotFound
	}
	return body, size, err
}
