package models

import "time"

type TransferJob struct {
	ID          string     `json:"id"`
	Operation   string     `json:"operation"`
	Title       string     `json:"title"`
	Status      string     `json:"status"`
	BytesDone   int64      `json:"bytesDone" db:"bytes_done"`
	BytesTotal  int64      `json:"bytesTotal" db:"bytes_total"`
	ItemsDone   int64      `json:"itemsDone" db:"items_done"`
	ItemsTotal  int64      `json:"itemsTotal" db:"items_total"`
	SourceLabel *string    `json:"sourceLabel" db:"source_label"`
	TargetLabel *string    `json:"targetLabel" db:"target_label"`
	Message     *string    `json:"message"`
	StartedAt   time.Time  `json:"startedAt" db:"started_at"`
	FinishedAt  *time.Time `json:"finishedAt" db:"finished_at"`
}

func (TransferJob) TableName() string {
	return "transfer_jobs"
}
