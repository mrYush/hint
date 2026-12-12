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
	"path/filepath"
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
				err = exporter.publish()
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
	recipe := `FROM busybox:hint-fixture
COPY . /input/
RUN test -f /input/Dockerfile && test ! -e /input/private && test ! -e /run/docker.sock && test ! -e /root/.docker/config.json
`
	err = os.WriteFile(filepath.Join(root.Dir(), "Dockerfile"), []byte(recipe), 0600)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	var out, diagnostic bytes.Buffer
	command := `set -eu
 test ! -e private
 awk 'NR > 1 && $2 == "00000000" { exit 1 }' /proc/net/route
 docker build --pull=false --network=none -t hint-fixture .
 docker run --rm --network=none hint-fixture sh -ec 'test ! -e /input/private; test ! -e /run/docker.sock; echo verified' > "$HINT_ARTIFACTS/result"`
	code, err := Docker(ctx, root, command, &out, &diagnostic)
	if err != nil || code != 0 {
		t.Fatalf("VM: %v exit %d: %s %s", err, code, out.String(), diagnostic.String())
	}
	result, err := os.ReadFile(filepath.Join(root.Dir(), "hint-artifacts", "result"))
	if err != nil || string(result) != "verified\n" {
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
	if err := e.publish(); err == nil {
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
	root, err := tool.NewRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	deadline, stop := context.WithTimeout(t.Context(), 3*time.Minute)
	defer stop()
	job, cancel := context.WithCancel(deadline)
	defer cancel()
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	done := make(chan error, 1)
	var diagnostic bytes.Buffer
	go func() {
		_, err := Docker(job, root, `set -eu
docker run -d --name hint-cancel busybox:hint-fixture sleep 120 >/dev/null
echo ready
sleep 120`, writer, &diagnostic)
		_ = writer.CloseWithError(err)
		done <- err
	}()
	line, readErr := bufio.NewReader(reader).ReadString('\n')
	cancel()
	if err := <-done; readErr != nil || line != "ready\n" || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel detached container: %q, read %v, job %v (%s)", line, readErr, err, diagnostic.String())
	}
	diagnostic.Reset()
	code, err := Docker(deadline, root, `set -eu
docker info >/dev/null
test -z "$(docker ps -aq --filter name=hint-cancel)"`, io.Discard, &diagnostic)
	if err != nil || code != 0 {
		t.Fatalf("next VM: exit %d: %v (%s)", code, err, diagnostic.String())
	}
	paths, err := os.ReadDir(root.Dir())
	if err != nil || len(paths) != 0 {
		t.Fatalf("unexpected workspace effects: %v (%v)", paths, err)
	}
}
