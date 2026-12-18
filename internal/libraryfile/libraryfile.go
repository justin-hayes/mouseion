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
	"regexp"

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

func sha256HexOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
