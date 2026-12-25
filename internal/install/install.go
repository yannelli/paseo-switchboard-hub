// Package install guides a local Switchboard installation from an extracted kit.
package install

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yannelli/paseo-switchboard-hub/internal/edge"
)

type wizard struct {
	root, exe string
	in        io.Reader
	out       io.Writer
	run       func(*exec.Cmd) error
	checkPort func(string) error
}

func Run(root string) error {
	if !filepath.IsAbs(root) {
		return errors.New("provide the absolute path to the extracted Switchboard kit")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	w := wizard{root: root, exe: exe, in: os.Stdin, out: os.Stdout, run: (*exec.Cmd).Run, checkPort: checkPort}
	return w.start()
}

func (w *wizard) start() error {
	role, err := w.ask(`Switchboard
  1  Install a server
  2  Manage a server
  3  Install the Paseo plugin
  4  Browser, iOS and macOS
  5  Owner SSH terminal
  6  Upgrade the Paseo plugin
  0  Exit
Choose a role`, "")
	if err != nil {
		return err
	}
	switch role {
	case "0":
		return nil
	case "1", "2":
		kind, err := w.ask("1  Native\n2  Docker Compose\n3  Proxmox LXC\nServer type", "")
		if err != nil {
			return err
		}
		switch kind {
		case "1":
			return w.native(role == "2")
		case "2":
			return w.compose(role == "2")
		case "3":
			return w.proxmox(role == "2")
		}
	case "3", "6":
		return w.plugin(role == "6")
	case "4":
		fmt.Fprintln(w.out, `Open the hub's HTTPS URL in your browser. No local server is needed.
iPhone or iPad: In Safari choose Share → Add to Home Screen.
macOS Sonoma or later: In Safari choose File → Add to Dock.
Launch the installed app before pairing. Each browser or app pairs separately.
In Paseo, open Network → Manage hub → Pair device. Scan or enter the code.
Allow all connects immediately. In strict mode, match fingerprints and approve in Paseo.`)
		return nil
	case "5":
		return w.exec(w.exe, "terminal")
	}
	return errors.New("choose a listed number")
}

func (w *wizard) ask(label, fallback string) (string, error) {
	if fallback != "" {
		label += " [" + fallback + "]"
	}
	fmt.Fprint(w.out, label+": ")
	// Do not read ahead: the next line may belong to an interactive child.
	var line strings.Builder
	var b [1]byte
	for line.Len() < 1024 {
		_, err := io.ReadFull(w.in, b[:])
		if err != nil && !(err == io.EOF && line.Len() != 0) {
			return "", fmt.Errorf("read answer: %w", err)
		}
		if err == io.EOF || b[0] == '\n' {
			return cmp.Or(strings.TrimSpace(line.String()), fallback), nil
		}
		line.WriteByte(b[0])
	}
	return "", errors.New("answer is too long")
}

func (w *wizard) confirm(label string) (bool, error) {
	s, err := w.ask(label+" (y/N)", "")
	return strings.EqualFold(s, "y") || strings.EqualFold(s, "yes"), err
}

func (w *wizard) action(extra ...string) (string, error) {
	actions := append([]string{"manage", "status", "backup"}, extra...)
	for i, name := range actions {
		fmt.Fprintf(w.out, "%d  %s\n", i+1, name)
	}
	answer, err := w.ask("Action", "")
	if err != nil {
		return "", err
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(actions) {
		return "", errors.New("choose a listed action")
	}
	return actions[n-1], nil
}

func (w *wizard) access() (string, error) {
	choice, err := w.ask("1  Allow all: paired devices get all projects, agent prompts and remote controls\n2  Strict mode: approve devices and grant access\nAccess", "1")
	if err != nil {
		return "", err
	}
	switch choice {
	case "1":
		return "--strict=false", nil
	case "2":
		return "--strict=true", nil
	default:
		return "", errors.New("choose 1 or 2 for access")
	}
}

func (w *wizard) origin(upstream string) (string, error) {
	s, err := w.ask("Public URL (https://hub.example.com)", "")
	if err != nil {
		return "", err
	}
	s = strings.TrimSuffix(s, "/")
	_, err = edge.Endpoint(s, upstream)
	return s, err
}

func (w *wizard) call(c *exec.Cmd) error {
	if c.Stdout == nil {
		c.Stdout = w.out
	}
	c.Stderr = os.Stderr
	if err := w.run(c); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(c.Args, " "), err)
	}
	return nil
}

func (w *wizard) exec(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdin = w.in
	return w.call(c)
}

func (w *wizard) output(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	var b strings.Builder
	c.Stdout = &b
	err := w.call(c)
	return strings.TrimSpace(b.String()), err
}
