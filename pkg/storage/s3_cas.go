package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type bytesReadSeekCloser struct {
	*bytes.Reader
}

func (bytesReadSeekCloser) Close() error { return nil }

// S3CAS implements CASStore against S3 / MinIO / Ceph RGW using pure-Go AWS SigV4 signing.
type S3CAS struct {
	bucket       string
	region       string
	endpoint     string
	accessKey    string
	secretKey    string
	usePathStyle bool
	client       *http.Client
}

// NewS3CAS initializes an S3-compatible CASStore from Config.
func NewS3CAS(cfg Config) (*S3CAS, error) {
	if strings.TrimSpace(cfg.S3Bucket) == "" {
		return nil, errors.New("s3 bucket is required")
	}
	if strings.TrimSpace(cfg.S3Endpoint) == "" {
		return nil, errors.New("s3 endpoint is required")
	}
	region := strings.TrimSpace(cfg.S3Region)
	if region == "" {
		region = "us-east-1"
	}
	return &S3CAS{
		bucket:       strings.TrimSpace(cfg.S3Bucket),
		region:       region,
		endpoint:     strings.TrimRight(strings.TrimSpace(cfg.S3Endpoint), "/"),
		accessKey:    cfg.S3AccessKey,
		secretKey:    cfg.S3SecretKey,
		usePathStyle: true,
		client:       &http.Client{Timeout: 60 * time.Second},
	}, nil
}

func (s *S3CAS) objectKey(sum string) string {
	return "blobs/" + sum[:2] + "/" + sum
}

func (s *S3CAS) quarantineKey(reason, sum string) string {
	safeReason := strings.ReplaceAll(strings.TrimSpace(reason), "/", "_")
	if safeReason == "" {
		safeReason = "tamper"
	}
	return "quarantine/" + safeReason + "-" + sum
}

func (s *S3CAS) objectURL(key string) string {
	return s.endpoint + "/" + s.bucket + "/" + strings.TrimLeft(key, "/")
}

func (s *S3CAS) doSigned(ctx context.Context, method, key string, body []byte) (*http.Response, error) {
	rawURL := s.objectURL(key)
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = int64(len(body))
	}
	s.signRequestSigV4(req, body, time.Now().UTC())
	return s.client.Do(req)
}

func (s *S3CAS) signRequestSigV4(req *http.Request, payload []byte, now time.Time) {
	sum := sha256.Sum256(payload)
	payloadHash := hex.EncodeToString(sum[:])
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	u, _ := url.Parse(req.URL.String())
	req.Header.Set("Host", u.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	if s.accessKey == "" || s.secretKey == "" {
		return
	}

	headersToSign := map[string]string{
		"host":                 u.Host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	keys := make([]string, 0, len(headersToSign))
	for k := range headersToSign {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonHeaders strings.Builder
	for _, k := range keys {
		canonHeaders.WriteString(k)
		canonHeaders.WriteByte(':')
		canonHeaders.WriteString(headersToSign[k])
		canonHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(keys, ";")

	canonReq := strings.Join([]string{
		req.Method,
		u.EscapedPath(),
		u.RawQuery,
		canonHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	canonHash := sha256.Sum256([]byte(canonReq))
	scope := dateStamp + "/" + s.region + "/s3/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(canonHash[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.secretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(s.region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	sig := hex.EncodeToString(hmacSHA256(kSigning, []byte(stringToSign)))

	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.accessKey, scope, signedHeaders, sig,
	))
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

func (s *S3CAS) Put(ctx context.Context, r io.Reader) (BlobMeta, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return BlobMeta{}, err
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	key := s.objectKey(digest)

	resp, err := s.doSigned(ctx, http.MethodPut, key, data)
	if err != nil {
		return BlobMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		return BlobMeta{}, fmt.Errorf("s3 put failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return BlobMeta{
		SHA256:    digest,
		SizeBytes: int64(len(data)),
		Path:      "s3://" + s.bucket + "/" + key,
	}, nil
}

func (s *S3CAS) Stat(ctx context.Context, sum string) (BlobMeta, error) {
	norm, err := validateHash(sum)
	if err != nil {
		return BlobMeta{}, err
	}
	key := s.objectKey(norm)
	resp, err := s.doSigned(ctx, http.MethodHead, key, nil)
	if err != nil {
		return BlobMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return BlobMeta{}, ErrBlobNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return BlobMeta{}, fmt.Errorf("s3 head failed (%d)", resp.StatusCode)
	}
	sz := resp.ContentLength
	if sz < 0 {
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			sz, _ = strconv.ParseInt(cl, 10, 64)
		}
	}
	return BlobMeta{
		SHA256:    norm,
		SizeBytes: sz,
		Path:      "s3://" + s.bucket + "/" + key,
	}, nil
}

func (s *S3CAS) Open(ctx context.Context, sum string) (io.ReadSeekCloser, BlobMeta, error) {
	norm, err := validateHash(sum)
	if err != nil {
		return nil, BlobMeta{}, err
	}
	key := s.objectKey(norm)
	resp, err := s.doSigned(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, BlobMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, BlobMeta{}, ErrBlobNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, BlobMeta{}, fmt.Errorf("s3 get failed (%d)", resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, BlobMeta{}, err
	}
	meta := BlobMeta{
		SHA256:    norm,
		SizeBytes: int64(len(data)),
		Path:      "s3://" + s.bucket + "/" + key,
	}
	return bytesReadSeekCloser{bytes.NewReader(data)}, meta, nil
}

func (s *S3CAS) Verify(ctx context.Context, sum string) (bool, error) {
	rc, meta, err := s.Open(ctx, sum)
	if err != nil {
		return false, err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return false, err
	}
	actual := sha256.Sum256(data)
	return hex.EncodeToString(actual[:]) == meta.SHA256, nil
}

func (s *S3CAS) Quarantine(ctx context.Context, sum string, reason string) (string, error) {
	norm, err := validateHash(sum)
	if err != nil {
		return "", err
	}
	rc, _, err := s.Open(ctx, norm)
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		return "", err
	}
	qKey := s.quarantineKey(reason, norm)
	resp, err := s.doSigned(ctx, http.MethodPut, qKey, data)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	_ = s.Delete(ctx, norm)
	return "s3://" + s.bucket + "/" + qKey, nil
}

func (s *S3CAS) Delete(ctx context.Context, sum string) error {
	norm, err := validateHash(sum)
	if err != nil {
		return err
	}
	resp, err := s.doSigned(ctx, http.MethodDelete, s.objectKey(norm), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("s3 delete failed (%d)", resp.StatusCode)
	}
	return nil
}
