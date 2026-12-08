package catalog

import (
	"path"
	"strings"

	"app/mega"
)

type Item struct {
	ID           string  `json:"id"`
	AccountID    string  `json:"accountId"`
	AccountLabel string  `json:"accountLabel"`
	Name         string  `json:"name"`
	Directory    bool    `json:"directory"`
	Kind         string  `json:"kind"`
	Size         *int64  `json:"size"`
	Timestamp    *int64  `json:"timestamp"`
	Favorite     bool    `json:"favorite"`
	Shared       bool    `json:"shared"`
	ParentID     *string `json:"parentId"`
}

var kindByExtension = map[string]string{
	"jpg": "image", "jpeg": "image", "png": "image", "gif": "image", "webp": "image", "bmp": "image", "svg": "image", "heic": "image", "heif": "image", "avif": "image", "tiff": "image", "ico": "image",
	"mp4": "video", "mkv": "video", "mov": "video", "avi": "video", "webm": "video", "wmv": "video", "flv": "video", "m4v": "video", "mpg": "video", "mpeg": "video",
	"mp3": "audio", "wav": "audio", "flac": "audio", "aac": "audio", "ogg": "audio", "m4a": "audio", "opus": "audio", "wma": "audio",
	"pdf": "document", "doc": "document", "docx": "document", "xls": "document", "xlsx": "document", "ppt": "document", "pptx": "document", "txt": "document", "md": "document", "rtf": "document", "odt": "document", "csv": "document", "epub": "document",
	"zip": "archive", "rar": "archive", "7z": "archive", "tar": "archive", "gz": "archive", "bz2": "archive", "xz": "archive", "iso": "archive", "dmg": "archive", "tgz": "archive",
	"go": "code", "js": "code", "ts": "code", "tsx": "code", "jsx": "code", "py": "code", "rs": "code", "java": "code", "c": "code", "cpp": "code", "h": "code", "json": "code", "yaml": "code", "yml": "code", "html": "code", "css": "code", "sh": "code", "sql": "code", "php": "code", "rb": "code", "kt": "code", "swift": "code", "xml": "code", "toml": "code",
}

var mimeByExtension = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp", "svg": "image/svg+xml", "bmp": "image/bmp", "avif": "image/avif", "heic": "image/heic", "heif": "image/heif",
	"mp4": "video/mp4", "m4v": "video/mp4", "webm": "video/webm", "mov": "video/quicktime", "mkv": "video/x-matroska",
	"mp3": "audio/mpeg", "wav": "audio/wav", "flac": "audio/flac", "aac": "audio/aac", "ogg": "audio/ogg", "m4a": "audio/mp4", "opus": "audio/ogg",
	"pdf": "application/pdf", "txt": "text/plain; charset=utf-8", "md": "text/plain; charset=utf-8", "json": "application/json", "html": "text/plain; charset=utf-8", "csv": "text/csv; charset=utf-8",
	"zip": "application/zip",
}

func extension(name string) string {
	return strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
}

func KindOf(name string, directory bool) string {
	if directory {
		return "folder"
	}

	if kind, ok := kindByExtension[extension(name)]; ok {
		return kind
	}

	return "other"
}

func MimeOf(name string) string {
	if mime, ok := mimeByExtension[extension(name)]; ok {
		return mime
	}

	return "application/octet-stream"
}

func Directory(entry mega.Entry) bool {
	return entry.Kind != mega.KindFile
}

func ItemOf(accountID, accountLabel string, entry mega.Entry, rootHandle string) Item {
	directory := Directory(entry)

	item := Item{
		ID:           entry.Handle,
		AccountID:    accountID,
		AccountLabel: accountLabel,
		Name:         entry.Name,
		Directory:    directory,
		Kind:         KindOf(entry.Name, directory),
		Favorite:     entry.Favorite,
		Shared:       entry.Shared,
	}

	if !directory {
		size := entry.Size
		item.Size = &size
	}

	if entry.Timestamp > 0 {
		timestamp := entry.Timestamp
		item.Timestamp = &timestamp
	}

	if entry.ParentHandle != "" && entry.ParentHandle != rootHandle {
		parent := entry.ParentHandle
		item.ParentID = &parent
	}

	return item
}
