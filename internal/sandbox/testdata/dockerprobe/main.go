// Command dockerprobe checks the build and runtime namespaces without sending packets.
package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "expected build or run")
		os.Exit(2)
	}
	stage := os.Args[1]
	interfaces, err := net.Interfaces()
	if err == nil {
		err = check(stage, "/", interfaces)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", stage, err)
		os.Exit(1)
	}
	fmt.Println(stage, "verified")
}

func check(stage, root string, interfaces []net.Interface) error {
	if len(interfaces) != 1 || interfaces[0].Name != "lo" || interfaces[0].Flags&net.FlagLoopback == 0 {
		return errors.New("expected only the loopback interface")
	}
	if _, err := os.Stat(filepath.Join(root, "input/Dockerfile")); err != nil {
		return err
	}
	for _, path := range []string{"input/private", "run/docker.sock", "root/.docker/config.json"} {
		_, err := os.Lstat(filepath.Join(root, path))
		if err == nil {
			return fmt.Errorf("unexpected file %s", path)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("check %s: %w", path, err)
		}
	}
	// A successful run must also prove that the build step ran in this image.
	marker := filepath.Join(root, "build-verified")
	switch stage {
	case "build":
		return os.WriteFile(marker, []byte("ok"), 0600)
	case "run":
		b, err := os.ReadFile(marker)
		if err != nil {
			return err
		}
		if string(b) != "ok" {
			return errors.New("invalid build verification marker")
		}
		return nil
	default:
		return errors.New("expected build or run")
	}
}
