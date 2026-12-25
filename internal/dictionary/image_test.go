package dictionary

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

const (
	dictionaryImageEnv = "MOUSEION_DICTIONARY_IMAGE"
	dictionaryImagePin = "56061ca127f4a2844980baffc5f2b6d1332897b3"
)

// TestDictionaryImagePublishesClearedSources opens the index and attribution
// shipped by a built dictionary image. It is opt-in because it needs Docker
// and an image built from the real cleared sources (or an equivalent fixture).
func TestDictionaryImagePublishesClearedSources(t *testing.T) {
	image := strings.TrimSpace(os.Getenv(dictionaryImageEnv))
	if image == "" {
		t.Skip("set " + dictionaryImageEnv + " to a built dictionary image to run")
	}

	container := createDictionaryImageContainer(t, image)
	indexPath := copyDictionaryImagePath(t, container, "/dictionary-index.sqlite")
	index, err := OpenIndex(t.Context(), indexPath)
	require.NoError(t, err)
	testutil.Cleanup(t, "close dictionary image index", index.Close)

	// ADR 0211 clears all three sources, so every one is present and the
	// languages are closed to the cleared set.
	t.Run("wiktionary entries cover every cleared language", func(t *testing.T) {
		for _, language := range []string{"de", "it", "el", "fr"} {
			t.Run(language, func(t *testing.T) {
				count := dictionaryImageCount(
					t,
					index,
					`SELECT COUNT(*) FROM entries WHERE language = ?`,
					language,
				)
				require.Positive(t, count, "Wiktionary entries for %s", language)
			})
		}
		unexpected := dictionaryImageCount(
			t,
			index,
			`SELECT COUNT(*) FROM entries WHERE language NOT IN ('de', 'it', 'el', 'fr')`,
		)
		require.Zero(t, unexpected, "unexpected Wiktionary language in the index")
	})

	t.Run("ancient greek wiktionary and lsj entries are present", func(t *testing.T) {
		require.Positive(t, dictionaryImageCount(t, index, `SELECT COUNT(*) FROM greek_entries`))
		require.True(t, index.AncientGreekLSJAvailable())
		require.Equal(t, dictionaryImagePin, index.AncientGreekLSJPin())
		require.Positive(t, dictionaryImageCount(t, index, `SELECT COUNT(*) FROM lsj_entries`))
	})

	t.Run("lewis and short entries are present", func(t *testing.T) {
		require.True(t, index.LatinLSAvailable())
		require.Equal(t, dictionaryImagePin, index.LatinLSPin())
		require.Positive(t, dictionaryImageCount(t, index, `SELECT COUNT(*) FROM ls_entries`))
	})

	t.Run("attribution names every present source and pin", func(t *testing.T) {
		attribution := string(readDictionaryImageFile(t, container, "/ATTRIBUTION"))
		lines := make(map[string]bool)
		for line := range strings.SplitSeq(attribution, "\n") {
			lines[strings.TrimSpace(line)] = true
		}
		for _, source := range []string{"wiktionary", "lsj", "lewis-short"} {
			t.Run(source, func(t *testing.T) {
				require.True(t, lines["Source: "+source], "attribution line for %s", source)
			})
		}
		require.Contains(t, attribution, "PerseusDL/lexica@"+dictionaryImagePin)
		for _, key := range []string{
			"dump_date",
			"extraction_date",
			"wiktextract_commit",
			"source_sha256",
		} {
			t.Run(key, func(t *testing.T) {
				if value := dictionaryImageMetadataValue(t, index, key); value != "" {
					require.Contains(t, attribution, value, "attribution metadata %s", key)
				}
			})
		}
	})

	t.Run("licence texts are shipped in the image", func(t *testing.T) {
		ccBySA := string(readDictionaryImageFile(t, container, "/licenses/CC-BY-SA-4.0.txt"))
		require.Contains(t, ccBySA, "Attribution-ShareAlike 4.0 International")
		gfdl := string(readDictionaryImageFile(t, container, "/licenses/GFDL-1.3.txt"))
		require.Contains(t, gfdl, "GNU Free Documentation License")
		require.Contains(t, gfdl, "Version 1.3")
	})
}

func createDictionaryImageContainer(t *testing.T, image string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	//nolint:gosec // image is the operator-supplied prebuilt dictionary image under test.
	command := exec.CommandContext(t.Context(), "docker", "create", image, "dictionary-image-test")
	command.Stdout = &stdout
	command.Stderr = &stderr
	require.NoError(t, command.Run(), "docker create %s: %s", image, stderr.String())
	container := strings.TrimSpace(stdout.String())
	require.NotEmpty(t, container)
	testutil.Cleanup(t, "remove dictionary image container", func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		//nolint:gosec // container comes from the docker create above.
		cleanup := exec.CommandContext(ctx, "docker", "rm", "--force", container)
		output, err := cleanup.CombinedOutput()
		if err != nil {
			return fmt.Errorf("remove dictionary image container %s: %w: %s", container, err, output)
		}
		return nil
	})
	return container
}

func copyDictionaryImagePath(t *testing.T, container, sourcePath string) string {
	t.Helper()
	directory := t.TempDir()
	//nolint:gosec // container and sourcePath name the image under test.
	command := exec.CommandContext(t.Context(), "docker", "cp", container+":"+sourcePath, directory)
	output, err := command.CombinedOutput()
	require.NoError(t, err, "docker cp %s: %s", sourcePath, output)
	return filepath.Join(directory, path.Base(sourcePath))
}

func readDictionaryImageFile(t *testing.T, container, imagePath string) []byte {
	t.Helper()
	data, err := os.ReadFile(copyDictionaryImagePath(t, container, imagePath))
	require.NoError(t, err)
	return data
}

func dictionaryImageCount(t *testing.T, index *Index, query string, args ...any) int {
	t.Helper()
	var count int
	require.NoError(t, index.db.QueryRowContext(t.Context(), query, args...).Scan(&count))
	return count
}

func dictionaryImageMetadataValue(t *testing.T, index *Index, key string) string {
	t.Helper()
	var value string
	err := index.db.QueryRowContext(
		t.Context(),
		`SELECT value FROM metadata WHERE key = ?`,
		key,
	).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	require.NoError(t, err)
	return strings.TrimSpace(value)
}
