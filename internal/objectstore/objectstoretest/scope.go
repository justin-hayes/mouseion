package objectstoretest

import (
	"context"
	"strings"

	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// Scoped wraps store so keys are confined under prefix. List strips the
// prefix again, so shared storage lets parallel tests use plain keys.
func Scoped(store objectstore.Store, prefix string) objectstore.Store {
	return &scopedStore{inner: store, prefix: prefix}
}

type scopedStore struct {
	inner  objectstore.Store
	prefix string
}

func (s *scopedStore) Put(ctx context.Context, key string, data []byte) error {
	return s.inner.Put(ctx, s.prefix+key, data)
}

func (s *scopedStore) Get(ctx context.Context, key string) ([]byte, error) {
	return s.inner.Get(ctx, s.prefix+key)
}

func (s *scopedStore) Head(ctx context.Context, key string) (objectstore.Object, error) {
	object, err := s.inner.Head(ctx, s.prefix+key)
	if err != nil {
		return object, err
	}
	object.Key = key
	return object, nil
}

func (s *scopedStore) Delete(ctx context.Context, key string) error {
	return s.inner.Delete(ctx, s.prefix+key)
}

func (s *scopedStore) List(ctx context.Context, request objectstore.ListRequest) (objectstore.ListPage, error) {
	page, err := s.inner.List(ctx, objectstore.ListRequest{
		Prefix: s.prefix + request.Prefix,
		Limit:  request.Limit,
		Cursor: request.Cursor,
	})
	if err != nil {
		return objectstore.ListPage{}, err
	}
	objects := make([]objectstore.Object, 0, len(page.Objects))
	for _, object := range page.Objects {
		if !strings.HasPrefix(object.Key, s.prefix) {
			continue
		}
		object.Key = strings.TrimPrefix(object.Key, s.prefix)
		objects = append(objects, object)
	}
	// NextCursor is opaque: it is the underlying store's cursor (an S3
	// continuation token, or the last full key for the fake) and a caller
	// passes it back to a scoped List unchanged.
	return objectstore.ListPage{Objects: objects, NextCursor: page.NextCursor}, nil
}

func (s *scopedStore) CheckBucket(ctx context.Context) error {
	return s.inner.CheckBucket(ctx)
}
