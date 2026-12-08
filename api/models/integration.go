package models

import "time"

type IntegrationClient struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	TokenHash  string     `json:"-" db:"token_hash"`
	RootPath   string     `json:"rootPath" db:"root_path"`
	LastUsedAt *time.Time `json:"lastUsedAt" db:"last_used_at"`
	RevokedAt  *time.Time `json:"revokedAt" db:"revoked_at"`
	CreatedAt  time.Time  `json:"createdAt" db:"created_at"`
	UpdatedAt  time.Time  `json:"-" db:"updated_at"`
}

func (IntegrationClient) TableName() string {
	return "integration_clients"
}

type IntegrationFile struct {
	ID         int64     `json:"id"`
	ClientID   string    `json:"clientId" db:"client_id"`
	ExternalID string    `json:"externalId" db:"external_id"`
	AccountID  string    `json:"-" db:"account_id"`
	NodeID     string    `json:"-" db:"node_id"`
	Path       string    `json:"path"`
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	MimeType   string    `json:"mimeType" db:"mime_type"`
	CapturedAt int64     `json:"capturedAt" db:"captured_at"`
	CreatedAt  time.Time `json:"createdAt" db:"created_at"`
	UpdatedAt  time.Time `json:"-" db:"updated_at"`
}

func (IntegrationFile) TableName() string {
	return "integration_files"
}
