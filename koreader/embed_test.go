package koreaderplugin_test

import (
	"archive/zip"
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/webauth"
	koreaderplugin "github.com/justin-hayes/mouseion/koreader"
	"github.com/stretchr/testify/require"
)

func TestZipHoldsThePluginFolderKOReaderLoads(t *testing.T) {
	data, err := koreaderplugin.Zip()
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	have := map[string]bool{}
	for _, f := range zr.File {
		have[f.Name] = true
	}

	t.Run("the plugin files are present", func(t *testing.T) {
		for _, want := range []string{"_meta.lua", "main.lua", "mouseion_client.lua", "mouseion_settings.lua", "mouseion_update_check.lua", "mouseion_version.lua"} {
			require.Truef(t, have["mouseion.koplugin/"+want], "zip lacks %s; has %v", want, have)
		}
	})
	t.Run("every entry is inside mouseion.koplugin and none is a spec or cache", func(t *testing.T) {
		for name := range have {
			require.Truef(t, strings.HasPrefix(name, "mouseion.koplugin/"), "entry %s is outside the plugin folder", name)
			require.NotContains(t, name, "__pycache__")
			require.NotContains(t, name, "spec/")
		}
	})
}

func TestPluginVersionMatchesTheServer(t *testing.T) {
	src, err := os.ReadFile("mouseion.koplugin/mouseion_version.lua")
	require.NoError(t, err)
	m := regexp.MustCompile(`return "(\d+\.\d+\.\d+)"`).FindSubmatch(src)
	require.NotNil(t, m, "mouseion_version.lua returns no version")

	require.Equal(t, webauth.KoreaderPluginVersion, string(m[1]), "plugin version against the server's expected one")
}
