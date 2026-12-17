// Package offsite copies the newest local database snapshot to destinations off the server
// (an S3-compatible bucket, a Telegram chat), so losing the server does not lose the backups.
package offsite

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"rus_tili_bot/internal/db"
)

// Object is one gzip-compressed snapshot, ready to upload.
type Object struct {
	Name   string // e.g. rus_tili_bot-20261217-135245.db.gz
	Path   string // temporary file holding the compressed bytes
	Size   int64
	SHA256 string // hex digest of the compressed bytes
}

// Sink is one off-server destination.
type Sink interface {
	Name() string
	Upload(ctx context.Context, obj Object) error
}

// ErrSkip marks a snapshot that a sink will never accept (for example, one that is too large).
// The snapshot is recorded as handled and not retried.
var ErrSkip = errors.New("snapshot skipped")

const stateFileName = "offsite-state.json"

// Syncer sends the newest snapshot of a backup directory to every sink once.
type Syncer struct {
	dir    string
	sinks  []Sink
	logger *slog.Logger
	mu     sync.Mutex
}

// NewSyncer returns a Syncer for the snapshots in dir.
func NewSyncer(dir string, sinks []Sink, logger *slog.Logger) *Syncer {
	if logger == nil {
		logger = slog.Default()
	}
	return &Syncer{dir: dir, sinks: sinks, logger: logger}
}

// Sync sends the newest snapshot in dir to every sink that has not received it yet. A failed
// upload is retried on the next call. Progress is kept in offsite-state.json next to the
// snapshots, so restarts never send the same snapshot twice.
func (s *Syncer) Sync(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	newest, err := db.LatestBackup(s.dir)
	if err != nil {
		return fmt.Errorf("find newest snapshot: %w", err)
	}
	if newest == "" {
		return nil
	}

	state := s.loadState()
	var pending []Sink
	for _, sink := range s.sinks {
		if state[sink.Name()] != newest {
			pending = append(pending, sink)
		}
	}
	if len(pending) == 0 {
		return nil
	}

	obj, cleanup, err := compress(filepath.Join(s.dir, newest))
	if err != nil {
		s.logger.Error("offsite backup: compress snapshot failed", "file", newest, "err", err)
		return err
	}
	defer cleanup()

	var errs []error
	for _, sink := range pending {
		err := sink.Upload(ctx, obj)
		switch {
		case err == nil:
			state[sink.Name()] = newest
			s.logger.Info("offsite backup uploaded", "sink", sink.Name(), "file", obj.Name, "bytes", obj.Size)
		case errors.Is(err, ErrSkip):
			state[sink.Name()] = newest
			s.logger.Warn("offsite backup skipped", "sink", sink.Name(), "file", obj.Name, "reason", err)
		default:
			if ctx.Err() == nil {
				s.logger.Error("offsite backup upload failed, will retry", "sink", sink.Name(), "file", obj.Name, "err", err)
			}
			errs = append(errs, fmt.Errorf("%s: %w", sink.Name(), err))
		}
	}
	if err := s.saveState(state); err != nil {
		s.logger.Error("offsite backup: save state failed", "err", err)
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *Syncer) loadState() map[string]string {
	state := map[string]string{}
	raw, err := os.ReadFile(filepath.Join(s.dir, stateFileName))
	if err == nil {
		_ = json.Unmarshal(raw, &state)
	}
	return state
}

func (s *Syncer) saveState(state map[string]string) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, stateFileName)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// compress gzips the snapshot at path into a temporary file and returns it with its size and
// SHA-256. cleanup removes the temporary file.
func compress(path string) (Object, func(), error) {
	src, err := os.Open(path)
	if err != nil {
		return Object{}, nil, err
	}
	defer src.Close()

	tmp, err := os.CreateTemp("", "rus-tili-bot-backup-*.gz")
	if err != nil {
		return Object{}, nil, err
	}
	cleanup := func() { _ = os.Remove(tmp.Name()) }

	hash := sha256.New()
	gz, err := gzip.NewWriterLevel(io.MultiWriter(tmp, hash), gzip.BestCompression)
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return Object{}, nil, err
	}
	gz.Name = filepath.Base(path)
	_, copyErr := io.Copy(gz, src)
	closeErr := gz.Close()
	size, seekErr := tmp.Seek(0, io.SeekCurrent)
	fileErr := tmp.Close()
	if err := errors.Join(copyErr, closeErr, seekErr, fileErr); err != nil {
		cleanup()
		return Object{}, nil, err
	}
	return Object{
		Name:   filepath.Base(path) + ".gz",
		Path:   tmp.Name(),
		Size:   size,
		SHA256: hex.EncodeToString(hash.Sum(nil)),
	}, cleanup, nil
}
