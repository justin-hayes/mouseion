// Package libraryfile keeps Library files: the EPUBs exactly as Calibre pushed
// them, in the S3-compatible object store under library-files/<sha256>
// (ADR 0199 §1, §4).
package libraryfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/justin-hayes/mouseion/internal/objectstore"
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Store keeps Library files as objects in the object store. An object is
// content-addressed under library-files/<sha256> and never overwritten.
type Store struct {
	objects objectstore.Store
}

// NewStore returns the Library file store backed by objects.
func NewStore(objects objectstore.Store) Store { return Store{objects: objects} }

// CheckUsable reports whether root is an existing directory the startup
// backfill can read. Library files live in the object store now, so the
// directory is read-only for the backfill and need not be writable (ADR 0199
// §9).
func CheckUsable(root string) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("not a directory")
	}
	if _, err := os.ReadDir(root); err != nil {
		return fmt.Errorf("not readable: %w", err)
	}
	return nil
}

// objectKey returns the object key of the file with the given SHA-256.
func objectKey(sha string) (string, error) {
	if !sha256Hex.MatchString(sha) {
		return "", fmt.Errorf("libraryfile: %q is not a lower-case hex SHA-256", sha)
	}
	return objectstore.PrefixLibraryFiles + sha, nil
}

// Has reports whether the file with the given SHA-256 is kept.
func (s Store) Has(ctx context.Context, sha string) (bool, error) {
	key, err := objectKey(sha)
	if err != nil {
		return false, err
	}
	if _, err := s.objects.Head(ctx, key); err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("libraryfile: head %s: %w", sha, err)
	}
	return true, nil
}

// Read returns the bytes of the kept file with the given SHA-256. An absent
// object wraps both objectstore.ErrNotFound and fs.ErrNotExist, so callers
// distinguish a missing file from a store failure.
func (s Store) Read(ctx context.Context, sha string) ([]byte, error) {
	key, err := objectKey(sha)
	if err != nil {
		return nil, err
	}
	data, err := s.objects.Get(ctx, key)
	if err != nil {
		if errors.Is(err, objectstore.ErrNotFound) {
			return nil, fmt.Errorf("libraryfile: read %s: %w", sha, errors.Join(objectstore.ErrNotFound, fs.ErrNotExist))
		}
		return nil, fmt.Errorf("libraryfile: read %s: %w", sha, err)
	}
	return data, nil
}

// Put stores data under its SHA-256 and returns that SHA-256. It always writes
// the object, even when the key exists, so the object store refreshes its
// LastModified time and the cleanup sweep's grace period protects a file a new
// transaction references (ADR 0199 §5, §9). The bytes are content-addressed, so
// a repeated put writes identical bytes.
func (s Store) Put(ctx context.Context, data []byte) (string, error) {
	sha := sha256HexOf(data)
	if err := s.objects.Put(ctx, objectstore.PrefixLibraryFiles+sha, data); err != nil {
		return "", fmt.Errorf("libraryfile: put %s: %w", sha, err)
	}
	return sha, nil
}

// putNew stores data at sha unless the object exists already, for the startup
// volume backfill. It reports whether it wrote the object.
func (s Store) putNew(ctx context.Context, sha string, data []byte) (bool, error) {
	exists, err := s.Has(ctx, sha)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	if err := s.objects.Put(ctx, objectstore.PrefixLibraryFiles+sha, data); err != nil {
		return false, fmt.Errorf("libraryfile: put %s: %w", sha, err)
	}
	return true, nil
}

// BackfillResult reports what a volume backfill did.
type BackfillResult struct {
	Copied  int
	Skipped int
}

// BackfillVolume copies every file on the Library file volume at root that has
// no object yet into store under library-files/<sha256>. It is idempotent and
// resumes after an interruption: an object already present is skipped, so a
// later run finishes what an earlier one left. The volume is only read, never
// changed. Temporary .incoming-* files left by an interrupted old write are
// skipped.
func BackfillVolume(ctx context.Context, store Store, root string) (BackfillResult, error) {
	var result BackfillResult
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".incoming-") || !entry.Type().IsRegular() {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // the path walks the operator-configured Library file directory.
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		wrote, err := store.putNew(ctx, sha256HexOf(data), data)
		if err != nil {
			return fmt.Errorf("copy %s: %w", path, err)
		}
		if wrote {
			result.Copied++
		} else {
			result.Skipped++
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func sha256HexOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
