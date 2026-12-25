package install

import (
	"bytes"
	"fmt"
	"os/exec"
	"time"

	"golang.org/x/sys/unix"
)

// POSIX mode alone does not show inherited macOS ACL grants.
func checkACL(path string) error {
	cmd := exec.Command("/bin/ls", "-lde", path)
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	if bytes.Count(out, []byte{'\n'}) != 1 {
		return unmanaged
	}
	return nil
}

func markDownload(path string) error {
	value := fmt.Sprintf("0083;%x;Switchboard;", time.Now().Unix())
	return unix.Setxattr(path, "com.apple.quarantine", []byte(value), unix.XATTR_CREATE)
}
