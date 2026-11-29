package migrations

import (
	"io/fs"
	"regexp"
	"testing"
)

var migrationName = regexp.MustCompile(`^(\d{6})_[a-z0-9_]+\.(up|down)\.sql$`)

// TestMigrationVersionsAreUnique fails when two migrations share a version, which
// the migration driver refuses at startup. Concurrent branches that each take
// the next number otherwise merge cleanly into a server that cannot start.
func TestMigrationVersionsAreUnique(t *testing.T) {
	entries, err := fs.ReadDir(FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]string)
	for _, entry := range entries {
		match := migrationName.FindStringSubmatch(entry.Name())
		if match == nil {
			t.Errorf("%s is not named <version>_<name>.<up|down>.sql", entry.Name())
			continue
		}
		key := match[1] + "." + match[2]
		if other, ok := seen[key]; ok {
			t.Errorf("migrations %s and %s share version %s", other, entry.Name(), match[1])
		}
		seen[key] = entry.Name()
	}
}
