package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/yannelli/paseo-switchboard-hub/internal/hub"
)

// Only a hub started with "start" watches this private file. Never signal a
// PID from disk or stop an unrelated listener on the configured port.
func manageLifetime(dir string) (<-chan struct{}, func(), error) {
	id := os.Getenv("SWITCHBOARD_START")
	if id == "" {
		return nil, nil, errors.New("use switchboard start")
	}
	path := filepath.Join(dir, "running")
	if err := os.WriteFile(path, []byte(id), 0600); err != nil {
		return nil, nil, err
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		tick := time.NewTicker(400 * time.Millisecond)
		defer tick.Stop()
		defer close(stop)
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if _, err := os.Stat(path); os.IsNotExist(err) {
					return
				} else if err != nil {
					fmt.Fprintln(os.Stderr, err)
					return
				}
			}
		}
	}()
	return stop, func() {
		close(done)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, err)
		}
	}, nil
}

func background(action, dir string) error {
	cfg, err := hub.ReadConfig(dir)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "running")
	if action == "stop" {
		if err = os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
		for i := 0; i < 80; i++ {
			if ln, e := net.Listen("tcp", cfg.Listen); e == nil {
				return ln.Close()
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("close the foreground hub or stop the existing service first")
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	if err = ln.Close(); err != nil {
		return err
	}
	if err = os.Remove(file); err != nil && !os.IsNotExist(err) {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	log := filepath.Join(dir, "startup.log")
	out, err := os.OpenFile(log, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	id := rand.Text()
	cmd := exec.Command(exe, "managed")
	cmd.Dir = dir
	cmd.Stderr = out
	cmd.Env = append(os.Environ(), "SWITCHBOARD_START="+id, "SWITCHBOARD_DATA="+dir)
	detach(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	for i := 0; i < 150; i++ {
		select {
		case e := <-exit:
			return errors.Join(e, fmt.Errorf("hub startup failed; see %s", log))
		case <-time.After(100 * time.Millisecond):
			b, e := os.ReadFile(file)
			if e == nil && string(b) == id {
				fmt.Println("Hub running:", cfg.URL)
				fmt.Println("To stop:", exe, "stop")
				return nil
			}
		}
	}
	return fmt.Errorf("startup unconfirmed; check %s", log)
}
