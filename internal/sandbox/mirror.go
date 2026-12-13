//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"context"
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
	jobDir    string
	dir       string
	scratch   string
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
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return nil, errors.Join(err, host.anchor.Close())
	}
	m.jobDir, err = os.MkdirTemp(tmp, "hint-shell-")
	if err != nil {
		return nil, errors.Join(err, host.anchor.Close())
	}
	// Only work participates in synchronization. The desktop helpers also
	// receive a private profile directory with the same lifetime as the job.
	m.dir = filepath.Join(m.jobDir, "work")
	m.scratch = filepath.Join(m.jobDir, "scratch")
	for _, path := range []string{m.dir, m.scratch} {
		if err = os.Mkdir(path, 0700); err != nil {
			return nil, errors.Join(err, m.close())
		}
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
	return errors.Join(err, m.host.anchor.Close(), os.RemoveAll(m.jobDir))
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
	return t.readVersion(rel, w)
}

// readVersion also handles the core's private recovery name under a pinned parent.
func (t *tree) readVersion(rel string, w io.Writer) (v version, size int64, err error) {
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
			return v, size, unstable(rel)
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
			if onlyUnstable(err) {
				v = version{Kind: '?'}
				err = nil
			}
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
	return fmt.Errorf("sandbox synchronization conflict at %q, check the project before retrying", rel)
}

var errUnstable = errors.New("file changed while synchronizing")

// Do not retry a transient read if rollback, close or cleanup also failed.
func onlyUnstable(err error) bool {
	for err != nil {
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			for _, cause := range joined.Unwrap() {
				if !onlyUnstable(cause) {
					return false
				}
			}
			return true
		}
		cause := errors.Unwrap(err)
		if cause == nil {
			return errors.Is(err, errUnstable)
		}
		err = cause
	}
	return false
}

func unstable(rel string) error {
	return fmt.Errorf("%w: %q", errUnstable, rel)
}

// Initial and final copies need a stable result. While the command runs the
// next poll retries a busy file without holding up unrelated transfers.
func (m *mirror) sync() error {
	for attempt := 0; ; attempt++ {
		err := m.syncPass()
		if !onlyUnstable(err) || attempt >= 3 {
			return err
		}
		select {
		case <-m.host.ctx.Done():
			return m.host.ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

// Only ordinary additions and edits cross the boundary. Removing a name in a
// private build directory never authorizes recursive deletion on the host.
func (m *mirror) syncPass() error {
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
	var pending error
	for _, p := range names {
		a, b, old := h[p], j[p], m.base[p]
		switch {
		case a.Kind == '?' || b.Kind == '?':
			pending = unstable(p)
			continue
		case a == b:
			m.base[p] = a
			continue
		case a != old && b != old:
			return conflict(p)
		case a.Kind == 0 && old.Kind != 0:
			return conflict(p)
		case b.Kind == 0 && old.Kind != 0:
			continue
		case b == old:
			err = transfer(m.host, m.job, p, a, b)
		case a == old:
			err = transfer(m.job, m.host, p, b, a)
			a = b
		}
		if onlyUnstable(err) {
			pending = err
			continue
		}
		if err != nil {
			return err
		}
		m.base[p] = a
	}
	return pending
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
				if err := m.syncPass(); err != nil && !onlyUnstable(err) {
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
		if err != nil {
			err = fmt.Errorf("%w: %w", ErrIncompleteSync, err)
		}
		cancel()
		return errors.Join(err, m.close())
	}
}
