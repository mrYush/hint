//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mrYush/hint/internal/tool"
)

const maxFiles = 100000
const maxBytes = 2 << 30
const workspaceStatus = "Shell network blocked. Filtered copy. Edits sync to the project without undo, even on failure. Deletions stay in the copy."

type version struct {
	Digest [sha256.Size]byte
	Kind   byte
	Exec   bool
}

type manifest map[string]version

// A job never receives the original path as a writable directory.
type mirror struct {
	host, job *tree
	base      manifest
	dir       string
}

func projectAllowed(project, home string) bool {
	inside := func(a, b string) bool { rel, err := filepath.Rel(a, b); return err == nil && filepath.IsLocal(rel) }
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil || home == "" || inside(project, os.TempDir()) || inside(project, tmp) || inside(project, home) || filepath.Dir(project) == project {
		return false
	}
	if inside(home, project) {
		rel, _ := filepath.Rel(home, project)
		for _, p := range strings.Split(rel, string(filepath.Separator)) {
			if strings.HasPrefix(p, ".") {
				return false
			}
		}
	}
	roots := []string{"/etc", "/proc", "/sys", "/dev", "/run", "/usr", "/lib", "/lib64", "/bin", "/sbin", "/boot", "/var/lib", "/var/run", "/var/log", "/var/cache"}
	switch runtime.GOOS {
	case "darwin":
		roots = append(roots, "/System", "/Library", "/Applications", "/private/etc", "/private/var/db", "/opt/homebrew", filepath.Join(home, "Library"))
	case "windows":
		vol := filepath.VolumeName(project)
		if strings.HasPrefix(vol, "\\\\") {
			return false
		}
		roots = []string{os.Getenv("SystemRoot"), os.Getenv("ProgramFiles"), os.Getenv("ProgramData"), filepath.Join(home, "AppData", "Roaming")}
	}
	for _, system := range roots {
		if system != "" && (inside(project, system) || inside(system, project)) {
			return false
		}
	}
	return true
}

func newMirror(ctx context.Context, root tool.Root) (*mirror, error) {
	home, err := os.UserHomeDir()
	if err != nil || !projectAllowed(root.Dir(), home) {
		return nil, unavailable("choose a project outside home, system and credential-store roots")
	}
	host, err := pin(ctx, root)
	if err != nil {
		return nil, err
	}
	m := &mirror{host: host, base: make(manifest)}
	m.dir, err = os.MkdirTemp("", "hint-shell-")
	if err != nil {
		return nil, errors.Join(err, host.anchor.Close())
	}
	work, err := tool.NewRoot(m.dir)
	if err != nil {
		return nil, errors.Join(err, m.close())
	}
	m.job, err = pin(ctx, work)
	if err != nil {
		return nil, errors.Join(err, work.Close(), m.close())
	}
	m.job.denied = slices.Clone(host.denied)
	m.job.private = true
	if err = m.sync(); err != nil {
		return nil, errors.Join(err, m.close())
	}
	return m, nil
}

func (m *mirror) close() error {
	var err error
	if m.job != nil {
		err = errors.Join(m.job.anchor.Close(), m.job.root.Close())
	}
	return errors.Join(err, m.host.anchor.Close(), os.RemoveAll(m.dir))
}

func (t *tree) allowed(rel string) error {
	_, err := t.resolve("/" + filepath.ToSlash(rel))
	return err
}

// Bound cancellation latency while streaming large files.
type checkedReader struct {
	ctx context.Context
	src io.Reader
}

func (r checkedReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(b)
}

func (t *tree) inspect(rel string, w io.Writer) (v version, size int64, err error) {
	if err = t.allowed(rel); err != nil {
		return
	}
	f, i, err := t.open(rel, os.O_RDONLY, 0)
	if err != nil {
		return
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if i.IsDir() {
		v.Kind = 'd'
		return
	}
	v.Kind = 'f'
	v.Exec = i.Mode()&0111 != 0
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(w, h), io.LimitReader(checkedReader{t.ctx, f}, maxBytes+1))
	if size > maxBytes {
		err = errors.New("sandbox file too large")
	}
	if err == nil {
		after, checkErr := t.checkHandle(f, rel)
		if checkErr != nil {
			return v, size, checkErr
		}
		if size != i.Size() || after.Size() != size || !after.ModTime().Equal(i.ModTime()) {
			return v, size, conflict(rel)
		}
	}
	copy(v.Digest[:], h.Sum(nil))
	return
}

