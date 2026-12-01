package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

type tempReadSeekCloser struct {
	file *os.File
	path string
}

func (t *tempReadSeekCloser) Read(p []byte) (int, error) {
	return t.file.Read(p)
}

func (t *tempReadSeekCloser) Seek(offset int64, whence int) (int64, error) {
	return t.file.Seek(offset, whence)
}

func (t *tempReadSeekCloser) Close() error {
	err := t.file.Close()
	_ = os.Remove(t.path)
	return err
}

// S3CAS implements CASStore against S3 / MinIO / Ceph RGW using pure-Go AWS SigV4 signing with streaming I/O.
type S3CAS struct {
	bucket       string
	region       string
	endpoint     string
	accessKey    string
	secretKey    string
	sessionToken string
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
	pathStyle := true
	if cfg.S3UsePathStyle != nil {
		pathStyle = *cfg.S3UsePathStyle
	}
	return &S3CAS{
		bucket:       strings.TrimSpace(cfg.S3Bucket),
		region:       region,
		endpoint:     strings.TrimRight(strings.TrimSpace(cfg.S3Endpoint), "/"),
		accessKey:    cfg.S3AccessKey,
		secretKey:    cfg.S3SecretKey,
		sessionToken: strings.TrimSpace(cfg.S3SessionToken),
		usePathStyle: pathStyle,
		client:       &http.Client{Timeout: 5 * time.Minute},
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
	cleanKey := strings.TrimLeft(key, "/")
	if !s.usePathStyle {
		if u, err := url.Parse(s.endpoint); err == nil && u.Host != "" {
			u.Host = s.bucket + "." + u.Host
			return strings.TrimRight(u.String(), "/") + "/" + cleanKey
		}
	}
	return s.endpoint + "/" + s.bucket + "/" + cleanKey
}

func canonicalQuery(u *url.URL) string {
	if u.RawQuery == "" {
		return ""
	}
	vals := u.Query()
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		vs := append([]string(nil), vals[k]...)
		sort.Strings(vs)
		ek := url.QueryEscape(k)
		for _, v := range vs {
			out = append(out, ek+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(out, "&")
}

func (s *S3CAS) doSignedStream(ctx context.Context, method, key string, body io.ReadSeeker, contentLen int64, payloadSHA256 string) (*http.Response, error) {
	rawURL := s.objectURL(key)
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	if body != nil && contentLen >= 0 {
		req.ContentLength = contentLen
	}
	if payloadSHA256 == "" {
		payloadSHA256 = emptySHA256
	}
	s.signRequestSigV4(req, payloadSHA256, time.Now().UTC())
	return s.client.Do(req)
}

func (s *S3CAS) signRequestSigV4(req *http.Request, payloadHash string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	u, _ := url.Parse(req.URL.String())
	req.Header.Set("Host", u.Host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	headersToSign := map[string]string{
		"host":                 u.Host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if s.sessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", s.sessionToken)
		headersToSign["x-amz-security-token"] = s.sessionToken
	}

	if s.accessKey == "" || s.secretKey == "" {
		return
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
		canonicalQuery(u),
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
	tmp, err := os.CreateTemp("", "whysignage-s3-put-*")
	if err != nil {
		return BlobMeta{}, err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(tmp, hasher), r)
	if err != nil {
		return BlobMeta{}, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return BlobMeta{}, err
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	key := s.objectKey(digest)

	resp, err := s.doSignedStream(ctx, http.MethodPut, key, tmp, written, digest)
	if err != nil {
		return BlobMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return BlobMeta{}, fmt.Errorf("s3 put failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return BlobMeta{
		SHA256:    digest,
		SizeBytes: written,
		Path:      "s3://" + s.bucket + "/" + key,
	}, nil
}

func (s *S3CAS) Stat(ctx context.Context, sum string) (BlobMeta, error) {
	norm, err := validateHash(sum)
	if err != nil {
		return BlobMeta{}, err
	}
	key := s.objectKey(norm)
	resp, err := s.doSignedStream(ctx, http.MethodHead, key, nil, 0, emptySHA256)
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
	resp, err := s.doSignedStream(ctx, http.MethodGet, key, nil, 0, emptySHA256)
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

	tmp, err := os.CreateTemp("", "whysignage-s3-open-*")
	if err != nil {
		return nil, BlobMeta{}, err
	}
	written, err := io.Copy(tmp, resp.Body)
	if err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, BlobMeta{}, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, BlobMeta{}, err
	}
	meta := BlobMeta{
		SHA256:    norm,
		SizeBytes: written,
		Path:      "s3://" + s.bucket + "/" + key,
	}
	return &tempReadSeekCloser{file: tmp, path: tmp.Name()}, meta, nil
}

func (s *S3CAS) Verify(ctx context.Context, sum string) (bool, error) {
	norm, err := validateHash(sum)
	if err != nil {
		return false, err
	}
	key := s.objectKey(norm)
	resp, err := s.doSignedStream(ctx, http.MethodGet, key, nil, 0, emptySHA256)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, ErrBlobNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("s3 verify get failed (%d)", resp.StatusCode)
	}
	hasher := sha256.New()
	if _, err := io.Copy(hasher, resp.Body); err != nil {
		return false, err
	}
	return hex.EncodeToString(hasher.Sum(nil)) == norm, nil
}

func (s *S3CAS) Quarantine(ctx context.Context, sum string, reason string) (string, error) {
	norm, err := validateHash(sum)
	if err != nil {
		return "", err
	}
	rc, meta, err := s.Open(ctx, norm)
	if err != nil {
		return "", err
	}
	defer rc.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, rc); err != nil {
		return "", err
	}
	if _, err := rc.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	payloadHash := hex.EncodeToString(hasher.Sum(nil))
	qKey := s.quarantineKey(reason, norm)
	resp, err := s.doSignedStream(ctx, http.MethodPut, qKey, rc, meta.SizeBytes, payloadHash)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("s3 quarantine upload failed with status %d", resp.StatusCode)
	}
	_ = s.Delete(ctx, norm)
	return "s3://" + s.bucket + "/" + qKey, nil
}

func (s *S3CAS) Delete(ctx context.Context, sum string) error {
	norm, err := validateHash(sum)
	if err != nil {
		return err
	}
	resp, err := s.doSignedStream(ctx, http.MethodDelete, s.objectKey(norm), nil, 0, emptySHA256)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("s3 delete failed (%d)", resp.StatusCode)
	}
	return nil
}
