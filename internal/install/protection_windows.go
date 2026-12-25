package install

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func standardAccount() bool {
	var elevated, size uint32
	token := windows.GetCurrentProcessToken()
	err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevated)), 4, &size)
	return err == nil && size == 4 && elevated == 0
}

func ownerFile(path string, dir, private bool) error {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + "\\")
	if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return unmanaged
	}
	s, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if dir != s.IsDir() || !dir && !s.Mode().IsRegular() || s.Sys().(*syscall.Win32FileAttributeData).FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return unmanaged
	}
	if !dir {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		var data windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &data) != nil || data.NumberOfLinks != 1 {
			return unmanaged
		}
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.Equals(user.User.Sid) {
		return unmanaged
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return unmanaged
	}
	// Refuse ambiguous ACEs and shared folders. Never change an existing ACL.
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err = windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return unmanaged
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.Equals(user.User.Sid) && !sid.IsWellKnown(windows.WinLocalSystemSid) && !sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			return unmanaged
		}
	}
	return nil
}

func markDownload(path string) error {
	return os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600)
}

func lockUpdater(tools string) (*os.File, error) {
	path := filepath.Join(tools, "plugin-updates.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = ownerFile(path, false, true); err == nil {
		err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func detachUpdater(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

// npm's .cmd launcher needs a shell. Invoke the installed CLI through Node instead.
func localPaseo() (string, []string, error) {
	cli, err := exec.LookPath("paseo")
	if err != nil || !filepath.IsAbs(cli) {
		return "", nil, unmanaged
	}
	switch strings.ToLower(filepath.Ext(cli)) {
	case ".exe":
		return cli, nil, nil
	case ".cmd":
		node, err := exec.LookPath("node.exe")
		if err != nil || !filepath.IsAbs(node) {
			return "", nil, unmanaged
		}
		script := filepath.Join(filepath.Dir(cli), "node_modules", "@getpaseo", "cli", "bin", "paseo")
		info, err := os.Lstat(script)
		if err != nil || !info.Mode().IsRegular() {
			return "", nil, errors.New("expected a local npm installation of Paseo")
		}
		return node, []string{script}, nil
	default:
		return "", nil, unmanaged
	}
}
