package calibreplugin_test

import (
	"archive/zip"
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"

	calibreplugin "github.com/justin-hayes/mouseion/calibre-plugin"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/require"
)

func TestZipHoldsTheEntriesCalibreLoads(t *testing.T) {
	data, err := calibreplugin.Zip()
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	have := map[string]bool{}
	for _, f := range zr.File {
		have[f.Name] = true
	}

	t.Run("the plugin files are present", func(t *testing.T) {
		for _, want := range []string{"__init__.py", "plugin-import-name-mouseion_push.txt", "settings.py", "connection.py", "push.py", "ui.py", "version.py"} {
			require.Truef(t, have[want], "zip lacks %s; has %v", want, have)
		}
	})
	t.Run("no entry is nested or compiled", func(t *testing.T) {
		for name := range have {
			require.Falsef(t, strings.Contains(name, "/") || strings.Contains(name, "__pycache__"), "unexpected entry %s", name)
		}
	})
}

func TestPluginVersionMatchesTheServer(t *testing.T) {
	src, err := os.ReadFile("mouseion_push/version.py")
	require.NoError(t, err)
	m := regexp.MustCompile(`PLUGIN_VERSION = \((\d+), (\d+), (\d+)\)`).FindSubmatch(src)
	require.NotNil(t, m, "version.py has no PLUGIN_VERSION")

	got := string(m[1]) + "." + string(m[2]) + "." + string(m[3])

	require.Equal(t, webauth.CalibrePluginVersion, got, "plugin version against the server's expected one")
}
