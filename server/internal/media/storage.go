package media

// Where files are kept: a local folder (development, tests, staging) or Cloudflare R2 through the
// S3 API (production). Public and private files live apart (two folders, or two buckets), so a
// public CDN can never serve a private proof photo.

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
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Store keeps files by key.
type Store interface {
	// Put saves a file.
	Put(ctx context.Context, private bool, key, contentType string, data []byte) error
	// Get reads a file.
	Get(ctx context.Context, private bool, key string) ([]byte, error)
	// Exists reports whether a file is there.
	Exists(ctx context.Context, private bool, key string) (bool, error)
	// Delete removes a file (no error when it is already gone).
	Delete(ctx context.Context, private bool, key string) error
}

// keyPattern is the only shape a storage key may have (random hex names with a size and an
// extension), so a key can never climb out of its folder or name another bucket.
var keyPattern = regexp.MustCompile(`^[0-9a-f]{32}(-[0-9]{2,4})?\.(jpg|png|webp|json|glb|mp4|pdf)$`)

// ErrNotFound means the file is not in the store.
var ErrNotFound = errors.New("file not found")

// Local keeps files in two folders under Dir: public and private.
type Local struct {
	// Dir is the base folder.
	Dir string
}

// path returns the file's path, refusing keys of any other shape.
func (l Local) path(private bool, key string) (string, error) {
	if !keyPattern.MatchString(key) {
		return "", errors.New("bad storage key")
	}
	part := "public"
	if private {
		part = "private"
	}
	return filepath.Join(l.Dir, part, key), nil
}

// Put implements Store.
func (l Local) Put(_ context.Context, private bool, key, _ string, data []byte) error {
	p, err := l.path(private, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o640)
}

// Get implements Store.
func (l Local) Get(_ context.Context, private bool, key string) ([]byte, error) {
	p, err := l.path(private, key)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// Exists implements Store.
func (l Local) Exists(_ context.Context, private bool, key string) (bool, error) {
	p, err := l.path(private, key)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Delete implements Store.
func (l Local) Delete(_ context.Context, private bool, key string) error {
	p, err := l.path(private, key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// S3 talks to an S3-compatible store (Cloudflare R2) with AWS Signature Version 4.
type S3 struct {
	// Endpoint is the account's address, for example https://<account>.r2.cloudflarestorage.com.
	Endpoint string
	// PublicBucket holds files served by the CDN; PrivateBucket holds proof photos.
	PublicBucket, PrivateBucket string
	// AccessKey and SecretKey are the R2 API token's keys.
	AccessKey, SecretKey string
	// Region is "auto" for R2.
	Region string
	// Client is the HTTP client (a 20-second timeout when nil).
	Client *http.Client
	// Now returns the current time (tests may fix it).
	Now func() time.Time
}

// signingKey derives the Signature Version 4 key for a day, region and service.
func signingKey(secret, day, region, service string) []byte {
	mac := func(key []byte, data string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(data))
		return h.Sum(nil)
	}
	return mac(mac(mac(mac([]byte("AWS4"+secret), day), region), service), "aws4_request")
}

// sha256Hex is the hex SHA-256 of data.
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// incidentKeyPattern is the only shape of a Sentinel incident bundle's key: incidents/<day>/<id>.json.
var incidentKeyPattern = regexp.MustCompile(`^incidents/[0-9]{4}-[0-9]{2}-[0-9]{2}/[0-9]{1,19}\.json$`)

// PutIncident saves a Sentinel incident bundle (already cleaned of secrets and personal data) in
// the private bucket. Only keys shaped incidents/<day>/<id>.json are accepted.
func (s *S3) PutIncident(ctx context.Context, key string, data []byte) error {
	if !incidentKeyPattern.MatchString(key) {
		return errors.New("bad incident key")
	}
	resp, err := s.send(ctx, http.MethodPut, true, key, "application/json", data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("storage refused the incident upload (%d)", resp.StatusCode)
	}
	return nil
}

// do sends one signed request for an uploaded file (keys of the media shape only).
func (s *S3) do(ctx context.Context, method string, private bool, key, contentType string, body []byte) (*http.Response, error) {
	if !keyPattern.MatchString(key) {
		return nil, errors.New("bad storage key")
	}
	return s.send(ctx, method, private, key, contentType, body)
}

// send signs and sends one request; the caller has checked the key's shape.
func (s *S3) send(ctx context.Context, method string, private bool, key, contentType string, body []byte) (*http.Response, error) {
	if !strings.HasPrefix(s.Endpoint, "https://") || s.AccessKey == "" || s.SecretKey == "" {
		return nil, errors.New("R2 storage is not set up")
	}
	bucket := s.PublicBucket
	if private {
		bucket = s.PrivateBucket
	}
	if bucket == "" {
		return nil, errors.New("R2 bucket is not set")
	}
	region := s.Region
	if region == "" {
		region = "auto"
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	t := now().UTC()
	amzDate, day := t.Format("20060102T150405Z"), t.Format("20060102")
	host := strings.TrimPrefix(strings.TrimRight(s.Endpoint, "/"), "https://")
	uri := "/" + bucket + "/" + key // bucket and key contain only safe characters (checked by the callers)
	payload := sha256Hex(body)
	headers := map[string]string{"host": host, "x-amz-content-sha256": payload, "x-amz-date": amzDate}
	names := []string{"host", "x-amz-content-sha256", "x-amz-date"}
	if contentType != "" {
		headers["content-type"] = contentType
		names = []string{"content-type", "host", "x-amz-content-sha256", "x-amz-date"}
	}
	var canonHeaders strings.Builder
	for _, n := range names {
		canonHeaders.WriteString(n + ":" + headers[n] + "\n")
	}
	signed := strings.Join(names, ";")
	canonical := strings.Join([]string{method, uri, "", canonHeaders.String(), signed, payload}, "\n")
	scope := day + "/" + region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonical))
	h := hmac.New(sha256.New, signingKey(s.SecretKey, day, region, "s3"))
	h.Write([]byte(toSign))
	auth := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", s.AccessKey, scope, signed, hex.EncodeToString(h.Sum(nil)))
	req, err := http.NewRequestWithContext(ctx, method, "https://"+host+uri, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if n != "host" {
			req.Header.Set(n, headers[n])
		}
	}
	req.Header.Set("Authorization", auth)
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	return client.Do(req)
}

// Put implements Store.
func (s *S3) Put(ctx context.Context, private bool, key, contentType string, data []byte) error {
	resp, err := s.do(ctx, http.MethodPut, private, key, contentType, data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("storage refused the upload (%d)", resp.StatusCode)
	}
	return nil
}

// Get implements Store.
func (s *S3) Get(ctx context.Context, private bool, key string) ([]byte, error) {
	resp, err := s.do(ctx, http.MethodGet, private, key, "", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNotFound
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("storage returned %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

// Exists implements Store.
func (s *S3) Exists(ctx context.Context, private bool, key string) (bool, error) {
	resp, err := s.do(ctx, http.MethodHead, private, key, "", nil)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode >= 300:
		return false, fmt.Errorf("storage returned %d", resp.StatusCode)
	}
	return true, nil
}

// Delete implements Store (S3 answers 204 whether or not the file was there).
func (s *S3) Delete(ctx context.Context, private bool, key string) error {
	resp, err := s.do(ctx, http.MethodDelete, private, key, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("storage refused the delete (%d)", resp.StatusCode)
	}
	return nil
}
