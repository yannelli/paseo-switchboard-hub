package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsDownloadZone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.server.ts")
	writeFile(t, path, "fixture")
	if err := markDownload(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path + ":Zone.Identifier")
	if err != nil || !strings.Contains(string(data), "ZoneId=3") {
		t.Fatal(err)
	}
	if err = ownerFile(path, false, true); err != nil {
		t.Fatal(err)
	}
}
