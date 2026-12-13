//go:build linux && !android

package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/tool"
)

func guestFrame(kind byte, body string) []byte {
	data := make([]byte, 5+len(body))
	data[0] = kind
	binary.BigEndian.PutUint32(data[1:], uint32(len(body)))
	copy(data[5:], body)
	return data
}

func TestGuestArtifacts(t *testing.T) {
	for _, test := range []struct {
		name, path        string
		conflict, success bool
	}{
		{"publish", "bin/result", false, true}, {"existing output", "result", true, false}, {"parent", "../outside", false, false}, {"protected path", "private", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			root, err := tool.NewRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := root.Close(); err != nil {
					t.Error(err)
				}
			}()
			root = root.Deny(filepath.Join(dir, "hint-artifacts", "private"))
			if test.conflict {
				if err := os.WriteFile(filepath.Join(dir, "hint-artifacts"), []byte("user"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			exporter := newExport(root)
			data := bytes.Join([][]byte{guestFrame('f', test.path), guestFrame('d', "result"), guestFrame('z', ""), guestFrame('x', "\x00")}, nil)
			code, err := guestResult(bytes.NewReader(data), exporter, io.Discard, io.Discard)
			if err == nil && code == 0 {
				err = exporter.publish(t.Context())
			}
			if cleanupErr := exporter.close(); cleanupErr != nil {
				t.Fatal(cleanupErr)
			}
			if (err == nil) != test.success {
				t.Fatalf("import: %v", err)
			}
			if test.success {
				b, err := os.ReadFile(filepath.Join(dir, "hint-artifacts", test.path))
				if err != nil || string(b) != "result" {
					t.Fatal(string(b), err)
				}
			}
			if test.conflict {
				b, err := os.ReadFile(filepath.Join(dir, "hint-artifacts"))
				if err != nil || string(b) != "user" {
					t.Fatal("user data changed", err)
				}
			}
			if !test.conflict && !test.success {
				if _, err := os.Stat(filepath.Join(dir, "hint-artifacts")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDockerCancelDuringPublication(t *testing.T) {
	for _, cancelAt := range []string{"first", "last"} {
		t.Run(cancelAt, func(t *testing.T) {
			root := testRoot(t)
			e := newExport(root)
			for _, name := range []string{"first", "last"} {
				if err := e.begin(name, false); err != nil {
					t.Fatal(err)
				}
				if err := e.end(); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			// Trigger cancellation inside publication, after the VM has exited.
			e.root = root.WithAccessCheck(func(path string) error {
				if filepath.Base(path) == cancelAt {
					cancel()
				} else if ctx.Err() != nil {
					t.Errorf("validated another artifact after cancellation: %s", path)
				}
				return nil
			})
			if err := e.publish(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("expected canceled publication, got %v", err)
			}
			if err := e.close(); err != nil {
				t.Fatal(err)
			}
			if entries, err := os.ReadDir(root.Dir()); err != nil || len(entries) != 0 {
				t.Fatalf("interrupted export left files: %v (%v)", entries, err)
			}
		})
	}
}

func TestDockerGuestRejectsPartialResults(t *testing.T) {
	input := append(guestFrame('f', "a"), guestFrame('d', "partial")...)
	root, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	e := newExport(root)
	if _, err := guestResult(bytes.NewReader(input), e, io.Discard, io.Discard); err == nil {
		t.Fatal("missing terminal frame accepted")
	}
	if err := e.close(); err != nil {
		t.Fatal(err)
	}
	children, err := os.ReadDir(root.Dir())
	if err != nil || len(children) != 0 {
		t.Fatal("partial artifact remains", children, err)
	}
}

func TestDockerVMFixture(t *testing.T) {
	if os.Getenv("HINT_TEST_DOCKER_VM") != "1" {
		t.Skip("requires a provisioned Linux KVM runner and preloaded busybox:hint-fixture")
	}
	root, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	private := filepath.Join(root.Dir(), "private")
	if err := os.WriteFile(private, []byte("private fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	root = root.Deny(private)
	recipe, err := os.ReadFile("testdata/dockerprobe/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root.Dir(), "Dockerfile"), recipe, 0600); err != nil {
		t.Fatal(err)
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-buildvcs=false", "-o", filepath.Join(root.Dir(), "probe"), "./testdata/dockerprobe")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Docker probe: %v: %s", err, output)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	var out, diagnostic bytes.Buffer
	command := `set -eu
 test ! -e private
 awk 'NR > 1 && $2 == "00000000" { exit 1 }' /proc/net/route
 docker build --pull=false --no-cache --network=none --build-arg BASE=busybox:hint-fixture -t hint-fixture .
 docker run --pull=never --rm --network=none hint-fixture > "$HINT_ARTIFACTS/result"`
	code, err := Docker(ctx, root, command, &out, &diagnostic)
	if err != nil || code != 0 {
		t.Fatalf("VM: %v exit %d: %s %s", err, code, out.String(), diagnostic.String())
	}
	result, err := os.ReadFile(filepath.Join(root.Dir(), "hint-artifacts", "result"))
	if err != nil || string(result) != "run verified\n" {
		t.Fatalf("export %q: %v", result, err)
	}
}

func TestReplacedDockerStagingDirectory(t *testing.T) {
	project := t.TempDir()
	root, err := tool.NewRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	e := newExport(root)
	if err := e.begin("result", false); err != nil {
		t.Fatal(err)
	}
	if err := e.end(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.temp, filepath.Join(project, "moved")); err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(project, filepath.Base(e.temp))
	if err := os.Mkdir(replacement, 0700); err != nil {
		t.Fatal(err)
	}
	if err := e.publish(t.Context()); err == nil {
		t.Fatal("published a different directory")
	}
	if err := e.close(); err == nil {
		t.Fatal("missing cleanup diagnostic")
	}
	if _, err := os.Stat(replacement); err != nil {
		t.Fatal("removed replacement", err)
	}
}

func TestDockerVMCancel(t *testing.T) {
	if os.Getenv("HINT_TEST_DOCKER_VM") != "1" {
		t.Skip("requires a provisioned Linux KVM runner")
	}
	for _, test := range []struct {
		name string
		want error
	}{
		{"cancel", context.Canceled},
		{"timeout", context.DeadlineExceeded},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := testRoot(t)
			job, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
			defer cancel()
			reader, writer := io.Pipe()
			defer func() { _ = reader.Close() }()
			done := make(chan error, 1)
			var diagnostic bytes.Buffer
			go func() {
				_, err := Docker(job, root, `set -eu
docker run -d --network=none --name hint-cancel busybox:hint-fixture sleep 240 >/dev/null
test "$(docker inspect --format '{{.State.Running}}' hint-cancel)" = true
echo partial > "$HINT_ARTIFACTS/result"
echo ready
sleep 240`, writer, &diagnostic)
				_ = writer.CloseWithError(err)
				done <- err
			}()
			line, readErr := bufio.NewReader(reader).ReadString('\n')
			if errors.Is(test.want, context.Canceled) {
				cancel()
			}
			err := <-done
			if readErr != nil || line != "ready\n" || !errors.Is(err, test.want) {
				t.Fatalf("stop detached container: %q, read %v, job %v (%s)", line, readErr, err, diagnostic.String())
			}
			// The wait status belongs to the original QEMU process that owns the guest.
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ProcessState == nil || exit.Pid() <= 0 {
				t.Fatalf("missing QEMU wait result: %v", err)
			}
			if status, ok := exit.Sys().(syscall.WaitStatus); !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
				t.Fatalf("QEMU %d was not killed: %v", exit.Pid(), exit)
			}
			if paths, err := os.ReadDir(root.Dir()); err != nil || len(paths) != 0 {
				t.Fatalf("unexpected workspace effects: %v (%v)", paths, err)
			}
		})
	}
}
