// Package objectstoretest holds the in-memory object-store fake and a
// prefix-scoping wrapper for tests.
package objectstoretest

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/objectstore"
)

const defaultListLimit = 1000

type fakeObject struct {
	data         []byte
	lastModified time.Time
}

// Fake is an in-memory objectstore.Store safe for concurrent use. Put copies
// the input bytes and Get returns a copy, as S3 does; Put of an existing key
// replaces the bytes and stamps the current LastModified, as S3 does.
type Fake struct {
	mu      sync.Mutex
	clock   func() time.Time
	objects map[string]fakeObject
}

// NewFake returns an empty fake whose LastModified values come from clock.
func NewFake(clock func() time.Time) *Fake {
	return &Fake{clock: clock, objects: map[string]fakeObject{}}
}

func (f *Fake) Put(_ context.Context, key string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = fakeObject{
		data:         append([]byte(nil), data...),
		lastModified: f.clock(),
	}
	return nil
}

func (f *Fake) Get(_ context.Context, key string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	object, ok := f.objects[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", objectstore.ErrNotFound, key)
	}
	data := make([]byte, len(object.data))
	copy(data, object.data)
	return data, nil
}

func (f *Fake) Head(_ context.Context, key string) (objectstore.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	object, ok := f.objects[key]
	if !ok {
		return objectstore.Object{}, fmt.Errorf("%w: %s", objectstore.ErrNotFound, key)
	}
	return objectstore.Object{
		Key:          key,
		Size:         int64(len(object.data)),
		LastModified: object.lastModified,
	}, nil
}

func (f *Fake) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	return nil
}

func (f *Fake) List(_ context.Context, request objectstore.ListRequest) (objectstore.ListPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.objects))
	for key := range f.objects {
		if strings.HasPrefix(key, request.Prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	start := 0
	if request.Cursor != "" {
		start = sort.Search(len(keys), func(i int) bool { return keys[i] > request.Cursor })
	}
	limit := request.Limit
	if limit <= 0 || limit > defaultListLimit {
		limit = defaultListLimit
	}
	end := min(start+limit, len(keys))
	page := objectstore.ListPage{Objects: make([]objectstore.Object, 0, end-start)}
	for _, key := range keys[start:end] {
		object := f.objects[key]
		page.Objects = append(page.Objects, objectstore.Object{
			Key:          key,
			Size:         int64(len(object.data)),
			LastModified: object.lastModified,
		})
	}
	if end < len(keys) && len(page.Objects) > 0 {
		page.NextCursor = page.Objects[len(page.Objects)-1].Key
	}
	return page, nil
}

func (f *Fake) CheckBucket(context.Context) error { return nil }
