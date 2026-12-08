package transfer

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func rowOf(job Job) models.TransferJob {
	row := models.TransferJob{
		ID:          job.ID,
		Operation:   job.Operation,
		Title:       job.Title,
		Status:      job.Status,
		BytesDone:   job.BytesDone,
		BytesTotal:  job.BytesTotal,
		ItemsDone:   int64(job.ItemsDone),
		ItemsTotal:  int64(job.ItemsTotal),
		SourceLabel: job.SourceAccountLabel,
		TargetLabel: job.TargetAccountLabel,
		Message:     job.Message,
		StartedAt:   time.Unix(job.StartedAt, 0),
	}

	if job.FinishedAt != nil {
		finished := time.Unix(*job.FinishedAt, 0)
		row.FinishedAt = &finished
	}

	return row
}

func jobOf(row models.TransferJob) Job {
	job := Job{
		ID:                 row.ID,
		Operation:          row.Operation,
		Title:              row.Title,
		Status:             row.Status,
		BytesDone:          row.BytesDone,
		BytesTotal:         row.BytesTotal,
		ItemsDone:          int(row.ItemsDone),
		ItemsTotal:         int(row.ItemsTotal),
		SourceAccountLabel: row.SourceLabel,
		TargetAccountLabel: row.TargetLabel,
		Message:            row.Message,
		StartedAt:          row.StartedAt.Unix(),
	}

	if row.FinishedAt != nil {
		finished := row.FinishedAt.Unix()
		job.FinishedAt = &finished
	}

	return job
}

func (m *Manager) persist(ctx context.Context, job Job) {
	if ctx == nil {
		return
	}

	defer func() { _ = recover() }()

	row := rowOf(job)

	existing, err := model.Query[models.TransferJob]().Where("id", "=", job.ID).First(ctx)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := model.Create(ctx, &row); err != nil {
			return
		}
	case err != nil:
		return
	default:
		values := db.Values{
			"status":      row.Status,
			"bytes_done":  row.BytesDone,
			"bytes_total": row.BytesTotal,
			"items_done":  row.ItemsDone,
			"items_total": row.ItemsTotal,
			"message":     row.Message,
			"finished_at": row.FinishedAt,
		}

		if err := model.Update(ctx, &existing, values); err != nil {
			return
		}
	}

	m.prune(ctx)
}

func (m *Manager) prune(ctx context.Context) {
	rows, err := model.Query[models.TransferJob]().OrderByDesc("started_at").Get(ctx)
	if err != nil || len(rows) <= MaxJobs {
		return
	}

	stale := make([]string, 0, len(rows)-MaxJobs)
	for _, row := range rows[MaxJobs:] {
		stale = append(stale, row.ID)
	}

	_, _ = model.Query[models.TransferJob]().WhereIn("id", stale).Delete(ctx)
}

func (m *Manager) purge(ctx context.Context) {
	if ctx == nil {
		return
	}

	defer func() { _ = recover() }()

	finished := []string{StatusDone, StatusError, StatusCancelled}

	_, _ = model.Query[models.TransferJob]().WhereIn("status", finished).Delete(ctx)
}

func (m *Manager) Restore(ctx context.Context) {
	m.mu.Lock()
	if m.restored {
		m.mu.Unlock()

		return
	}
	m.mu.Unlock()

	detached := context.WithoutCancel(ctx)

	rows, loaded := m.load(detached)

	if !loaded {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.restored {
		return
	}

	m.restored = true
	m.dbctx = detached

	for _, row := range rows {
		if _, exists := m.jobs[row.ID]; exists {
			continue
		}

		job := jobOf(row)
		m.jobs[job.ID] = &job
		m.order = append(m.order, job.ID)
	}

	m.sortLocked()
	m.trimLocked()
}

func (m *Manager) load(ctx context.Context) (rows []models.TransferJob, loaded bool) {
	defer func() {
		if recover() != nil {
			rows, loaded = nil, false
		}
	}()

	rows, err := model.Query[models.TransferJob]().OrderByDesc("started_at").Limit(MaxJobs).Get(ctx)
	if err != nil {
		return nil, false
	}

	return rows, true
}
