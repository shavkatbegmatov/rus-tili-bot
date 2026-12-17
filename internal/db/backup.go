package db

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	backupPrefix     = "rus_tili_bot-"
	backupSuffix     = ".db"
	backupTimeLayout = "20060102-150405"
)

// Backup writes a consistent snapshot of the live database to dir (VACUUM INTO, safe while the
// bot keeps running) and then keeps only the newest keep snapshots. It returns the new file's path.
// Snapshots are named rus_tili_bot-YYYYMMDD-HHMMSS.db (UTC) and readable only by the owner.
func (s *Store) Backup(ctx context.Context, dir string, keep int, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	final := filepath.Join(dir, backupPrefix+now.UTC().Format(backupTimeLayout)+backupSuffix)
	tmp := final + ".tmp"
	_ = os.Remove(tmp) // VACUUM INTO refuses to overwrite a leftover from an interrupted run

	if _, err := s.sql.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("vacuum into: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("chmod backup: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("rename backup: %w", err)
	}
	if err := pruneBackups(dir, keep); err != nil {
		return final, err
	}
	return final, nil
}

// LatestBackup returns the file name of the newest snapshot in dir, or "" if there is none.
func LatestBackup(dir string) (string, error) {
	names, err := listBackups(dir)
	if err != nil || len(names) == 0 {
		return "", err
	}
	return names[len(names)-1], nil
}

// LatestBackupTime returns when the newest snapshot in dir was taken, or the zero time if there is none.
func LatestBackupTime(dir string) (time.Time, error) {
	name, err := LatestBackup(dir)
	if err != nil || name == "" {
		return time.Time{}, err
	}
	return backupTime(name), nil
}

// BackupIfStale writes a snapshot when the newest one in dir is older than interval or there is
// none yet. It returns the new file's path, or "" when the newest snapshot is still fresh.
func (s *Store) BackupIfStale(ctx context.Context, dir string, interval time.Duration, keep int, now time.Time) (string, error) {
	last, err := LatestBackupTime(dir)
	if err != nil {
		return "", fmt.Errorf("list backups: %w", err)
	}
	if !last.IsZero() && now.Sub(last) < interval {
		return "", nil
	}
	return s.Backup(ctx, dir, keep, now)
}

// RunBackups takes a snapshot whenever the newest one in dir is older than interval, checking
// shortly after start and then every hour (or every interval, if shorter) until ctx is done.
// It goes by the existing snapshots rather than by process uptime, so frequent restarts during
// deploys neither skip a day nor push older days out of the rotation. If afterCheck is not nil,
// it runs after every check (e.g. to copy the newest snapshot off the server and retry failures).
func (s *Store) RunBackups(ctx context.Context, dir string, interval time.Duration, keep int, logger *slog.Logger, afterCheck func(context.Context)) {
	check := func() {
		path, err := s.BackupIfStale(ctx, dir, interval, keep, time.Now())
		if err != nil {
			if ctx.Err() == nil {
				logger.Error("database backup failed", "err", err)
			}
			return
		}
		if path != "" {
			logger.Info("database backup written", "file", filepath.Base(path), "keep", keep)
		}
	}

	timer := time.NewTimer(time.Minute) // let startup and the first requests settle first
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			check()
			if afterCheck != nil && ctx.Err() == nil {
				afterCheck(ctx)
			}
			timer.Reset(min(interval, time.Hour))
		}
	}
}

// listBackups returns the snapshot file names in dir, oldest first.
func listBackups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && !backupTime(e.Name()).IsZero() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names) // the UTC timestamp in the name sorts chronologically
	return names, nil
}

// backupTime parses the timestamp out of a snapshot file name (zero time if it is not one).
func backupTime(name string) time.Time {
	if !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, backupSuffix) {
		return time.Time{}
	}
	stamp := strings.TrimSuffix(strings.TrimPrefix(name, backupPrefix), backupSuffix)
	t, err := time.Parse(backupTimeLayout, stamp)
	if err != nil {
		return time.Time{}
	}
	return t
}

func pruneBackups(dir string, keep int) error {
	if keep < 1 {
		keep = 1
	}
	names, err := listBackups(dir)
	if err != nil {
		return err
	}
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return fmt.Errorf("remove old backup: %w", err)
		}
		names = names[1:]
	}
	return nil
}
