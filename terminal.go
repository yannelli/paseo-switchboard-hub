package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"
)

var destination = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]{0,63}@)?[A-Za-z0-9][A-Za-z0-9_.-]{0,252}$`)

func sshArgs(host, operation string) ([]string, error) {
	if !destination.MatchString(host) {
		return nil, errors.New("use an SSH host alias or user@hostname")
	}
	args := []string{"-o", "ForwardAgent=no", "-o", "ClearAllForwardings=yes", "-o", "StrictHostKeyChecking=yes", "-o", "RemoteCommand=none", "-o", "ForwardX11=no"}
	if operation == "" || operation == "manage" {
		args = append(args, "-t")
	}
	args = append(args, "--", host)
	if operation != "" {
		if !slices.Contains([]string{"status", "manage", "backup", "pair", "version"}, operation) {
			return nil, errors.New("choose status, manage, backup, pair or version")
		}
		args = append(args, "switchboard", operation)
	}
	return args, nil
}

// Only invoked by the local operator. Neither an agent alias nor a hub profile is an SSH destination.
func terminal(mode string, args []string) error {
	if !term.IsTerminal(os.Stdin.Fd()) {
		return errors.New("open an interactive terminal first")
	}
	input := bufio.NewReader(os.Stdin)
	if mode == "terminal" && len(args) == 0 {
		fmt.Print("SSH alias or user@hostname: ")
		host, err := input.ReadString('\n')
		if err != nil {
			return err
		}
		args = []string{strings.TrimSpace(host)}
	}
	var operation string
	if mode == "cli" {
		if len(args) != 2 {
			return errors.New("use switchboard cli HOST status|manage|backup|pair|version")
		}
		operation = args[1]
		if operation == "" {
			return errors.New("choose a hub command")
		}
	} else if len(args) != 1 {
		return errors.New("use switchboard terminal HOST")
	}
	flags, err := sshArgs(args[0], operation)
	if err != nil {
		return err
	}
	fmt.Printf("Open SSH to %s with your local SSH settings? [y/N] ", args[0])
	answer, err := input.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(answer), "y") {
		return nil
	}
	cmd := exec.Command("ssh", flags...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
