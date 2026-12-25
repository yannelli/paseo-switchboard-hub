package install

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMacDownloadQuarantine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.server.ts")
	writeFile(t, path, "fixture")
	if err := markDownload(path); err != nil {
		t.Fatal(err)
	}
	if n, err := unix.Getxattr(path, "com.apple.quarantine", nil); err != nil || n < 5 {
		t.Fatal(err)
	}
	if err := markDownload(path); err == nil {
		t.Fatal("replaced existing quarantine")
	}
	if err := ownerFile(path, false, true); err != nil {
		t.Fatal(err)
	}
}
