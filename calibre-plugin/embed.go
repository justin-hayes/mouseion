// Package calibreplugin embeds the Mouseion Calibre plugin and packs it as the
// zip Calibre loads from Preferences > Plugins > Load plugin from file.
package calibreplugin

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
)

// Filename is the name the zip is downloaded as.
const Filename = "mouseion-calibre-plugin.zip"

// The all: prefix keeps __init__.py, which a plain directory pattern skips for
// its leading underscore; Zip drops bytecode caches a local test run leaves.
//
//go:embed all:mouseion_push
var files embed.FS

// Zip packs the plugin with its files at the zip root, in a stable order, as
// Calibre expects: __init__.py and plugin-import-name-*.txt at the top level.
func Zip() ([]byte, error) {
	sub, err := fs.Sub(files, "mouseion_push")
	if err != nil {
		return nil, fmt.Errorf("open embedded plugin: %w", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err = fs.WalkDir(sub, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return nil
		}
		data, err := fs.ReadFile(sub, name)
		if err != nil {
			return err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("pack plugin: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("pack plugin: %w", err)
	}
	return buf.Bytes(), nil
}
