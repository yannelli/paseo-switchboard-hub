package main

import (
	"slices"
	"testing"
)

func TestTerminalDestination(t *testing.T) {
	for _, host := range []string{"-Ffile", "x -A", "name@-host", "x;echo", "user@example\n", "a/b", "user@host:22", ""} {
		if _, err := sshArgs(host, ""); err == nil {
			t.Fatal(host)
		}
	}
	if _, err := sshArgs("box", "status; other"); err == nil {
		t.Fatal("accepted arbitrary CLI")
	}
	args, err := sshArgs("me@box", "manage")
	if err != nil || !slices.Equal(args[len(args)-5:], []string{"-t", "--", "me@box", "switchboard", "manage"}) ||
		!slices.Contains(args, "StrictHostKeyChecking=yes") || !slices.Contains(args, "ForwardAgent=no") {
		t.Fatal(args, err)
	}
}
