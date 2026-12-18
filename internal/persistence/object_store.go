package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// WithObjectStore attaches the shared object store to the store (ADR 0199).
// Persistence methods that read or write file content resolve it through the
// store.
func WithObjectStore(objects objectstore.Store) OpenOption {
	return OpenOption{configure: func(s *PostgresStore) { s.objects = objects }}
}

// contentObjectKey returns the bucket key for content under prefix: the
// prefix followed by the lowercase hex SHA-256 of the bytes (ADR 0199 §4).
func contentObjectKey(prefix string, data []byte) string {
	sum := sha256.Sum256(data)
	return prefix + hex.EncodeToString(sum[:])
}

// coverObjectKey returns the bucket key of a Book's cover image.
func coverObjectKey(data []byte) string {
	return contentObjectKey(objectstore.PrefixCovers, data)
}

// errObjectStoreUnavailable reports a read or write that needs the object store
// when none was attached. It is deliberately not ErrNotFound: a missing store
// is a server failure (503), not an absent cover.
func errObjectStoreUnavailable(what string) error {
	return fmt.Errorf("persistence: object store is not configured for %s", what)
}

// objectReadError marks a failed object read with domain.ErrObjectRead so
// handlers answer 503 while ordinary database errors stay 500. The original
// error stays wrapped, so a missing object is still objectstore.ErrNotFound.
func objectReadError(err error) error {
	return fmt.Errorf("%w: %w", domain.ErrObjectRead, err)
}

// errEmptyObject marks a referenced object that holds no bytes. A read that
// finds one still fails, as a storage failure, unless the caller maps it:
// an empty cover is treated as no cover.
var errEmptyObject = errors.New("object is empty")

// getObject reads an object and wraps the store error; a missing object stays
// distinguishable with errors.Is(err, objectstore.ErrNotFound) and is never
// mapped to domain ErrNotFound.
func getObject(ctx context.Context, objects objectstore.Store, key string) ([]byte, error) {
	if objects == nil {
		return nil, objectReadError(errObjectStoreUnavailable("object " + key))
	}
	data, err := objects.Get(ctx, key)
	if err != nil {
		return nil, objectReadError(fmt.Errorf("persistence: read object %s: %w", key, err))
	}
	if len(data) == 0 {
		return nil, objectReadError(fmt.Errorf("persistence: object %s: %w", key, errEmptyObject))
	}
	return data, nil
}

// putObject writes an object before the database reference to it commits.
func putObject(ctx context.Context, objects objectstore.Store, key string, data []byte) error {
	if objects == nil {
		return errObjectStoreUnavailable("object " + key)
	}
	if err := objects.Put(ctx, key, data); err != nil {
		return fmt.Errorf("persistence: put object %s: %w", key, err)
	}
	return nil
}
