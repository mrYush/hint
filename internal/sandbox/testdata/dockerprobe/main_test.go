package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestDockerProbe(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "input"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "input/Dockerfile"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	lo := net.Interface{Name: "lo", Flags: net.FlagLoopback}
	offline := []net.Interface{lo}
	if err := check("run", root, offline); err == nil {
		t.Fatal("run accepted an image without a successful build check")
	}
	for _, stage := range []string{"build", "run"} {
		for _, invalid := range [][]net.Interface{nil, {{Name: "lo"}}, {lo, {Name: "eth0"}}} {
			if err := check(stage, root, invalid); err == nil {
				t.Fatalf("%s accepted interfaces %v", stage, invalid)
			}
		}
		if err := check(stage, root, offline); err != nil {
			t.Fatalf("%s with loopback only: %v", stage, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "input/private"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"build", "run"} {
		if err := check(stage, root, offline); err == nil {
			t.Fatalf("%s accepted a private file", stage)
		}
	}
}
