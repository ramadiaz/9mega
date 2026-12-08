package models

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/routing"
)

type SettingsData struct {
	RoutingStrategy    string   `json:"routingStrategy"`
	ReserveBytes       int64    `json:"reserveBytes"`
	ExcludedAccountIDs []string `json:"excludedAccountIds"`
}

type AppSettings struct {
	ID        int64                 `json:"id"`
	Data      db.JSON[SettingsData] `json:"data"`
	CreatedAt time.Time             `json:"createdAt" db:"created_at"`
	UpdatedAt time.Time             `json:"updatedAt" db:"updated_at"`
}

func (AppSettings) TableName() string {
	return "app_settings"
}

func DefaultSettings() SettingsData {
	return SettingsData{RoutingStrategy: string(routing.MostFree), ExcludedAccountIDs: []string{}}
}

func LoadSettings(ctx context.Context) (SettingsData, error) {
	row, err := model.Query[AppSettings]().First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultSettings(), nil
	}

	if err != nil {
		return SettingsData{}, err
	}

	data := row.Data.V
	if data.ExcludedAccountIDs == nil {
		data.ExcludedAccountIDs = []string{}
	}

	return data, nil
}

func SaveSettings(ctx context.Context, data SettingsData) error {
	row, err := model.Query[AppSettings]().First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Create(ctx, &AppSettings{Data: db.JSON[SettingsData]{V: data}})
	}

	if err != nil {
		return err
	}

	return model.Update(ctx, &row, db.Values{"data": db.JSON[SettingsData]{V: data}})
}
