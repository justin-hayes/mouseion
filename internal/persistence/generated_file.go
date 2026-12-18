package persistence

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
)

// generatedFileCache is the current generated Library file's bytes, read at most
// once per job. A file the object store no longer holds reads as nil, as a
// file whose text does not reproduce its slice places nothing; any other read
// failure is returned, so the job retries.
type generatedFileCache struct {
	sha256 string
	reader LibraryFileReader
	read   bool
	data   []byte
	err    error
}

// bytes is the file's bytes, read on first use. A missing file is nil without
// an error, so the caller records that the data could not be placed.
func (c *generatedFileCache) bytes(ctx context.Context) ([]byte, error) {
	if c.read {
		return c.data, c.err
	}
	c.read = true
	if c.sha256 == "" || c.reader == nil {
		return nil, nil
	}
	data, err := c.reader(ctx, c.sha256)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		c.err = fmt.Errorf("read generated Library file %s: %w", c.sha256, err)
		return nil, c.err
	}
	c.data = data
	return data, nil
}
