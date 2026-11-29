package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func validPush() KosyncPush {
	return KosyncPush{Document: "0123456789abcdef0123456789abcdef", Progress: "/body/DocFragment[4]/body/p[2]/text().0", Percentage: 0.42, Device: "PocketBook", DeviceID: "A1B2C3"}
}

func TestKosyncPushValidate(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	cases := []struct {
		name   string
		mutate func(*KosyncPush)
		code   int
	}{
		{"a valid push", func(*KosyncPush) {}, 0},
		{"the bounds themselves", func(p *KosyncPush) {
			p.Document, p.Progress, p.Device, p.DeviceID = long(64), long(4096), long(256), long(256)
			p.Metadata = KosyncMetadata{Title: long(1024), Authors: long(1024), Filename: long(1024)}
			p.Percentage = 1
		}, 0},
		{"percentage zero", func(p *KosyncPush) { p.Percentage = 0 }, 0},
		{"an empty document", func(p *KosyncPush) { p.Document = "" }, KosyncDocumentMissing},
		{"a document with a colon", func(p *KosyncPush) { p.Document = "a:b" }, KosyncDocumentMissing},
		{"a document outside the readable set", func(p *KosyncPush) { p.Document = "a-b" }, KosyncDocumentNotServable},
		{"a document with a slash", func(p *KosyncPush) { p.Document = "a/b" }, KosyncDocumentNotServable},
		{"a document longer than a digest", func(p *KosyncPush) { p.Document = long(65) }, KosyncDocumentNotServable},
		{"an empty progress", func(p *KosyncPush) { p.Progress = "" }, KosyncInvalidFields},
		{"an oversized progress", func(p *KosyncPush) { p.Progress = long(4097) }, KosyncInvalidFields},
		{"an empty device", func(p *KosyncPush) { p.Device = "" }, KosyncInvalidFields},
		{"an oversized device", func(p *KosyncPush) { p.Device = long(257) }, KosyncInvalidFields},
		{"an empty device_id", func(p *KosyncPush) { p.DeviceID = "" }, KosyncInvalidFields},
		{"an oversized device_id", func(p *KosyncPush) { p.DeviceID = long(257) }, KosyncInvalidFields},
		{"a negative percentage", func(p *KosyncPush) { p.Percentage = -0.1 }, KosyncInvalidFields},
		{"a percentage above one", func(p *KosyncPush) { p.Percentage = 1.01 }, KosyncInvalidFields},
		{"an oversized title", func(p *KosyncPush) { p.Metadata.Title = long(1025) }, KosyncInvalidFields},
		{"an oversized authors", func(p *KosyncPush) { p.Metadata.Authors = long(1025) }, KosyncInvalidFields},
		{"an oversized filename", func(p *KosyncPush) { p.Metadata.Filename = long(1025) }, KosyncInvalidFields},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			push := validPush()
			c.mutate(&push)
			err := push.Validate()
			if c.code == 0 {
				assert.NoError(t, err)
				return
			}
			var kerr *KosyncError
			if assert.ErrorAs(t, err, &kerr) {
				assert.Equal(t, c.code, kerr.Code)
			}
		})
	}
}

func TestKosyncDocumentReadable(t *testing.T) {
	assert.True(t, KosyncDocumentReadable("0123456789abcdef0123456789abcdef"))
	assert.True(t, KosyncDocumentReadable("Doc_1"))
	assert.False(t, KosyncDocumentReadable(""))
	assert.False(t, KosyncDocumentReadable("a:b"))
	assert.False(t, KosyncDocumentReadable(strings.Repeat("a", 65)))
}
