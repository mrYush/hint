//go:build linux && !android

package sandbox

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/unix"
)

const dockerImage = "/usr/local/share/hint/sandbox/docker.qcow2"
const qemu = "/usr/bin/qemu-system-x86_64"

func dockerDependencies() error {
	if runtime.GOARCH != "amd64" {
		return unavailable("Docker VM requires Linux x86-64")
	}
	if _, err := exec.LookPath(qemu); err != nil {
		return unavailable("install QEMU on the core host")
	}
	if err := unix.Access("/dev/kvm", unix.R_OK|unix.W_OK); err != nil {
		return unavailable("Docker VM requires KVM access")
	}
	st, err := os.Stat(dockerImage)
	if err != nil || !st.Mode().IsRegular() {
		return unavailable("install the prepared Docker VM image at " + dockerImage)
	}
	return nil
}

// Docker runs a command inside a fresh offline virtual machine, and publishes completed artifacts.
func Docker(ctx context.Context, root tool.Root, script string, stdout, stderr io.Writer) (exit int, resultErr error) {
	if err := dockerDependencies(); err != nil {
		return -1, err
	}
	m, err := newMirror(ctx, root)
	if err != nil {
		return -1, err
	}
	view := m.job.root.Dir()
	defer func() { resultErr = errors.Join(resultErr, m.close()) }()
	tmp, err := os.MkdirTemp("/tmp", "hint-vm-")
	if err != nil {
		return -1, err
	}
	defer func() { resultErr = errors.Join(resultErr, os.RemoveAll(tmp)) }()
	request := filepath.Join(tmp, "command")
	if err := os.WriteFile(request, []byte(script), 0600); err != nil {
		return -1, err
	}
	// The only host export is the filtered, read-only workspace. The guest has
	// no network card and never receives a host socket or writable host mount.
	// Use a write-only chardev: the stdio backend disconnects the virtio
	// port on stdin EOF when the core runs QEMU non-interactively.
	args := []string{"-nodefaults", "-no-user-config", "-display", "none", "-monitor", "none", "-serial", "none", "-nic", "none", "-no-reboot", "-machine", "accel=kvm", "-m", "1024", "-smp", "2",
		"-drive", "if=virtio,format=qcow2,snapshot=on,file=" + dockerImage,
		"-virtfs", "local,path=" + view + ",mount_tag=hintinput,security_model=none,readonly=on",
		"-fw_cfg", "name=opt/hint/command,file=" + request,
		"-device", "virtio-serial-pci", "-chardev", "file,id=hint,path=/dev/stdout", "-device", "virtserialport,chardev=hint,name=hint.job"}
	job, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(job, qemu, args...)
	cmd.Dir = tmp
	cmd.Env = []string{"TMPDIR=" + tmp, "HOME=" + tmp, "PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	// QEMU copies diagnostics concurrently with the guest protocol reader.
	diagnostic := tool.NewBoundedBuffer(8192)
	cmd.Stderr = diagnostic
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	if err = cmd.Start(); err != nil {
		return -1, errors.Join(err, pipe.Close())
	}
	exporter := newExport(root)
	defer func() { resultErr = errors.Join(resultErr, exporter.close()) }()
	exit, err = guestResult(pipe, exporter, stdout, stderr)
	if err != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if diagnostic.Len() != 0 {
		_, writeErr := io.WriteString(stderr, diagnostic.String())
		waitErr = errors.Join(waitErr, writeErr)
	}
	if stopErr := errors.Join(ctx.Err(), err, waitErr); stopErr != nil {
		return -1, fmt.Errorf("Docker VM stopped: %w", stopErr)
	}
	if exit == 0 && exporter.temp != "" {
		if err := exporter.publish(ctx); err != nil {
			return -1, fmt.Errorf("Docker artifact import: %w", err)
		}
		if _, err := fmt.Fprintln(stdout, "Artifacts: hint-artifacts/"); err != nil {
			return -1, err
		}
	}
	return exit, nil
}

// The guest is untrusted. Frames have a one-byte kind and a big-endian size.
// A successful command is published only after an exit frame, EOF and QEMU exit.
func guestResult(r io.Reader, e *artifactExport, stdout, stderr io.Writer) (int, error) {
	var header [5]byte
	buf := make([]byte, 64<<10)
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return -1, fmt.Errorf("guest response: %w", err)
		}
		size := binary.BigEndian.Uint32(header[1:])
		if size > uint32(len(buf)) {
			return -1, errors.New("oversized guest frame")
		}
		body := buf[:size]
		if _, err := io.ReadFull(r, body); err != nil {
			return -1, err
		}
		var err error
		switch header[0] {
		case 'o':
			_, err = stdout.Write(body)
		case 'e':
			_, err = stderr.Write(body)
		case 'f', 'F':
			err = e.begin(string(body), header[0] == 'F')
		case 'd':
			err = e.write(body)
		case 'z':
			if size != 0 || e.file == nil {
				return -1, errors.New("invalid artifact end")
			}
			err = e.end()
		case 'x':
			if size != 1 || e.file != nil {
				return -1, errors.New("invalid guest exit")
			}
			code := int(body[0])
			if _, err := io.ReadFull(r, header[:1]); !errors.Is(err, io.EOF) {
				return -1, errors.New("unexpected data after guest exit")
			}
			return code, nil
		default:
			return -1, errors.New("unknown guest frame")
		}
		if err != nil {
			return -1, err
		}
	}
}

