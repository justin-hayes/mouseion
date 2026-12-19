//go:build integration

package calibrepush_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// contractStep is one push (or a setup action) in a shared contract fixture.
// The Calibre plugin's tests check the same files: calibre-plugin/contract.
type contractStep struct {
	Metadata map[string]any `json:"metadata"`
	EPUB     string         `json:"epub"`
	// Prepare makes a setup push's file current, as the preparation worker
	// would, before the next step.
	Prepare bool `json:"prepare"`
}

type contractCase struct {
	Setup        []contractStep `json:"setup"`
	Request      contractStep   `json:"request"`
	Status       int            `json:"status"`
	Answer       pushAnswer     `json:"answer"`
	MaxEPUBBytes string         `json:"max_epub_bytes"`
}

const contractsContainerXML = `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`

func (f *pushFixture) contractEPUB(t *testing.T, name string) []byte {
	t.Helper()
	switch name {
	case "a":
		return f.epub
	case "b":
		return f.otherEPUB(t, "epub3-main-text")
	case "declared":
		return testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))
	case "gutenberg":
		return testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-gutenberg"))
	case "epub2":
		return testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	case "no_identifier":
		return zipOf(t, [][2]string{
			{"mimetype", "application/epub+zip"},
			{"META-INF/container.xml", contractsContainerXML},
			{"OPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>No Identifier</dc:title></metadata><manifest><item id="c" href="c.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c"/></spine></package>`},
			{"OPS/c.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><h1>Kapitel</h1><p>Text.</p></body></html>`},
		})
	case "no_readable_text":
		return zipOf(t, [][2]string{
			{"mimetype", "application/epub+zip"},
			{"META-INF/container.xml", contractsContainerXML},
			{"OPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier>fixture</dc:identifier><dc:title>No Readable Text</dc:title></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/></manifest><spine><itemref idref="nav"/></spine></package>`},
			{"OPS/nav.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><nav><ol><li><a href="c.xhtml">C</a></li></ol></nav></body></html>`},
		})
	case "not_epub":
		return []byte("this is not a zip file")
	}
	require.Failf(t, "unknown fixture EPUB", name)
	return nil
}

func (f *pushFixture) contractRequest(t *testing.T, step contractStep) pushRequest {
	t.Helper()
	metadata := map[string]any{"plugin_version": webauth.CalibrePluginVersion}
	maps.Copy(metadata, step.Metadata)
	return pushRequest{metadata: metadata, epub: f.contractEPUB(t, step.EPUB)}
}

type checkContractCase struct {
	Request contractStep    `json:"request"`
	Status  int             `json:"status"`
	Answer  json.RawMessage `json:"answer"`
}

func TestCheckContractFixturesReplayAsTheCalibrePluginSendsThem(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("..", "..", "calibre-plugin", "contract", "check", "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".json"), func(t *testing.T) {
			raw, err := os.ReadFile(path) //nolint:gosec // a repository fixture.
			require.NoError(t, err)
			var fixture checkContractCase
			require.NoError(t, json.Unmarshal(raw, &fixture))
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())

			response := f.check(t, f.aliceShelf, f.contractRequest(t, fixture.Request))

			require.Equal(t, fixture.Status, response.Code, response.Body.String())
			assert.JSONEq(t, string(fixture.Answer), response.Body.String(), "the check answer is exactly the fixture's answer")
			var want, got epub.PushCheck
			require.NoError(t, json.Unmarshal(fixture.Answer, &want))
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &got))
			assert.Equal(t, want.Units, got.Units, "the check lists the sections Mouseion would analyse and leave out")
			books, err := f.store.ListMyBooks(t.Context(), f.alice.ID)
			require.NoError(t, err)
			assert.Empty(t, books, "a check creates no Book")
			var files int
			require.NoError(t, f.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM library_files`).Scan(&files))
			assert.Zero(t, files, "a check keeps no file")
			assert.Empty(t, f.storedFiles(t))
			assert.Empty(t, f.jobs.submitted)
		})
	}
}

func TestContractFixturesReplayAsTheCalibrePluginSendsThem(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("..", "..", "calibre-plugin", "contract", "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".json"), func(t *testing.T) {
			raw, err := os.ReadFile(path) //nolint:gosec // a repository fixture.
			require.NoError(t, err)
			var fixture contractCase
			require.NoError(t, json.Unmarshal(raw, &fixture))
			f := newPushFixture(t, analyzertest.ReadyDepparseCapabilityProvider())
			before := -1
			for _, step := range fixture.Setup {
				response := f.push(t, f.aliceShelf, f.contractRequest(t, step))
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				if step.Prepare {
					f.prepare(t, decode(t, response).BookID)
				}
			}
			if fixture.MaxEPUBBytes == "below_a" {
				f.service.MaxEPUBBytes = int64(len(f.epub)) - 1
			}

			if books, err := f.store.ListMyBooks(t.Context(), f.alice.ID); err == nil {
				before = len(books)
			}

			response := f.push(t, f.aliceShelf, f.contractRequest(t, fixture.Request))

			require.Equal(t, fixture.Status, response.Code, response.Body.String())
			answer := decode(t, response)
			assert.Equal(t, fixture.Answer.Result, answer.Result)
			assert.Equal(t, fixture.Answer.Reason, answer.Reason)
			if fixture.Answer.Reason != "" {
				books, err := f.store.ListMyBooks(t.Context(), f.alice.ID)
				require.NoError(t, err)
				assert.Len(t, books, before, "a refused push creates no Book")
			}
			if fixture.Answer.Result != "" {
				assert.NotEmpty(t, answer.BookID)
			}
		})
	}
}
