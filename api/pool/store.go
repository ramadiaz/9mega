package pool

import (
	"context"
	"database/sql"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

type DBStore struct{}

func (DBStore) Find(ctx context.Context, id string) (Record, bool, error) {
	account, err := model.Query[models.MegaAccount]().Where("id", "=", id).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, false, nil
	}

	if err != nil {
		return Record{}, false, err
	}

	return recordOf(account), true, nil
}

func (DBStore) All(ctx context.Context) ([]Record, error) {
	accounts, err := model.Query[models.MegaAccount]().OrderBy("created_at").Get(ctx)
	if err != nil {
		return nil, err
	}

	records := make([]Record, 0, len(accounts))
	for _, account := range accounts {
		records = append(records, recordOf(account))
	}

	return records, nil
}

func (DBStore) Save(ctx context.Context, record Record) error {
	account, err := model.Query[models.MegaAccount]().Where("id", "=", record.ID).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Create(ctx, &models.MegaAccount{ID: record.ID, Email: record.Email, Label: record.Label, Session: record.Session})
	}

	if err != nil {
		return err
	}

	return model.Update(ctx, &account, db.Values{"email": record.Email, "label": record.Label, "session": record.Session})
}

func (DBStore) Rename(ctx context.Context, id, label string) error {
	changed, err := model.Query[models.MegaAccount]().Where("id", "=", id).Update(ctx, db.Values{"label": label})
	if err != nil {
		return err
	}

	if changed == 0 {
		return ErrNotFound
	}

	return nil
}

func (DBStore) Delete(ctx context.Context, id string) error {
	_, err := model.Query[models.MegaAccount]().Where("id", "=", id).Delete(ctx)

	return err
}

func recordOf(account models.MegaAccount) Record {
	return Record{
		ID:        account.ID,
		Email:     account.Email,
		Label:     account.Label,
		Session:   account.Session,
		CreatedAt: account.CreatedAt,
		UpdatedAt: account.UpdatedAt,
	}
}
