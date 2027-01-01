package main

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

// TestOfflineRelay runs the controller and relay together in the Linux Go test job.
func TestOfflineRelay(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("The benchmark launcher runs on Linux.")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			t.Fatal(err)
		}
		t.Skip("The offline benchmark controls require Python 3.11 or newer.")
	}
	// Include the controller sources in the Go test cache inputs.
	for _, name := range []string{
		"arm_runtime.py", "dispatch_queue.py", "fixture.py", "forwarding.py", "hub.py", "replay.py",
		"stream_diag_v1.py", "test_arm_runtime.py", "test_dispatch_queue.py", "test_forwarding.py", "test_replay.py",
	} {
		if _, err := os.ReadFile(name); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(python, "-B", "-m", "unittest", "-v",
		"test_arm_runtime", "test_dispatch_queue", "test_forwarding", "test_replay")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("offline relay controls failed: %v\n%s", err, out)
	}
}
