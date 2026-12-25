package install

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const startKey = "SWITCHBOARD_UPDATER_START"

func (w *worker) started() error {
	id := os.Getenv(startKey)
	if id == "" {
		return nil
	}
	if !jobID.MatchString(id) {
		return unmanaged
	}
	// A private per-launch marker avoids PID files and cannot stop another process.
	f, err := os.OpenFile(filepath.Join(w.tools, "ready-"+id), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

func (w *worker) background() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.CreateTemp(w.tools, "plugin-updates-*.log")
	if err != nil {
		return err
	}
	defer log.Close()
	id := rand.Text()
	ready := filepath.Join(w.tools, "ready-"+id)
	cmd := exec.Command(exe, "updates", "run")
	cmd.Dir = w.tools
	cmd.Env = append(os.Environ(), startKey+"="+id)
	cmd.Stdout, cmd.Stderr = log, log
	detachUpdater(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	exit := make(chan error, 1)
	go func() { exit <- cmd.Wait() }()
	for i := 0; i < 250; i++ {
		select {
		case e := <-exit:
			return errors.Join(e, fmt.Errorf("updater stopped; check %s", log.Name()))
		case <-time.After(100 * time.Millisecond):
			if err = os.Remove(ready); err == nil {
				fmt.Println("Updater running for this session. Log:", log.Name())
				fmt.Println("Run setup option 11 after restart or option 12 to disable.")
				return nil
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}
	return fmt.Errorf("updater startup unconfirmed; check %s", log.Name())
}
