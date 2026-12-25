package install

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var composeFiles = []string{"compose.yaml", "Dockerfile", ".dockerignore"}

func (p *project) deploy(update bool) (err error) {
	attempted := false
	if digest := os.Getenv("SWITCHBOARD_DOWNLOAD_SHA256"); digest != "" {
		var tools string
		tools, err = toolsDir()
		if err != nil {
			return err
		}
		if strings.ContainsAny(tools, ",\r\n") {
			return errors.New("use a home path without commas or newlines for Compose")
		}
		if err = privateDir(tools); err != nil {
			return err
		}
		p.sourceDir, err = os.MkdirTemp(tools, "compose-"+p.name+"-")
		if err != nil {
			return err
		}
		defer func() {
			if !attempted {
				err = errors.Join(err, os.RemoveAll(p.sourceDir))
			}
		}()
		if err = stageCompose(p.root, p.sourceDir, digest); err != nil {
			return fmt.Errorf("prepare Docker sources: %w", err)
		}
		if update {
			if err = p.verifyOriginal(); err != nil {
				return err
			}
		}
	}
	if err = p.checkConfig(); err != nil {
		return err
	}
	args := []string{"up", "-d", "--build"}
	if !update {
		args = append(args, "--no-recreate")
	} else {
		if !p.running {
			if err = p.invoke("start", "switchboard"); err != nil {
				return err
			}
		}
		if err = p.invoke("exec", "-T", "switchboard", "switchboard", "backup"); err != nil {
			return err
		}
		if p.sourceDir != "" {
			// Even a same-image repair must refresh the source labels.
			args = append(args, "--force-recreate")
		}
	}
	// A failed up can still have created a container referencing these files.
	attempted = true
	if p.sourceDir != "" {
		fmt.Fprintln(p.out, "Keep these Compose sources:", p.sourceDir)
	}
	return p.invoke(append(args, "switchboard")...)
}

func (p *project) verifyOriginal() error {
	source := p.labels["com.docker.compose.project.config_files"]
	if !filepath.IsAbs(source) || filepath.Clean(source) != source || filepath.Base(source) != "compose.yaml" || strings.ContainsAny(source, ",\r\n") {
		return errors.New("cannot verify the original Compose path; review the project before updating")
	}
	for _, name := range composeFiles {
		path := filepath.Join(filepath.Dir(source), name)
		expected, err := os.ReadFile(filepath.Join(p.sourceDir, name))
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return fmt.Errorf("cannot verify original Compose files; stop for review: %w", err)
		}
		if !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
			return fmt.Errorf("nonstandard Compose file: %s; preserve the original project", path)
		}
		original, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(original, expected) {
			return fmt.Errorf("nonstandard Compose file: %s; preserve the original project", path)
		}
	}
	var hash strings.Builder
	cmd := p.command("config", "--hash", "switchboard")
	cmd.Stdout = &hash
	if err := p.call(cmd); err != nil {
		return err
	}
	if strings.TrimSpace(hash.String()) != "switchboard "+p.labels["com.docker.compose.config-hash"] {
		return errors.New("custom Compose settings; preserve the original project")
	}
	return nil
}

// Recheck the download and take only the stock build inputs directly from it.
// The extracted kit may have changed while the wizard was open.
func stageCompose(root, dst, digest string) error {
	file, err := os.Open(filepath.Join(filepath.Dir(root), "switchboard-setup.zip"))
	if err != nil {
		return err
	}
	defer file.Close()
	h := sha256.New()
	size, err := io.Copy(h, file)
	if err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != digest {
		return errors.New("setup ZIP checksum mismatch")
	}
	kit, err := zip.NewReader(file, size)
	if err != nil {
		return err
	}
	for _, name := range append(composeFiles, "docker/data/.keep", "dist/linux-amd64/switchboard", "dist/linux-arm64/switchboard") {
		path := filepath.Join(dst, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := extractInput(kit, name, path); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func extractInput(kit fs.FS, name, path string) error {
	in, err := kit.Open("switchboard/" + name)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || (info.Size() == 0 && name != "docker/data/.keep") {
		return errors.New("expected a stock build input")
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil && strings.HasPrefix(name, "dist/") {
		// Docker runs as UID 65532, even when the download stripped Unix modes.
		err = out.Chmod(0755)
	}
	return errors.Join(err, out.Close())
}
