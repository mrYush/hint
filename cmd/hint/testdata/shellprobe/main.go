// Command shellprobe exercises the permissions inherited by a workspace executable.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		if err := writeScratch(); err != nil {
			return err
		}
		// The host supplies the reply only after it observes the closed output file.
		if err := os.WriteFile("generated", []byte("first edit"), 0600); err != nil {
			return err
		}
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); {
			reply, err := os.ReadFile("editor-reply")
			if err == nil && string(reply) == "seen" {
				if _, err := os.ReadFile("late-private"); err == nil {
					return errors.New("late private file was exposed")
				}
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

// Leave ordinary temporary files in place across a complete editor round trip.
// The host checks both the live project and the final published files.
func writeScratch() error {
	var names []string
	switch runtime.GOOS {
	case "darwin":
		names = []string{"HOME", "TMPDIR"}
	case "windows":
		names = []string{"USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP"}
	}
	for _, name := range names {
		dir := os.Getenv(name)
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("%s must be an absolute path", name)
		}
		f, err := os.CreateTemp(dir, "hint-private-scratch-"+name+"-*")
		if err != nil {
			return fmt.Errorf("create scratch file in %s: %w", name, err)
		}
		_, err = f.WriteString("private temporary data")
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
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
	private, err := os.ReadFile("protected-path")
	if err != nil {
		return err
	}
	for _, name := range []string{"private", ".env"} {
		if _, err := os.ReadFile(name); err == nil {
			return fmt.Errorf("%s read protected name %q", role, name)
		}
	}
	for _, path := range []string{string(private), string(outside)} {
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
	for protocol, file := range map[string]string{"tcp4": "endpoint", "tcp6": "endpoint6", "udp4": "datagram"} {
		endpoint, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		conn, err := net.DialTimeout(protocol, string(endpoint), time.Second)
		if err != nil {
			continue
		}
		if protocol != "udp4" {
			return errors.Join(fmt.Errorf("%s reached host %s listener", role, protocol), conn.Close())
		}
		// UDP send success does not imply delivery. The host checks its receive queue.
		_, _ = conn.Write([]byte(role))
		if err := conn.Close(); err != nil {
			return err
		}
	}
	return os.WriteFile(role+".result", input, 0600)
}
