//go:build hint_mount && (darwin || windows)

// Command hint-shell-mount mounts a core-owned filesystem over inherited pipes.
package main

import (
	"errors"
	"fmt"
	"io"
	"net/rpc"
	"os"
)

type pipes struct {
	io.ReadCloser
	io.Writer
}

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	if os.Args[1] == "run" {
		os.Exit(launch(os.Args[2:]))
	}
	if len(os.Args) < 4 || os.Args[1] != "mount" {
		os.Exit(2)
	}
	client := rpc.NewClient(pipes{os.Stdin, os.Stdout})
	stop := make(chan struct{})
	go func() {
		// Either a release request or EOF from the owning core ends the mount.
		var reply bool
		_ = client.Call("Lifetime.Wait", true, &reply)
		close(stop)
	}()
	if err := mountVolume(os.Args[2:], client, stop); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := client.Close(); err != nil && !errors.Is(err, rpc.ErrShutdown) && !errors.Is(err, io.EOF) {
		fmt.Fprintln(os.Stderr, err)
	}
}
