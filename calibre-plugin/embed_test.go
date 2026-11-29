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
)

func TestZipHoldsTheEntriesCalibreLoads(t *testing.T) {
	data, err := calibreplugin.Zip()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, f := range zr.File {
		have[f.Name] = true
	}
	for _, want := range []string{"__init__.py", "plugin-import-name-mouseion_push.txt", "settings.py", "connection.py", "push.py", "ui.py", "version.py"} {
		if !have[want] {
			t.Errorf("zip lacks %s; has %v", want, have)
		}
	}
	for name := range have {
		if strings.Contains(name, "/") || strings.Contains(name, "__pycache__") {
			t.Errorf("unexpected entry %s", name)
		}
	}
}

func TestPluginVersionMatchesTheServer(t *testing.T) {
	src, err := os.ReadFile("mouseion_push/version.py")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`PLUGIN_VERSION = \((\d+), (\d+), (\d+)\)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("version.py has no PLUGIN_VERSION")
	}
	got := string(m[1]) + "." + string(m[2]) + "." + string(m[3])
	if got != webauth.CalibrePluginVersion {
		t.Fatalf("plugin version %s, server expects %s", got, webauth.CalibrePluginVersion)
	}
}
