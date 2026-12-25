package edge

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func Tunnel(args []string) error {
	if len(args) != 1 {
		return errors.New("provide the path to a private Cloudflare token file")
	}
	path, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 16384 ||
		runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return errors.New("use a nonempty private token file (chmod 600 on Linux and macOS)")
	}
	if os.Getenv("TUNNEL_TOKEN") != "" || os.Getenv("TUNNEL_TOKEN_FILE") != "" {
		return errors.New("unset TUNNEL_TOKEN and TUNNEL_TOKEN_FILE before using a token file")
	}
	cmd := exec.Command("cloudflared", "tunnel", "--no-autoupdate", "run", "--token-file", path)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}
