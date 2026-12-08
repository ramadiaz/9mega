package mega

import (
	"context"
	"io"
)

type Kind int

const (
	KindFile Kind = iota
	KindFolder
	KindRoot
	KindInbox
	KindTrash
)

type Entry struct {
	Handle       string
	ParentHandle string
	Name         string
	Kind         Kind
	Size         int64
	Timestamp    int64
	Favorite     bool
	Shared       bool
}

type Quota struct {
	Plan           string
	SpaceUsed      uint64
	SpaceTotal     uint64
	BandwidthUsed  uint64
	BandwidthTotal uint64
}

type FileLink struct {
	PublicHandle string
	Key          []byte
	Name         string
	Size         int64
	Created      bool
}

type UploadTicket struct {
	URL string
}

type FinishedUpload struct {
	Completion string
	Key        []byte
	Nonce      []byte
	MAC        []byte
}

type DownloadTicket struct {
	URL  string
	Size int64
	Key  []byte
	Name string
}

type Client interface {
	Handle() string
	Email() string
	Quota(ctx context.Context) (Quota, error)
	Entries(ctx context.Context) ([]Entry, error)
	Entry(handle string) (Entry, bool)
	RootHandle() string
	TrashHandle() string
	CreateFolder(ctx context.Context, parent, name string) (Entry, error)
	Rename(ctx context.Context, handle, name string) (Entry, error)
	SetFavorite(ctx context.Context, handle string, favorite bool) (Entry, error)
	Move(ctx context.Context, handle, parent string) error
	CopyWithin(ctx context.Context, handle, parent string) (Entry, error)
	Trash(ctx context.Context, handle string) error
	Restore(ctx context.Context, handle string) error
	Destroy(ctx context.Context, handle string) error
	Share(ctx context.Context, handle string) (string, error)
	Unshare(ctx context.Context, handle string) error
	Open(ctx context.Context, handle string, offset, length int64) (io.ReadCloser, error)
	Upload(ctx context.Context, parent, name string, size int64, body io.Reader, progress func(done int64)) (Entry, error)
	Export(ctx context.Context, handle string) (FileLink, error)
	Import(ctx context.Context, parent string, links []FileLink) ([]Entry, error)
	PrepareUpload(ctx context.Context, size int64) (UploadTicket, error)
	FinishUpload(ctx context.Context, parent, name string, finished FinishedUpload) (Entry, error)
	DownloadInfo(ctx context.Context, handle string) (DownloadTicket, error)
	OnChange(listener func())
	Close() error
}

type Session struct {
	SessionID string
	MasterKey []byte
}

type Dialer interface {
	Login(ctx context.Context, email, password, secondFactor string) (Client, Session, error)
	Restore(ctx context.Context, email string, session Session) (Client, error)
}
