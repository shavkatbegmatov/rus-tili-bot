package offsite

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rus_tili_bot/internal/telegram"
)

// AWS documentation, "Signature Version 4 examples": GET Object with a Range header.
func TestSignV4MatchesAWSGetObjectExample(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	emptyHash := sha256Hex(nil)
	signV4(req, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", emptyHash,
		time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC), "Range")

	auth := req.Header.Get("Authorization")
	for _, want := range []string{
		"Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request",
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date",
		"Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41",
	} {
		if !strings.Contains(auth, want) {
			t.Fatalf("Authorization %q lacks %q", auth, want)
		}
	}
}

// AWS documentation, "Signature Version 4 examples": PUT Object (also checks path encoding of "$").
func TestSignV4MatchesAWSPutObjectExample(t *testing.T) {
	body := "Welcome to Amazon S3."
	req, _ := http.NewRequest(http.MethodPut, "https://examplebucket.s3.amazonaws.com/test$file.text", strings.NewReader(body))
	req.Header.Set("Date", "Fri, 24 May 2013 00:00:00 GMT")
	req.Header.Set("X-Amz-Storage-Class", "REDUCED_REDUNDANCY")
	signV4(req, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1", sha256Hex([]byte(body)),
		time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC), "Date", "X-Amz-Storage-Class")

	auth := req.Header.Get("Authorization")
	for _, want := range []string{
		"SignedHeaders=date;host;x-amz-content-sha256;x-amz-date;x-amz-storage-class",
		"Signature=98ad721746da40c64f1a55b78f14c238d841ea1380cd77a1b5971af0ece108bd",
	} {
		if !strings.Contains(auth, want) {
			t.Fatalf("Authorization %q lacks %q", auth, want)
		}
	}
}

func writeSnapshot(t *testing.T, dir, stamp, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rus_tili_bot-"+stamp+".db")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return string(out)
}

