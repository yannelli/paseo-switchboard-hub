package install

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// pluginSource returns the plugin tree to install: the latest verified GitHub release when it is
// newer than the kit's copy, otherwise the kit's copy. cleanup removes any downloaded tree.
func (w *wizard) pluginSource(bundled string) (src, version string, cleanup func()) {
	cleanup = func() {}
	version, err := pluginVersion(bundled)
	if err != nil {
		version = ""
	}
	transport := w.transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	r, err := latestPlugin(ctx, transport)
	if err != nil {
		fmt.Fprintf(w.out, "Latest plugin release unavailable (%v). Using the kit's copy.\n", err)
		return bundled, version, cleanup
	}
	if version != "" && !newer(r.version, version) {
		return bundled, version, cleanup
	}
	stage, err := os.MkdirTemp("", "switchboard-plugin-")
	if err != nil {
		fmt.Fprintf(w.out, "Cannot stage plugin %s (%v). Using the kit's copy.\n", r.version, err)
		return bundled, version, cleanup
	}
	cleanup = func() { os.RemoveAll(stage) }
	if err = r.stage(ctx, transport, stage); err != nil {
		cleanup()
		fmt.Fprintf(w.out, "Plugin %s failed verification (%v). Using the kit's copy.\n", r.version, err)
		return bundled, version, func() {}
	}
	fmt.Fprintf(w.out, "Using verified plugin %s from GitHub.\n", r.version)
	return filepath.Join(stage, pluginID), r.version, cleanup
}

// olderThanInstalled reports the installed version when installing src would be a downgrade.
func olderThanInstalled(srcVersion, dst string) (string, bool) {
	installed, err := pluginVersion(dst)
	if err != nil || srcVersion == "" {
		return "", false
	}
	return installed, newer(installed, srcVersion)
}
