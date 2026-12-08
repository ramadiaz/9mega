package models

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

const AdminLogin = "admin"

type Admin struct {
	ID            int64     `json:"id"`
	Email         string    `json:"-"`
	Password      string    `json:"-" db:"password_hash"`
	RememberToken *string   `json:"-" db:"remember_token"`
	TOTPSecret    *string   `json:"-" db:"totp_secret"`
	TOTPEnabled   bool      `json:"-" db:"totp_enabled"`
	LastTOTPStep  int64     `json:"-" db:"last_totp_step"`
	CreatedAt     time.Time `json:"-" db:"created_at"`
	UpdatedAt     time.Time `json:"-" db:"updated_at"`
}

func (Admin) TableName() string {
	return "admin"
}

func (a Admin) Pending() bool {
	return !a.TOTPEnabled
}

type Admins struct {
	auth.ModelUsers[Admin]
}

func (Admins) UpdatePassword(ctx context.Context, admin *Admin, hash string) error {
	return model.Update(ctx, admin, db.Values{"password_hash": hash})
}

func FindAdmin(ctx context.Context) (Admin, bool, error) {
	admin, err := model.Query[Admin]().First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, false, nil
	}

	return admin, err == nil, err
}

func ClaimTOTPStep(ctx context.Context, adminID, step int64) (bool, error) {
	changed, err := model.Query[Admin]().
		Where("id", "=", adminID).
		Where("last_totp_step", "<", step).
		Update(ctx, db.Values{"last_totp_step": step})

	return changed == 1, err
}
