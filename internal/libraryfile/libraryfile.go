// Package libraryfile keeps Library files: the EPUBs exactly as Calibre pushed
// them, on a configured directory rather than in the database (ADR 0144).
package libraryfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// shardLength is how many leading hex digits of the SHA-256 name a shard
// directory, so no single directory holds every file.
const shardLength = 2

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Dir is the Library file directory.
type Dir struct {
	root string
}

// NewDir returns the Library file directory rooted at root.
func NewDir(root string) Dir { return Dir{root: root} }

// CheckUsable reports whether root is an existing directory the server can
// write to, by creating and removing a probe file.
func CheckUsable(root string) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("not a directory")
	}
	probe, err := os.CreateTemp(root, ".mouseion-probe-*")
	if err != nil {
		return fmt.Errorf("not writable: %w", err)
	}
	name := probe.Name()
	closeErr := probe.Close()
	removeErr := os.Remove(name)
	if closeErr != nil {
		return fmt.Errorf("not writable: %w", closeErr)
	}
	if removeErr != nil {
		return fmt.Errorf("not writable: %w", removeErr)
	}
	return nil
}

// path returns where the file with the given SHA-256 lives: the directory, the
// first two hex digits, then the full digest.
func (d Dir) path(sha string) (string, error) {
	if !sha256Hex.MatchString(sha) {
		return "", fmt.Errorf("libraryfile: %q is not a lower-case hex SHA-256", sha)
	}
	return filepath.Join(d.root, sha[:shardLength], sha+".epub"), nil
}

// Has reports whether the file with the given SHA-256 is kept.
func (d Dir) Has(sha string) bool {
	path, err := d.path(sha)
	if err != nil {
		return false
	}
	_, statErr := os.Stat(path)
	return statErr == nil
}

// Read returns the bytes of the kept file with the given SHA-256.
func (d Dir) Read(sha string) ([]byte, error) {
	path, err := d.path(sha)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path) //nolint:gosec // the path is built from a validated hex SHA-256 under the Library file directory
	if err != nil {
		return nil, fmt.Errorf("libraryfile: read file: %w", err)
	}
	return data, nil
}

// pushes orders a push against the deletion of a file. A push keeps a file and
// then records the row that references it; a deletion checks for references and
// then removes the file. Without this ordering a deletion could remove a file a
// concurrent identical push has just found already kept. Files are named by
// content and shared across learners, so the order must hold across all of them.
var pushes sync.RWMutex

// HoldForPush marks a push in flight until the returned release is called.
// Call it before Put and release it after the push's row is committed or the
// push has failed. Deletions wait for every push in flight.
func (d Dir) HoldForPush() (release func()) {
	pushes.RLock()
	return pushes.RUnlock
}

// RemoveUnreferenced deletes the file with the given SHA-256 unless referenced
// reports a Library file row, of any owner, that names it. A file already gone
// is not an error. It waits for every push in flight, so a reference that push
// is about to record is seen.
func (d Dir) RemoveUnreferenced(ctx context.Context, sha string, referenced func(context.Context, string) (bool, error)) error {
	path, err := d.path(sha)
	if err != nil {
		return err
	}
	pushes.Lock()
	defer pushes.Unlock()
	inUse, err := referenced(ctx, sha)
	if err != nil {
		return fmt.Errorf("libraryfile: check references: %w", err)
	}
	if inUse {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("libraryfile: remove file: %w", err)
	}
	return nil
}

// Put writes data to the file's place under its SHA-256 and returns that
// SHA-256. A file already there is left as it is, because the name is its
// content.
func (d Dir) Put(data []byte) (string, error) {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if err := d.place(sha, func(shard string) (string, error) {
		return writeTempBytes(data, shard)
	}); err != nil {
		return "", err
	}
	return sha, nil
}

// place writes one file atomically under its SHA-256. writeTemp writes the new
// bytes to a temporary name inside the shard; place renames it into position,
// so a reader never sees a partial file.
func (d Dir) place(sha string, writeTemp func(shard string) (string, error)) error {
	dest, err := d.path(sha)
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		return nil
	}
	shard := filepath.Dir(dest)
	if err := os.MkdirAll(shard, 0o750); err != nil {
		return fmt.Errorf("libraryfile: create shard: %w", err)
	}
	tmp, err := writeTemp(shard)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return errors.Join(fmt.Errorf("libraryfile: place file: %w", err), os.Remove(tmp))
	}
	return nil
}

// writeTempBytes writes data to a new temporary file in dir and returns its
// path. A failure removes the partial file.
func writeTempBytes(data []byte, dir string) (name string, err error) {
	out, err := os.CreateTemp(dir, ".incoming-*")
	if err != nil {
		return "", fmt.Errorf("libraryfile: create temporary file: %w", err)
	}
	name = out.Name()
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(name))
			name = ""
		}
	}()
	if _, err = out.Write(data); err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(name, 0o600)
	}
	if err != nil {
		return name, fmt.Errorf("libraryfile: write file: %w", err)
	}
	return name, nil
}
