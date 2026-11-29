package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The reference koreader-sync-server's error codes for a refused push
// (commit 46ef6b84, app/controllers/1/syncs_controller.lua).
const (
	KosyncInvalidFields       = 2003
	KosyncDocumentMissing     = 2004
	KosyncDocumentNotServable = 2007
)

// Bounds on a push. KOReader's own values are far smaller; the limits only
// stop a client from storing unbounded text.
const (
	MaxKosyncDocumentLength = 64
	MaxKosyncProgressLength = 4096
	MaxKosyncDeviceLength   = 256
	MaxKosyncMetadataLength = 1024
)

var kosyncDocumentPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// KosyncError is a refused push with the reference server's error code.
type KosyncError struct {
	Code int
}

func (e *KosyncError) Error() string { return fmt.Sprintf("kosync push refused (code %d)", e.Code) }

// KosyncMetadata is the optional document metadata KOReader sends when its
// "Send document metadata" setting is on. An empty field was not sent.
type KosyncMetadata struct {
	Title, Authors, Filename string
}

// KosyncPush is one progress push: KOReader's last write for a Document
// digest. Percentage is a fraction in [0, 1]; Progress is KOReader's opaque
// position string.
type KosyncPush struct {
	Document   string
	Progress   string
	Percentage float64
	Device     string
	DeviceID   string
	Metadata   KosyncMetadata
}

// KosyncProgress is what Mouseion last stored for a Document digest.
type KosyncProgress struct {
	Document   string
	Progress   string
	Percentage float64
	Device     string
	DeviceID   string
	PushedAt   time.Time
}

// KosyncDocumentReadable reports whether document can name stored progress: a
// push with any other value is refused, so nothing else is ever stored.
func KosyncDocumentReadable(document string) bool {
	return len(document) <= MaxKosyncDocumentLength && kosyncDocumentPattern.MatchString(document)
}

// Validate reports why the push is refused, as a *KosyncError, or nil.
func (p KosyncPush) Validate() error {
	if p.Document == "" || strings.Contains(p.Document, ":") {
		return &KosyncError{Code: KosyncDocumentMissing}
	}
	if !KosyncDocumentReadable(p.Document) {
		return &KosyncError{Code: KosyncDocumentNotServable}
	}
	if !boundedNonEmpty(p.Progress, MaxKosyncProgressLength) ||
		!boundedNonEmpty(p.Device, MaxKosyncDeviceLength) ||
		!boundedNonEmpty(p.DeviceID, MaxKosyncDeviceLength) ||
		!(p.Percentage >= 0 && p.Percentage <= 1) ||
		len(p.Metadata.Title) > MaxKosyncMetadataLength ||
		len(p.Metadata.Authors) > MaxKosyncMetadataLength ||
		len(p.Metadata.Filename) > MaxKosyncMetadataLength {
		return &KosyncError{Code: KosyncInvalidFields}
	}
	return nil
}

func boundedNonEmpty(s string, maxBytes int) bool {
	return s != "" && len(s) <= maxBytes
}
