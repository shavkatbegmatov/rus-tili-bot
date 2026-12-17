package offsite

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// S3 uploads snapshots to an S3-compatible bucket (Cloudflare R2, Backblaze B2, AWS S3, MinIO, ...)
// with a path-style PUT signed with AWS Signature Version 4.
type S3 struct {
	endpoint  *url.URL
	region    string
	bucket    string
	prefix    string
	accessKey string
	secretKey string
	client    *http.Client
	now       func() time.Time
}

// NewS3 returns an S3 sink. endpoint is the service URL without the bucket, for example
// https://<account-id>.r2.cloudflarestorage.com for Cloudflare R2 (region "auto").
func NewS3(endpoint, region, bucket, prefix, accessKey, secretKey string) (*S3, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(endpoint), "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("invalid S3 endpoint %q: want https://host", endpoint)
	}
	if bucket == "" || accessKey == "" || secretKey == "" {
		return nil, errors.New("S3 bucket, access key and secret key are required")
	}
	if region == "" {
		region = "auto"
	}
	return &S3{
		endpoint:  u,
		region:    region,
		bucket:    bucket,
		prefix:    prefix,
		accessKey: accessKey,
		secretKey: secretKey,
		client:    &http.Client{Timeout: 5 * time.Minute},
		now:       time.Now,
	}, nil
}

// Name identifies the sink in logs and in the sync state.
func (s *S3) Name() string { return "s3" }

// Upload stores obj as <prefix><obj.Name> in the bucket.
func (s *S3) Upload(ctx context.Context, obj Object) error {
	f, err := os.Open(obj.Path)
	if err != nil {
		return err
	}
	defer f.Close()

	key := s.prefix + obj.Name
	u := *s.endpoint
	u.Path = strings.TrimRight(u.Path, "/") + "/" + s.bucket + "/" + key
	u.RawPath = ""

	// NopCloser: the HTTP client closes request bodies, and f is closed by the defer above.
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), io.NopCloser(f))
	if err != nil {
		return err
	}
	req.ContentLength = obj.Size
	req.Header.Set("Content-Type", "application/gzip")
	signV4(req, s.accessKey, s.secretKey, s.region, obj.SHA256, s.now())

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("put %s: status %d%s", key, resp.StatusCode, s3ErrorSummary(body))
	}
	return nil
}

// s3ErrorSummary extracts only the error code and message from an S3 XML error body, so other
// fields (such as the access key id) never reach the logs.
func s3ErrorSummary(body []byte) string {
	var e struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if xml.Unmarshal(body, &e) != nil || e.Code == "" {
		return ""
	}
	return fmt.Sprintf(" %s: %s", e.Code, e.Message)
}

// signV4 signs req for the "s3" service with AWS Signature Version 4. The host,
// x-amz-content-sha256 and x-amz-date headers are always signed; extraHeaders names further
// headers of req to sign. payloadHash is the hex SHA-256 of the body.
func signV4(req *http.Request, accessKey, secretKey, region, payloadHash string, now time.Time, extraHeaders ...string) {
	amzDate := now.UTC().Format("20060102T150405Z")
	day := amzDate[:8]
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	values := map[string]string{
		"host":                 host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	for _, h := range extraHeaders {
		values[strings.ToLower(h)] = strings.Join(strings.Fields(req.Header.Get(h)), " ")
	}
	names := make([]string, 0, len(values))
	for n := range values {
		names = append(names, n)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, n := range names {
		canonicalHeaders.WriteString(n + ":" + values[n] + "\n")
	}
	signedHeaders := strings.Join(names, ";")

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI(req.URL.Path),
		canonicalQuery(req.URL.Query()),
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")

	scope := day + "/" + region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex([]byte(canonicalRequest))

	key := hmacSHA256([]byte("AWS4"+secretKey), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, stringToSign))

	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+accessKey+"/"+scope+
		",SignedHeaders="+signedHeaders+",Signature="+signature)
}

// canonicalURI encodes each path segment once, as S3 expects.
func canonicalURI(path string) string {
	if path == "" {
		return "/"
	}
	segments := strings.Split(path, "/")
	for i, seg := range segments {
		segments[i] = uriEncode(seg)
	}
	return strings.Join(segments, "/")
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, uriEncode(k)+"="+uriEncode(v))
		}
	}
	return strings.Join(parts, "&")
}

// uriEncode percent-encodes everything except the RFC 3986 unreserved characters.
func uriEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z') || ('0' <= c && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
