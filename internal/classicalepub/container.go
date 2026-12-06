package classicalepub

import (
	"archive/zip"
	"bytes"
	"fmt"
	"time"
)

// entryModified is the fixed zip timestamp every entry carries. It is part of
// the deterministic container, not a record of when the file was made.
var entryModified = time.Date(2026, time.December, 6, 0, 0, 0, 0, time.UTC)

// entryModifiedDate and entryModifiedTime are entryModified as the zip format's
// MS-DOS fields. Setting them instead of FileHeader.Modified stops Go writing an
// extended-timestamp extra field, which OCF forbids on the mimetype entry.
var entryModifiedDate, entryModifiedTime = msDosTime(entryModified)

// msDosTime encodes a time as the zip format's MS-DOS date and time fields.
func msDosTime(value time.Time) (date, clock uint16) {
	value = value.UTC()
	date = uint16((value.Year()-1980)<<9 | int(value.Month())<<5 | value.Day()) //nolint:gosec // fixed timestamp with small fields
	clock = uint16(value.Hour()<<11 | value.Minute()<<5 | value.Second()/2)     //nolint:gosec // fixed timestamp with small fields
	return date, clock
}

// render assembles the container from the cover, the front matter, the body and
// the back matter, and writes the fixed entry order: mimetype (stored, first),
// container, package, cover, stylesheet, navigation, title page, imprint, the
// spine files in order, then the colophon.
func render(in Input, spine []*spineDocument) ([]byte, error) {
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	if err := writeEntry(writer, "mimetype", []byte("application/epub+zip"), zip.Store); err != nil {
		return nil, err
	}
	entries := []struct {
		name string
		data []byte
	}{
		{"META-INF/container.xml", containerXML()},
		{"OEBPS/package.opf", packageDocument(in, spine)},
		{"OEBPS/cover.svg", coverSVG(in)},
		{"OEBPS/css/core.css", []byte(styleSheet)},
		{"OEBPS/nav.xhtml", navigationDocument(in, spine)},
		{titlePagePath(), titlePageDocument(in)},
		{imprintPath(), imprintDocument(in)},
	}
	for index, document := range spine {
		entries = append(entries, struct {
			name string
			data []byte
		}{spinePath(index), bodyDocument(document)})
	}
	entries = append(entries, struct {
		name string
		data []byte
	}{colophonPath(), colophonDocument(in)})
	for _, entry := range entries {
		if err := writeEntry(writer, entry.name, entry.data, zip.Deflate); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("classicalepub: close container: %w", err)
	}
	return out.Bytes(), nil
}

// writeEntry writes one fixed-name entry with the generator's timestamp and no
// extra fields, so the same bytes always produce the same container.
func writeEntry(writer *zip.Writer, name string, data []byte, method uint16) error {
	// The deprecated MS-DOS fields are how a fixed timestamp avoids the
	// extended-timestamp extra field Go writes for FileHeader.Modified.
	header := &zip.FileHeader{Name: name, Method: method, ModifiedDate: entryModifiedDate, ModifiedTime: entryModifiedTime} //nolint:staticcheck // see above
	entry, err := writer.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("classicalepub: create entry %s: %w", name, err)
	}
	if _, err := entry.Write(data); err != nil {
		return fmt.Errorf("classicalepub: write entry %s: %w", name, err)
	}
	return nil
}

// spinePath is the fixed entry name of a spine file.
func spinePath(index int) string {
	return fmt.Sprintf("OEBPS/text/book-%d.xhtml", index+1)
}

// titlePagePath, imprintPath and colophonPath are the fixed entry names of the
// front and back matter.
func titlePagePath() string { return "OEBPS/text/titlepage.xhtml" }
func imprintPath() string   { return "OEBPS/text/imprint.xhtml" }
func colophonPath() string  { return "OEBPS/text/colophon.xhtml" }

// containerXML points the reader at the package document.
func containerXML() []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/package.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>
`)
}
