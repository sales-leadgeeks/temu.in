package models

import "time"

const (
	PromoPercent = "percent"
	PromoFixed   = "fixed"
)

// PromoCode is a discount customers get with a code.
type PromoCode struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	// ProviderID is nil for a code of Temu.in, valid at every business.
	ProviderID         *string
	Code               string
	Kind               string
	Value              int64
	MaxDiscount        *int64
	MinPrice           int64
	StartsOn           *time.Time `gorm:"type:date"`
	EndsOn             *time.Time `gorm:"type:date"`
	MaxUses            *int
	MaxUsesPerCustomer *int
	IsActive           bool
	CreatedBy          *uint
}

// Discount is what the code takes off a price, never more than the price.
func (p *PromoCode) Discount(price int64) int64 {
	off := p.Value
	if p.Kind == PromoPercent {
		off = price * p.Value / 100
	}
	if p.MaxDiscount != nil {
		off = min(off, *p.MaxDiscount)
	}
	return min(off, price)
}