func (t *tree) scan() (manifest, error) {
	out := make(manifest)
	pending := []string{"."}
	var bytes int64
	for len(pending) > 0 {
		dir := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if err := t.ctx.Err(); err != nil {
			return nil, err
		}
		f, _, err := t.open(dir, os.O_RDONLY, 0)
		if err != nil {
			return nil, err
		}
		list, err := f.ReadDir(maxFiles + 1)
		if errors.Is(err, io.EOF) {
			err = nil
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return nil, err
		}
		if len(list) > maxFiles {
			return nil, errors.New("sandbox directory limit exceeded")
		}
		for _, entry := range list {
			rel := filepath.Join(dir, entry.Name())
			if strings.HasPrefix(entry.Name(), ".") || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if t.private && t.protected(rel) {
				return nil, fmt.Errorf("sandbox refused a write to protected path %q", rel)
			}
			v, n, err := t.inspect(rel, io.Discard)
			if errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist) || errors.Is(err, tool.ErrDenied) || errors.Is(err, tool.ErrOutsideRoot) {
				continue
			}
			if err != nil {
				return nil, err
			}
			bytes += n
			if bytes > maxBytes || len(out) >= maxFiles {
				return nil, errors.New("sandbox workspace exceeds 2 GiB or 100000 entries")
			}
			out[rel] = v
			if v.Kind == 'd' {
				pending = append(pending, rel)
			}
		}
	}
	return out, nil
}

func conflict(rel string) error {
	return fmt.Errorf("sandbox synchronization conflict at %q, check both edits", rel)
}

// Copy to a fresh file under a pinned parent. A new file must never replace a
// concurrently created name. Existing files are checked again before rename.
func transfer(from, to *tree, rel string, want, old version) (err error) {
	if err = to.allowed(rel); err != nil {
		return err
	}
	parent, err := to.parent(rel)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	name := filepath.Base(rel)
	if want.Kind == 'd' {
		if old.Kind != 0 {
			return conflict(rel)
		}
		return parent.Mkdir(name, 0700)
	}
	if old.Kind == 'd' {
		return conflict(rel)
	}
	stage := ".hint-transfer-" + rand.Text()
	perm := fs.FileMode(0600)
	if want.Exec {
		perm = 0700
	}
	if old.Kind == 'f' {
		i, e := parent.Lstat(name)
		if e != nil {
			return e
		}
		perm = i.Mode().Perm()
		if !want.Exec {
			perm &^= 0111
		} else {
			perm |= 0100
		}
	}
	dst, err := parent.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer func() {
		if stage != "" {
			err = errors.Join(err, parent.Remove(stage))
		}
	}()
	got, _, err := from.inspect(rel, dst)
	if err = errors.Join(err, dst.Close()); err != nil {
		return err
	}
	if got != want {
		return conflict(rel)
	}
	if err = to.allowed(rel); err != nil {
		return err
	}
	if old.Kind == 0 {
		return parent.Link(stage, name)
	}
	current, _, err := to.inspect(rel, io.Discard)
	if err != nil || current != old {
		return errors.Join(err, conflict(rel))
	}
	if err = parent.Rename(stage, name); err == nil {
		stage = ""
	}
	return err
}

// Only ordinary additions and edits cross the boundary. Removing a name in a
// private build directory never authorizes recursive deletion on the host.
func (m *mirror) sync() error {
	h, err := m.host.scan()
	if err != nil {
		return err
	}
	j, err := m.job.scan()
	if err != nil {
		return err
	}
	names := make([]string, 0, len(h)+len(j))
	for name := range h {
		names = append(names, name)
	}
	for name := range j {
		if _, ok := h[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, p := range names {
		a, b, old := h[p], j[p], m.base[p]
		switch {
		case a == b:
			m.base[p] = a
		case a != old && b != old:
			return conflict(p)
		case a.Kind == 0 && old.Kind != 0:
			return conflict(p)
		case b.Kind == 0 && old.Kind != 0:
			continue
		case b == old:
			if err = transfer(m.host, m.job, p, a, b); err != nil {
				return err
			}
			m.base[p] = a
		case a == old:
			if err = transfer(m.job, m.host, p, b, a); err != nil {
				return err
			}
			m.base[p] = b
		}
	}
	return nil
}

// Synchronization failures revoke the running command. An ordinary nonzero
// exit still publishes completed edits. Cancellation stops all new transfers.
func (m *mirror) watch(cancel context.CancelFunc) func() error {
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		// Wait between scans so large trees cannot keep the loop permanently busy.
		const interval = 250 * time.Millisecond
		tick := time.NewTimer(interval)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				done <- m.sync()
				return
			case <-m.host.ctx.Done():
				done <- m.host.ctx.Err()
				return
			case <-tick.C:
				if err := m.sync(); err != nil {
					cancel()
					done <- err
					return
				}
				tick.Reset(interval)
			}
		}
	}()
	return func() error {
		close(stop)
		err := <-done
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			err = nil
		}
		cancel()
		return errors.Join(err, m.close())
	}
}
