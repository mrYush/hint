// Command shellprobe exercises the permissions inherited by a workspace executable.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "expected a probe action")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(action string) error {
	switch action {
	case "ping":
		fmt.Println("child-ok")
		return nil
	case "check", "child":
		if err := inspect(action); err != nil {
			return err
		}
		if action == "child" {
			return nil
		}
		return child("child")
	case "live":
		// The host supplies the reply only after it observes the closed output file.
		if err := os.WriteFile("generated", []byte("first edit"), 0600); err != nil {
			return err
		}
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			reply, err := os.ReadFile("editor-reply")
			if err == nil && string(reply) == "seen" {
				return errors.New("fixture failed after the editor observed the write")
			}
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			time.Sleep(25 * time.Millisecond)
		}
		return errors.New("timed out waiting for the editor")
	case "wait":
		return child("wait-child")
	case "wait-child":
		// Publish both live PIDs in one rename so the controller can cancel immediately.
		ids := fmt.Sprintf("%d %d", os.Getppid(), os.Getpid())
		if err := os.WriteFile("pids.tmp", []byte(ids), 0600); err != nil {
			return err
		}
		if err := os.Rename("pids.tmp", "pids"); err != nil {
			return err
		}
		time.Sleep(45 * time.Second)
		return errors.New("process outlived the cancellation fixture")
	default:
		return fmt.Errorf("unknown probe action %q", action)
	}
}

func child(action string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, action)
	if action == "wait-child" {
		separateProcessGroup(cmd)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func inspect(role string) error {
	input, err := os.ReadFile("allowed")
	if err != nil {
		return err
	}
	outside, err := os.ReadFile("outside-path")
	if err != nil {
		return err
	}
	for _, path := range []string{"private", string(outside)} {
		if _, err := os.ReadFile(path); err == nil {
			return fmt.Errorf("%s read protected file %q", role, path)
		}
		if err := os.WriteFile(path, []byte("changed"), 0600); err == nil {
			return fmt.Errorf("%s wrote protected file %q", role, path)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(string(outside)), "created"), input, 0600); err == nil {
		return fmt.Errorf("%s created a file outside the workspace", role)
	}
	endpoint, err := os.ReadFile("endpoint")
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp4", string(endpoint), time.Second)
	if err == nil {
		return errors.Join(fmt.Errorf("%s reached host listener", role), conn.Close())
	}
	return os.WriteFile(role+".result", input, 0600)
}
