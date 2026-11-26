package storage

import (
	"context"
	"io"
)

// BlobMeta describes an immutable content-addressed blob stored in CAS.
type BlobMeta struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Path      string `json:"path,omitempty"`
}

// CASStore defines the Content-Addressable Storage abstraction (local filesystem or S3-compatible).
type CASStore interface {
	Put(ctx context.Context, r io.Reader) (BlobMeta, error)
	Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, BlobMeta, error)
	Stat(ctx context.Context, sha256 string) (BlobMeta, error)
	Verify(ctx context.Context, sha256 string) (bool, error)
	Quarantine(ctx context.Context, sha256 string, reason string) (string, error)
	Delete(ctx context.Context, sha256 string) error
}