type artifactExport struct {
	root      tool.Root
	dir, file *os.File
	stage     *os.Root
	temp      string
	paths     []string
	bytes     int
}

func newExport(root tool.Root) *artifactExport { return &artifactExport{root: root} }

func (e *artifactExport) begin(name string, executable bool) error {
	if e.file != nil || len(e.paths) >= 4096 || len(name) > 4096 || !filepath.IsLocal(name) || filepath.Clean(name) != name || strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
		return errors.New("invalid artifact path or count")
	}
	if err := e.check(name); err != nil {
		return err
	}
	if e.stage == nil {
		var err error
		e.dir, err = e.root.Open(e.root.Dir())
		if err != nil {
			return err
		}
		parent := fmt.Sprintf("/proc/self/fd/%d", e.dir.Fd())
		e.temp, err = os.MkdirTemp(parent, ".hint-export-")
		if err != nil {
			return err
		}
		e.stage, err = os.OpenRoot(e.temp)
		if err != nil {
			return err
		}
	}
	if err := e.stage.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return err
	}
	mode := os.FileMode(0600)
	if executable {
		mode = 0700
	}
	file, err := e.stage.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	e.file = file
	e.paths = append(e.paths, name)
	return nil
}

func (e *artifactExport) check(name string) error {
	path, err := e.root.ResolveExact(filepath.Join("hint-artifacts", name))
	if err != nil {
		return err
	}
	// Stat also invokes the selected session's current workspace authority.
	if _, err := e.root.Stat(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (e *artifactExport) write(data []byte) error {
	if e.file == nil || len(data) > 64<<20-e.bytes {
		return errors.New("invalid or oversized artifact data")
	}
	n, err := e.file.Write(data)
	e.bytes += n
	return err
}
func (e *artifactExport) end() error { err := e.file.Close(); e.file = nil; return err }

// checkStage verifies that the name to publish or remove still identifies our staging directory.
func (e *artifactExport) checkStage() error {
	original, err := e.stage.Stat(".")
	if err != nil {
		return err
	}
	current, err := os.Lstat(e.temp)
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return errors.New("artifact staging directory changed")
	}
	return nil
}

func (e *artifactExport) publish(ctx context.Context) error {
	for _, path := range e.paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := e.check(path); err != nil {
			return err
		}
	}
	if err := e.checkStage(); err != nil {
		return err
	}
	// Cancellation during the last grant check still discards the entire export.
	if err := ctx.Err(); err != nil {
		return err
	}
	fd := int(e.dir.Fd())
	if err := unix.Renameat2(fd, filepath.Base(e.temp), fd, "hint-artifacts", unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	e.temp = ""
	return nil
}
func (e *artifactExport) close() error {
	var err error
	if e.file != nil {
		err = e.end()
	}
	if e.stage != nil {
		if e.temp != "" {
			if checkErr := e.checkStage(); checkErr != nil {
				err = errors.Join(err, checkErr)
			} else {
				err = errors.Join(err, os.RemoveAll(e.temp))
			}
		}
		err = errors.Join(err, e.stage.Close())
	} else if e.temp != "" {
		err = errors.Join(err, os.Remove(e.temp))
	}
	if e.dir != nil {
		err = errors.Join(err, e.dir.Close())
	}
	return err
}
