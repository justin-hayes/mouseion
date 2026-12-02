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
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// contractStep is one push (or a setup action) in a shared contract fixture.
// The Calibre plugin's tests check the same files: calibre-plugin/contract.
type contractStep struct {
	Metadata       map[string]any `json:"metadata"`
	EPUB           string         `json:"epub"`
	Remove         bool           `json:"remove"`
	CatalogueBook  string         `json:"catalogue_book"`
	UUID           string         `json:"uuid"`
	CurrentReading bool           `json:"current_reading"`
}

type contractCase struct {
	Setup        []contractStep `json:"setup"`
	Request      contractStep   `json:"request"`
	Status       int            `json:"status"`
	Answer       pushAnswer     `json:"answer"`
	MaxEPUBBytes string         `json:"max_epub_bytes"`
}

func (f *pushFixture) contractEPUB(t *testing.T, name string) []byte {
	t.Helper()
	switch name {
	case "a":
		return f.epub
	case "b":
		return f.otherEPUB(t, "epub3-main-text")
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
			var bookID string
			before := -1
			for _, step := range fixture.Setup {
				switch {
				case step.Remove:
					require.NoError(t, f.store.RemoveBookFromMyBooks(t.Context(), f.alice.ID, bookID))
				case step.CurrentReading:
					_, err := f.store.Pool().Exec(t.Context(), `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, f.alice.ID, bookID)
					require.NoError(t, err)
				case step.CatalogueBook != "":
					f.addCatalogueBook(t, f.alice.ID, step.CatalogueBook, "urn:uuid:"+step.UUID)
				default:
					response := f.push(t, f.aliceShelf, f.contractRequest(t, step))
					require.Equal(t, http.StatusOK, response.Code, response.Body.String())
					bookID = decode(t, response).BookID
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
