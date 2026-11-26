package storage

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestS3CASRoundTripVerifyQuarantineAndDelete(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	var lastAuth string

	mockS3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if auth := r.Header.Get("Authorization"); auth != "" {
			lastAuth = auth
		}
		key := r.URL.Path
		switch r.Method {
		case http.MethodPut:
			raw, _ := io.ReadAll(r.Body)
			objects[key] = raw
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			b, ok := objects[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Length", itoaInt(len(b)))
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			b, ok := objects[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer mockS3.Close()

	store, err := NewStore(Config{
		Driver:      "s3",
		S3Bucket:    "whysignage-media",
		S3Region:    "eu-south-1",
		S3Endpoint:  mockS3.URL,
		S3AccessKey: "AKIAIOSFODNN7EXAMPLE",
		S3SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
	})
	if err != nil {
		t.Fatalf("NewStore s3 failed: %v", err)
	}

	ctx := context.Background()
	payload := []byte("s3-minio-enterprise-cas-blob")
	meta, err := store.Put(ctx, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("S3 Put failed: %v", err)
	}
	if !strings.HasPrefix(lastAuth, "AWS4-HMAC-SHA256 ") {
		t.Fatalf("expected SigV4 Authorization header, got %q", lastAuth)
	}

	st, err := store.Stat(ctx, meta.SHA256)
	if err != nil || st.SizeBytes != int64(len(payload)) {
		t.Fatalf("S3 Stat failed: st=%+v err=%v", st, err)
	}

	ok, err := store.Verify(ctx, meta.SHA256)
	if err != nil || !ok {
		t.Fatalf("S3 Verify failed: ok=%v err=%v", ok, err)
	}

	rc, _, err := store.Open(ctx, meta.SHA256)
	if err != nil {
		t.Fatalf("S3 Open failed: %v", err)
	}
	readBack, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(readBack) != string(payload) {
		t.Fatalf("payload mismatch: %q", string(readBack))
	}

	qPath, err := store.Quarantine(ctx, meta.SHA256, "audit_test")
	if err != nil || !strings.Contains(qPath, "quarantine/audit_test-") {
		t.Fatalf("S3 Quarantine failed: qPath=%q err=%v", qPath, err)
	}

	if _, err := store.Stat(ctx, meta.SHA256); err != ErrBlobNotFound {
		t.Fatalf("expected ErrBlobNotFound after quarantine, got %v", err)
	}
}

func itoaInt(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
