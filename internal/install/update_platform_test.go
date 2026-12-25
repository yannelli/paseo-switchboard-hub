package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOwnerMenu(t *testing.T) {
	for _, role := range []string{"10", "11", "12"} {
		f := testWizard(t, role)
		if err := f.start(); err != nil {
			t.Fatal(err)
		}
		prefix := f.exe + " updates "
		switch role {
		case "10":
			f.expect(t, prefix+"enroll", prefix+"start")
		case "11":
			f.expect(t, prefix+"start")
		case "12":
			f.expect(t, prefix+"disable")
		}
	}
}

func TestManualUpgradeDuringEnrollment(t *testing.T) {
	f := testWizard(t, "6", "TRUST")
	t.Setenv("PASEO_HOST", "")
	writeFile(t, filepath.Join(f.root, pluginID, "paseo-plugin.json"), `{"id":"paseo-switchboard"}`)
	writeFile(t, filepath.Join(f.home, ".switchboard-tools", "plugin-updates.json"), "fixture")
	if err := f.start(); err == nil {
		t.Fatal("expected manual upgrade to require opt-out")
	}
	f.expect(t)
}

func TestUpdaterLock(t *testing.T) {
	dir := t.TempDir()
	f, err := lockUpdater(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if other, err := lockUpdater(dir); err == nil {
		other.Close()
		t.Fatal("second updater")
	}
	path := filepath.Join(dir, "original")
	writeFile(t, path, "original")
	if err = os.Link(path, filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(ownerFile(path, false, true), unmanaged) {
		t.Fatal("hard linked receipt")
	}
}
