// Package objectstore keeps Mouseion's files in an S3-compatible object store
// (ADR 0199). Bytes move as whole values; streaming is a separate decision.
package objectstore

import (
	"context"
	"errors"
	"time"
)

// Bucket prefixes for the one Mouseion bucket. Each object's key below its
// prefix is the SHA-256 of its bytes.
const (
	PrefixLibraryFiles = "library-files/"
	PrefixSources      = "sources/"
	PrefixCovers       = "covers/"
)

// ErrNotFound reports that an object does not exist. Get and Head wrap it, so
// callers distinguish an absent key with errors.Is.
var ErrNotFound = errors.New("objectstore: object not found")

// Object is the metadata of one stored object.
type Object struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// ListRequest selects one page of objects whose keys start with Prefix, in
// lexicographic key order. An empty Cursor starts at the first object; a
// non-empty Cursor is the NextCursor of the previous page. Limit is the
// largest page size; 0 uses the store's default (up to 1000 objects).
type ListRequest struct {
	Prefix string
	Limit  int
	Cursor string
}

// ListPage is one page of objects in lexicographic key order. NextCursor is
// empty when the page is the last one.
type ListPage struct {
	Objects    []Object
	NextCursor string
}

// Store is the seam over an S3-compatible bucket. It uses only portable S3
// operations: no versioning, object lock, lifecycle rules, presigned URLs or
// store-specific admin APIs.
type Store interface {
	Put(ctx context.Context, key string, data []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Head(ctx context.Context, key string) (Object, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, request ListRequest) (ListPage, error)
	// CheckBucket verifies that the configured bucket is reachable (HeadBucket).
	CheckBucket(ctx context.Context) error
}
