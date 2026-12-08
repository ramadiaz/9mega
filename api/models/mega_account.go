package models

import "time"

type MegaAccount struct {
	ID        string    `json:"id"`
	Email     string    `json:"email"`
	Label     string    `json:"label"`
	Session   string    `json:"-"`
	CreatedAt time.Time `json:"createdAt" db:"created_at"`
	UpdatedAt time.Time `json:"updatedAt" db:"updated_at"`
}

func (MegaAccount) TableName() string {
	return "mega_accounts"
}
