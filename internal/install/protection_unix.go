//go:build linux || darwin

package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func standardAccount() bool {
	return os.Getuid() != 0 && os.Getuid() == os.Geteuid() && os.Getgid() == os.Getegid()
}

func ownerFile(path string, dir, private bool) error {
	s, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if dir != s.IsDir() || !dir && !s.Mode().IsRegular() || s.Mode().Perm()&0022 != 0 ||
		private && s.Mode().Perm()&0077 != 0 || int(s.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
		return unmanaged
	}
	if !dir && s.Sys().(*syscall.Stat_t).Nlink != 1 {
		return unmanaged
	}
	return checkACL(path)
}

func lockUpdater(tools string) (*os.File, error) {
	f, err := os.Open(tools)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func detachUpdater(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func localPaseo() (string, []string, error) {
	cli, err := exec.LookPath("paseo")
	if err != nil || !filepath.IsAbs(cli) {
		return "", nil, unmanaged
	}
	return cli, nil, nil
}
