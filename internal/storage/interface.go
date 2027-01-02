package storage

import (
	"context"
	"errors"
	"fmt"
	"io"

	"cloudvault/internal/config"
	"cloudvault/internal/crypto"
	"cloudvault/internal/index"
)

// ErrNotFound indicates a referenced Telegram message or channel no longer exists.
var ErrNotFound = errors.New("not found on Telegram")

// ShortReadError reports a confirmed short read from Telegram before the requested range end.
type ShortReadError struct {
	Offset        int64 // wire offset where EOF occurred
	ConfirmedSize int64 // >0 when actual bytes immediately preceded EOF (exact total wire size)
	Expected      int64 // bytes expected for the requested range
	Got           int64 // bytes actually delivered for the requested range
	PartSize      int64
	Thumb         string
	EOF           bool
}

func (e *ShortReadError) Error() string {
	return fmt.Sprintf("%s: offset=%d confirmed=%d got=%d expected=%d partSize=%d thumb=%q",
		io.ErrUnexpectedEOF.Error(), e.Offset, e.ConfirmedSize, e.Got, e.Expected, e.PartSize, e.Thumb)
}

func (e *ShortReadError) Unwrap() error { return io.ErrUnexpectedEOF }

// UserInfo describes the currently signed-in Telegram account.
type UserInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Phone    string `json:"phone"`
}

// MediaInfo holds extracted metadata for an existing Telegram media message.
type MediaInfo struct {
	Name  string
	Size  int64
	Mime  string
	Thumb string // Telegram photo thumb size code
}

// ScannedMessage pairs a Telegram message ID/timestamp/caption with MediaInfo.
type ScannedMessage struct {
	MsgID   int
	Date    int64 // unix seconds
	Caption string
	Info    *MediaInfo
}

// DialogInfo summarizes a conversation available for import or folder binding.
type DialogInfo struct {
	Key     string          `json:"key"`
	Title   string          `json:"title"`
	Kind    string          `json:"kind"` // "saved" | "channel" | "group"
	Ref     *config.ChatRef `json:"ref"`
	Creator bool            `json:"creator"`
	Admin   bool            `json:"admin"`
	Private bool            `json:"private"`
}

// UploadResult reports the Telegram message created by a finalized stream upload.
type UploadResult struct {
	MsgID     int
	PlainSize int64
	Crypto    *crypto.PartCrypto
}

// UploadStream streams file bytes to Telegram without temporary disk files.
type UploadStream interface {
	Write(p []byte) error
	Commit(ctx context.Context, caption string) (UploadResult, error)
	Cancel()
}

// UploadRequest configures a new streaming upload.
type UploadRequest struct {
	Name       string
	TotalSize  int64 // >= 0 if known, < 0 if unknown
	Ref        *config.ChatRef
	MasterKey  []byte // non-nil enables chunked AES-256-GCM encryption
	OnProgress func(sent int64)
}

// RemoteIndex holds a downloaded index backup message.
type RemoteIndex struct {
	MsgID     int
	Unchanged bool
	Raw       []byte
}

// Backend abstracts all Telegram operations so WebDAV/folders/sync can be tested offline.
type Backend interface {
	NewUpload(req UploadRequest) UploadStream
	ReadRange(ctx context.Context, part index.PartRef, start, end int64, fn func(chunk []byte) error) error
	DeleteMessages(ctx context.Context, ids []int, ref *config.ChatRef) error
	CreateChannel(ctx context.Context, title string) (*config.ChatRef, error)
	RenameChannel(ctx context.Context, ref *config.ChatRef, title string) error
	ForwardMessages(ctx context.Context, from *config.ChatRef, ids []int, to *config.ChatRef) ([]int, error)
	MessagesExist(ctx context.Context, ref *config.ChatRef, ids []int) ([]bool, error)
	ChannelExists(ctx context.Context, ref *config.ChatRef) bool
	MyPrivateChannels(ctx context.Context) ([]DialogInfo, error)
	ScanChannel(ctx context.Context, ref *config.ChatRef, minID int, fn func(ScannedMessage) error) error
	ListDialogs(ctx context.Context) ([]DialogInfo, error)
	ScanMedia(ctx context.Context, ref *config.ChatRef, minID int, fn func(ScannedMessage) error) error
	BackupIndex(ctx context.Context, payload []byte, rev int64) (int, error)
	FindLatestIndex(ctx context.Context, knownMsgID int) (*RemoteIndex, error)
	Prefetch(files []index.Node)
}
