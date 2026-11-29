// Package koreaderplugin embeds the Mouseion KOReader plugin and packs it as
// the zip a learner unpacks into KOReader's plugins folder.
package koreaderplugin

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"path"
)

// Filename is the name the zip is downloaded as.
const Filename = "mouseion-koreader-plugin.zip"

// Directory is the plugin folder every zip entry sits in: KOReader loads a
// plugin from a directory named <name>.koplugin.
const Directory = "mouseion.koplugin"

// The all: prefix keeps dotfiles and underscore-prefixed files such as
// _meta.lua, which a plain directory pattern skips.
//
//go:embed all:mouseion.koplugin
var files embed.FS

// Zip packs the plugin in a stable order, every entry under mouseion.koplugin/.
func Zip() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := fs.WalkDir(files, Directory, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: path.Clean(name), Method: zip.Deflate})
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
