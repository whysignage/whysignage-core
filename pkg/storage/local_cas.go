package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	wscrypto "github.com/whysignage/whysignage-core/pkg/crypto"
)

var sha256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// ErrBlobNotFound is returned when a requested SHA-256 blob does not exist in CAS.
var ErrBlobNotFound = errors.New("blob not found")

// LocalCAS implements CASStore on a local directory with read-only verified blobs and tamper quarantine.
type LocalCAS struct {
	root          string
	blobsDir      string
	tmpDir        string
	quarantineDir string
}

// NewLocalCAS initializes a LocalCAS rooted at root.
func NewLocalCAS(root string) (*LocalCAS, error) {
	c := &LocalCAS{
		root:          root,
		blobsDir:      filepath.Join(root, "blobs"),
		tmpDir:        filepath.Join(root, "tmp"),
		quarantineDir: filepath.Join(root, "quarantine"),
	}
	for _, dir := range []string{c.blobsDir, c.tmpDir, c.quarantineDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func validateHash(sum string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(sum))
	if !sha256Pattern.MatchString(norm) {
		return "", fmt.Errorf("invalid sha256 digest: %q", sum)
	}
	return norm, nil
}

func (c *LocalCAS) blobPath(sum string) string {
	return filepath.Join(c.blobsDir, sum[:2], sum)
}

// Put streams r into a temp file, computes its SHA-256, and deduplicates atomically into blobs/<prefix>/<hash>.
func (c *LocalCAS) Put(ctx context.Context, r io.Reader) (BlobMeta, error) {
	if err := ctx.Err(); err != nil {
		return BlobMeta{}, err
	}
	tmp, err := os.CreateTemp(c.tmpDir, "upload-*")
	if err != nil {
		return BlobMeta{}, err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		tmp.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), r)
	if err != nil {
		return BlobMeta{}, err
	}
	if err := tmp.Close(); err != nil {
		return BlobMeta{}, err
	}

	sum := hex.EncodeToString(h.Sum(nil))
	dst := c.blobPath(sum)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return BlobMeta{}, err
	}
	if info, err := os.Stat(dst); err == nil {
		return BlobMeta{SHA256: sum, SizeBytes: info.Size(), Path: dst}, nil
	}

	if err := os.Chmod(tmpPath, 0o444); err != nil {
		return BlobMeta{}, err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return BlobMeta{}, err
	}
	cleanup = false
	return BlobMeta{SHA256: sum, SizeBytes: n, Path: dst}, nil
}

// Open opens a verified read-only handle to the blob identified by sha256Hex.
func (c *LocalCAS) Open(ctx context.Context, sha256Hex string) (io.ReadSeekCloser, BlobMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, BlobMeta{}, err
	}
	sum, err := validateHash(sha256Hex)
	if err != nil {
		return nil, BlobMeta{}, err
	}
	p := c.blobPath(sum)
	info, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, BlobMeta{}, ErrBlobNotFound
		}
		return nil, BlobMeta{}, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, BlobMeta{}, err
	}
	return f, BlobMeta{SHA256: sum, SizeBytes: info.Size(), Path: p}, nil
}

// Stat returns metadata for a stored blob without opening its content.
func (c *LocalCAS) Stat(ctx context.Context, sha256Hex string) (BlobMeta, error) {
	if err := ctx.Err(); err != nil {
		return BlobMeta{}, err
	}
	sum, err := validateHash(sha256Hex)
	if err != nil {
		return BlobMeta{}, err
	}
	p := c.blobPath(sum)
	info, err := os.Stat(p)
	if err != nil {
		if os.IsNotExist(err) {
			return BlobMeta{}, ErrBlobNotFound
		}
		return BlobMeta{}, err
	}
	return BlobMeta{SHA256: sum, SizeBytes: info.Size(), Path: p}, nil
}

// Verify recomputes the SHA-256 digest of the blob on disk and returns true iff it matches sha256Hex.
func (c *LocalCAS) Verify(ctx context.Context, sha256Hex string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	sum, err := validateHash(sha256Hex)
	if err != nil {
		return false, err
	}
	p := c.blobPath(sum)
	actual, _, err := wscrypto.SHA256File(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, ErrBlobNotFound
		}
		return false, err
	}
	return actual == sum, nil
}

// Quarantine moves a tampered or corrupted blob out of the active cache into quarantine/.
func (c *LocalCAS) Quarantine(ctx context.Context, sha256Hex string, reason string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	sum, err := validateHash(sha256Hex)
	if err != nil {
		return "", err
	}
	src := c.blobPath(sum)
	if _, err := os.Stat(src); err != nil {
		if os.IsNotExist(err) {
			return "", ErrBlobNotFound
		}
		return "", err
	}
	safeReason := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, reason)
	dst := filepath.Join(c.quarantineDir, fmt.Sprintf("%d_%s_%s", time.Now().UTC().UnixNano(), sum[:12], safeReason))
	_ = os.Chmod(src, 0o600)
	if err := os.Rename(src, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// Delete removes a blob from local storage.
func (c *LocalCAS) Delete(ctx context.Context, sha256Hex string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sum, err := validateHash(sha256Hex)
	if err != nil {
		return err
	}
	p := c.blobPath(sum)
	_ = os.Chmod(p, 0o600)
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
