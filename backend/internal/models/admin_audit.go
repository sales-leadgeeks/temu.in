package models

import "time"

// AdminAudit is one administrator action. Rows are only ever added.
type AdminAudit struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	ActorID   uint
	Actor     User `gorm:"foreignKey:ActorID"`
	Action    string
	Target    string
	Details   string
}
