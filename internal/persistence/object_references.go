package persistence

import (
	"context"
	"strings"

	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// ObjectReferenced reports whether any database row, of any owner, references
// the full bucket key. It answers for the three object prefixes of the one
// Mouseion bucket (ADR 0199 §4): a Library file key by its SHA-256, and a
// source or cover key by its reference column. A key outside those prefixes is
// never referenced.
func (s *PostgresStore) ObjectReferenced(ctx context.Context, key string) (bool, error) {
	switch {
	case strings.HasPrefix(key, objectstore.PrefixLibraryFiles):
		return s.LibraryFileReferenced(ctx, strings.TrimPrefix(key, objectstore.PrefixLibraryFiles))
	case strings.HasPrefix(key, objectstore.PrefixSources):
		return s.queries().SourceObjectKeyReferenced(ctx, textArg(key))
	case strings.HasPrefix(key, objectstore.PrefixCovers):
		return s.queries().BookCoverObjectKeyReferenced(ctx, textArg(key))
	default:
		return false, nil
	}
}