func TestS3UploadPutsSignedGzipObject(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotAuth, gotHash, gotType string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		gotHash, gotType = r.Header.Get("X-Amz-Content-Sha256"), r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	snap := writeSnapshot(t, dir, "20261217-030000", "SQLite format 3 test-bytes")
	obj, cleanup, err := compress(snap)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	s3, err := NewS3(srv.URL+"/", "auto", "backups", "rus-tili-bot/", "test-access-key", "test-secret-key")
	if err != nil {
		t.Fatal(err)
	}
	s3.now = func() time.Time { return time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC) }
	if err := s3.Upload(t.Context(), obj); err != nil {
		t.Fatalf("Upload: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/backups/rus-tili-bot/rus_tili_bot-20261217-030000.db.gz" {
		t.Fatalf("path %q", gotPath)
	}
	sum := sha256.Sum256(gotBody)
	if gotHash != hex.EncodeToString(sum[:]) || gotHash != obj.SHA256 {
		t.Fatalf("x-amz-content-sha256 %q does not match the body", gotHash)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=test-access-key/20261217/auto/s3/aws4_request,") {
		t.Fatalf("Authorization %q", gotAuth)
	}
	if gotType != "application/gzip" || gunzip(t, gotBody) != "SQLite format 3 test-bytes" {
		t.Fatalf("unexpected object: type %q", gotType)
	}
}

func TestS3ErrorDoesNotLeakAccessKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<?xml version="1.0"?><Error><Code>InvalidAccessKeyId</Code>`+
			`<Message>The access key does not exist.</Message><AWSAccessKeyId>test-access-key</AWSAccessKeyId></Error>`)
	}))
	defer srv.Close()

	snap := writeSnapshot(t, t.TempDir(), "20261217-030000", "x")
	obj, cleanup, err := compress(snap)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	s3, _ := NewS3(srv.URL, "auto", "backups", "", "test-access-key", "test-secret-key")
	err = s3.Upload(t.Context(), obj)
	if err == nil || !strings.Contains(err.Error(), "InvalidAccessKeyId") || strings.Contains(err.Error(), "test-access-key") {
		t.Fatalf("want a short error without the key id, got %v", err)
	}
}

type fakeSink struct {
	name    string
	failFor int // fail this many uploads first
	skip    bool
	got     []string
}

func (f *fakeSink) Name() string { return f.name }

func (f *fakeSink) Upload(_ context.Context, obj Object) error {
	if f.skip {
		return ErrSkip
	}
	if f.failFor > 0 {
		f.failFor--
		return errors.New("network down")
	}
	raw, err := os.ReadFile(obj.Path)
	if err != nil {
		return err
	}
	f.got = append(f.got, obj.Name+"="+gunzipString(raw))
	return nil
}

func gunzipString(b []byte) string {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return "<bad gzip>"
	}
	out, _ := io.ReadAll(zr)
	return string(out)
}

func TestSyncerSendsNewestOnceRetriesAndSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	writeSnapshot(t, dir, "20261216-030000", "day1")
	writeSnapshot(t, dir, "20261217-030000", "day2")

	ok := &fakeSink{name: "s3"}
	flaky := &fakeSink{name: "telegram", failFor: 1}
	if err := NewSyncer(dir, []Sink{ok, flaky}, nil).Sync(ctx); err == nil {
		t.Fatal("expected the flaky sink's error")
	}
	if len(ok.got) != 1 || ok.got[0] != "rus_tili_bot-20261217-030000.db.gz=day2" {
		t.Fatalf("only the newest snapshot should be sent, got %v", ok.got)
	}

	// A restarted process retries only the sink that failed.
	if err := NewSyncer(dir, []Sink{ok, flaky}, nil).Sync(ctx); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(ok.got) != 1 || len(flaky.got) != 1 {
		t.Fatalf("after retry: s3=%v telegram=%v", ok.got, flaky.got)
	}
	// Nothing new: nothing is sent.
	if err := NewSyncer(dir, []Sink{ok, flaky}, nil).Sync(ctx); err != nil || len(ok.got) != 1 || len(flaky.got) != 1 {
		t.Fatalf("no new snapshot must mean no upload: err=%v s3=%v telegram=%v", err, ok.got, flaky.got)
	}

	// The next day's snapshot goes to both; a skipping sink is not retried.
	writeSnapshot(t, dir, "20261218-030000", "day3")
	skipper := &fakeSink{name: "skipper", skip: true}
	if err := NewSyncer(dir, []Sink{ok, flaky, skipper}, nil).Sync(ctx); err != nil {
		t.Fatalf("day 3: %v", err)
	}
	if len(ok.got) != 2 || len(flaky.got) != 2 {
		t.Fatalf("day 3: s3=%v telegram=%v", ok.got, flaky.got)
	}
	state, _ := os.ReadFile(filepath.Join(dir, stateFileName))
	if !strings.Contains(string(state), `"skipper": "rus_tili_bot-20261218-030000.db"`) {
		t.Fatalf("a skipped snapshot is recorded as handled: %s", state)
	}
	if matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "rus-tili-bot-backup-*.gz")); len(matches) != 0 {
		t.Fatalf("temporary gzip files left behind: %v", matches)
	}
}

func TestTelegramSinkSendsDocumentAndSkipsHugeFiles(t *testing.T) {
	const token = "123456:TEST-TOKEN"
	var mu sync.Mutex
	calls := map[string]int{}
	var chatID, caption, filename, content string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		method := strings.TrimPrefix(r.URL.Path, "/bot"+token+"/")
		calls[method]++
		if method == "sendDocument" {
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				part, err := mr.NextPart()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(part)
				switch part.FormName() {
				case "chat_id":
					chatID = string(b)
				case "caption":
					caption = string(b)
				case "document":
					filename, content = part.FileName(), gunzipString(b)
				}
			}
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{}}`)
	}))
	defer srv.Close()

	client := telegram.NewClient(token)
	client.SetBaseURL(srv.URL)
	sink := NewTelegram(client, -1001234567890)

	snap := writeSnapshot(t, t.TempDir(), "20261217-030000", "SQLite format 3 test-bytes")
	obj, cleanup, err := compress(snap)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if err := sink.Upload(t.Context(), obj); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	mu.Lock()
	if chatID != "-1001234567890" || filename != "rus_tili_bot-20261217-030000.db.gz" ||
		content != "SQLite format 3 test-bytes" || !strings.Contains(caption, "Baza zaxirasi") {
		t.Fatalf("unexpected document: chat=%q file=%q caption=%q", chatID, filename, caption)
	}
	mu.Unlock()

	huge := Object{Name: "big.db.gz", Path: "does-not-matter", Size: telegram.MaxUploadBytes + 1}
	if err := sink.Upload(t.Context(), huge); !errors.Is(err, ErrSkip) {
		t.Fatalf("oversized snapshot must be skipped, got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["sendDocument"] != 1 || calls["sendMessage"] != 1 {
		t.Fatalf("expected one document and one notice, got %v", calls)
	}
}

func TestTelegramUploadErrorDoesNotLeakToken(t *testing.T) {
	const token = "123456:SECRET-TOKEN"
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens there any more

	client := telegram.NewClient(token)
	client.SetBaseURL(url)
	err := client.SendDocument(t.Context(), 1, "a.gz", strings.NewReader("x"), "")
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("want an error without the token, got %v", err)
	}
	err = client.SendAudio(t.Context(), 1, "a.wav", []byte("x"), "", "")
	if err == nil || strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("SendAudio: want an error without the token, got %v", err)
	}
}
