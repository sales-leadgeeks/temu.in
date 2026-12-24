package catalog

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/models"
)

// Sort orders of a search.
const (
	SortRelevance = "relevance"
	SortRating    = "rating"
	SortPrice     = "price"
	SortNewest    = "newest"
)

type Filter struct {
	Query              string
	Category, City     string
	MinPrice, MaxPrice *int64
	MinRating          float64
	Sort               string
	Page, Limit        int
}

// Found is a search result: a provider and its cheapest service.
type Found struct {
	models.ServiceProvider
	PriceFrom    int64
	ServiceCount int
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

const activeServices = "s.provider_id = p.id AND s.is_active AND s.deleted_at IS NULL"

// visible selects providers customers may find: approved, active and with
// something to book.
func (s *Service) visible(ctx context.Context) *gorm.DB {
	return s.db.WithContext(ctx).Table("service_providers p").
		Joins("JOIN LATERAL (SELECT MIN(s.price) AS price_from, COUNT(*) AS service_count FROM services s WHERE "+activeServices+") sv ON sv.service_count > 0").
		Where("p.status = ? AND p.is_active AND p.deleted_at IS NULL", models.ProviderApproved)
}

func (s *Service) load(ctx context.Context, q *gorm.DB) ([]Found, error) {
	var out []Found
	if err := q.Select("p.*, sv.price_from, sv.service_count").Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("search providers: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]string, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	var details []models.ServiceProvider
	if err := s.db.WithContext(ctx).Preload("Category").Preload("Photos", ordered).Find(&details, "id IN ?", ids).Error; err != nil {
		return nil, fmt.Errorf("load provider details: %w", err)
	}
	byID := make(map[string]*models.ServiceProvider, len(details))
	for i := range details {
		byID[details[i].ID] = &details[i]
	}
	for i := range out {
		if d := byID[out[i].ID]; d != nil {
			out[i].Category, out[i].Photos = d.Category, d.Photos
		}
	}
	return out, nil
}

// Search finds visible providers.
func (s *Service) Search(ctx context.Context, f Filter) ([]Found, int64, error) {
	where := func() *gorm.DB {
		q := s.visible(ctx)
		if term := strings.TrimSpace(f.Query); term != "" {
			like := "%" + likeEscaper.Replace(term) + "%"
			q = q.Where("(p.business_name ILIKE ? OR p.description ILIKE ? OR EXISTS (SELECT 1 FROM services s WHERE "+activeServices+" AND s.name ILIKE ?))", like, like, like)
		}
		if f.Category != "" {
			q = q.Where("p.category_id = (SELECT id FROM categories WHERE slug = ?)", f.Category)
		}
		if f.City != "" {
			q = q.Where("p.city = ?", f.City)
		}
		if f.MinPrice != nil || f.MaxPrice != nil {
			low, high := int64(0), int64(1)<<62
			if f.MinPrice != nil {
				low = *f.MinPrice
			}
			if f.MaxPrice != nil {
				high = *f.MaxPrice
			}
			q = q.Where("EXISTS (SELECT 1 FROM services s WHERE "+activeServices+" AND s.price BETWEEN ? AND ?)", low, high)
		}
		if f.MinRating > 0 {
			q = q.Where("p.rating_avg >= ?", f.MinRating)
		}
		return q
	}
	var total int64
	if err := where().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count providers: %w", err)
	}
	q := where()
	// A single five-star review should not beat fifty good ones, so ratings are
	// pulled towards 4.0 with the weight of five reviews.
	const weighted = "(p.rating_avg * p.rating_count + 4.0 * 5) / (p.rating_count + 5) DESC, p.rating_count DESC"
	switch f.Sort {
	case SortRating:
		q = q.Order(weighted)
	case SortPrice:
		q = q.Order("sv.price_from")
	case SortNewest:
		q = q.Order("p.reviewed_at DESC NULLS LAST")
	default:
		if term := strings.TrimSpace(f.Query); term != "" {
			q = q.Order(gorm.Expr("(p.business_name ILIKE ?) DESC", "%"+likeEscaper.Replace(term)+"%"))
		}
		q = q.Order(weighted)
	}
	out, err := s.load(ctx, q.Order("p.id").Offset((f.Page-1)*f.Limit).Limit(f.Limit))
	return out, total, err
}

// Favorites lists the providers a customer saved, newest first. Providers that
// are no longer visible are left out but not forgotten.
func (s *Service) Favorites(ctx context.Context, userID uint, page, limit int) ([]Found, int64, error) {
	where := func() *gorm.DB {
		return s.visible(ctx).Joins("JOIN favorites f ON f.provider_id = p.id AND f.user_id = ?", userID)
	}
	var total int64
	if err := where().Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count favourites: %w", err)
	}
	out, err := s.load(ctx, where().Order("f.created_at DESC, p.id").Offset((page-1)*limit).Limit(limit))
	return out, total, err
}

// SetFavorite saves or forgets a provider. Repeating it changes nothing. Only
// visible providers can be saved; anyone's favourite can be forgotten.
func (s *Service) SetFavorite(ctx context.Context, userID uint, providerID string, favorite bool) error {
	if !ids.Valid(providerID) {
		return auth.ErrProviderNotFound
	}
	db := s.db.WithContext(ctx)
	if !favorite {
		return db.Delete(&models.Favorite{}, "user_id = ? AND provider_id = ?", userID, providerID).Error
	}
	p, err := s.GetProvider(providerID)
	if err != nil {
		return err
	}
	if !p.Bookable() {
		return auth.ErrProviderNotFound
	}
	return db.Exec("INSERT INTO favorites (user_id, provider_id) VALUES (?, ?) ON CONFLICT DO NOTHING", userID, p.ID).Error
}

// IsFavorite reports whether a customer saved a provider.
func (s *Service) IsFavorite(ctx context.Context, userID uint, providerID string) (bool, error) {
	if !ids.Valid(providerID) {
		return false, auth.ErrProviderNotFound
	}
	var n int64
	err := s.db.WithContext(ctx).Model(&models.Favorite{}).Where("user_id = ? AND provider_id = ?", userID, providerID).Count(&n).Error
	return n > 0, err
}
