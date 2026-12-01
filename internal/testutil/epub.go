package testutil

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// MutateEPUB rewrites the entries of an EPUB container through mutate and
// returns the new container, keeping the mimetype entry first and stored as the
// specification requires. Entries mutate does not touch keep their bytes.
func MutateEPUB(t *testing.T, data []byte, mutate func(files map[string][]byte)) []byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := make(map[string][]byte, len(reader.File))
	for _, entry := range reader.File {
		r, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		files[entry.Name] = content
	}
	mutate(files)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writer, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	require.NoError(t, err)
	_, err = writer.Write(files["mimetype"])
	require.NoError(t, err)
	for name, content := range files {
		if name == "mimetype" {
			continue
		}
		writer, err := zw.Create(name)
		require.NoError(t, err)
		_, err = writer.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// ReplaceOnce replaces one occurrence of old in the named EPUB entry, failing
// when the entry no longer contains it so a test cannot mutate nothing.
func ReplaceOnce(t *testing.T, files map[string][]byte, name, old, replacement string) {
	t.Helper()
	require.Contains(t, string(files[name]), old)
	files[name] = bytes.Replace(files[name], []byte(old), []byte(replacement), 1)
}
