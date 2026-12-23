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
//
// A new kind of file must be added here and to ReferencedObjectKeys below, and
// to the matching queries in sqlc/queries/object_references.sql and
// calibre_push.sql, so the sweep keeps its objects and check-objects verifies
// them.
func (s *PostgresStore) ObjectReferenced(ctx context.Context, key string) (bool, error) {
	switch {
	case strings.HasPrefix(key, objectstore.PrefixLibraryFiles):
		return s.LibraryFileReferenced(ctx, strings.TrimPrefix(key, objectstore.PrefixLibraryFiles))
	case strings.HasPrefix(key, objectstore.PrefixSources):
		return s.queries().SourceObjectKeyReferenced(ctx, key)
	case strings.HasPrefix(key, objectstore.PrefixCovers):
		return s.queries().BookCoverObjectKeyReferenced(ctx, key)
	default:
		return false, nil
	}
}

// ReferencedObjectKeys returns every distinct full bucket key any database row
// of any owner references, in key order. A new kind of file must be added here
// and to ObjectReferenced above, and to the matching queries in
// sqlc/queries/object_references.sql and calibre_push.sql, so check-objects
// verifies it and the sweep keeps its objects.
func (s *PostgresStore) ReferencedObjectKeys(ctx context.Context) ([]string, error) {
	return s.queries().ReferencedObjectKeys(ctx)
}
