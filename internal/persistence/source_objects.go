package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// sourceContentObjectKey is the bucket key of source bytes: the SHA-256 of the
// bytes below the sources/ prefix (ADR 0199 §4). An object is never overwritten
// with different bytes; putting the same key again writes identical bytes or
// is a no-op.
func sourceContentObjectKey(content []byte) string {
	return contentObjectKey(objectstore.PrefixSources, content)
}

// putSourceContent writes source bytes to the bucket before the transaction
// that references them commits (ADR 0199 §5). It returns the key the row
// records. A failure before the write keeps any row from referencing the
// missing object; a rolled-back transaction can leave only an orphan object,
// which the sweep removes.
func (s *PostgresStore) putSourceContent(ctx context.Context, content []byte) (string, error) {
	key := sourceContentObjectKey(content)
	if err := putObject(ctx, s.objects, key, content); err != nil {
		return "", fmt.Errorf("store source content: %w", err)
	}
	return key, nil
}

// sourceContent resolves a source row's content from its object reference. A
// reference whose object is missing is an error, never empty bytes. A row with
// no reference is an error too.
func (s *PostgresStore) sourceContent(ctx context.Context, key string) ([]byte, error) {
	return loadSourceContent(ctx, s.objects, key)
}

// loadSourceContent is sourceContent over an explicit store, for the anchoring
// path that does not hold a PostgresStore. Unlike a cover, an existing empty
// object is valid legacy source content; only a missing object is an error.
func loadSourceContent(ctx context.Context, objects objectstore.Store, key string) ([]byte, error) {
	if key == "" {
		return nil, errors.New("persistence: source content is missing")
	}
	if objects == nil {
		return nil, objectReadError(errObjectStoreUnavailable("object " + key))
	}
	content, err := objects.Get(ctx, key)
	if err != nil {
		return nil, objectReadError(fmt.Errorf("persistence: read object %s: %w", key, err))
	}
	return content, nil
}
