//go:build darwin || windows || linux

// Package workspacefs serves a live session root to Hint's desktop filesystem helper.
package workspacefs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mrYush/hint/internal/tool"
)

// Request is one filesystem operation on the helper's private pipe.
type Request struct {
	Op, Path, Target string
	ID               uint64
	Write, Read      bool
	Mode             uint32
	Offset           int64
	Size             int
	Data             []byte
}

// Entry describes a file visible through the mount.
type Entry struct {
	Name           string
	Mode           uint32
	Inode          uint64
	Directory      bool
	Size, Modified int64
}

// Properties describes the source volume semantics needed by the mount helper.
type Properties struct {
	CaseInsensitive bool
}

// Reply contains the result and a platform-independent error class.
type Reply struct {
	BlockSize, Blocks, Free, Available uint64
	Error                              string
	ID                                 uint64
	Entry                              Entry
	Entries                            []Entry
	Data                               []byte
	N                                  int
}

type fileHandle struct {
	file *os.File
	rel  string
}

// View owns open handles for one mount. Its operations are serialized with unmount.
type View struct {
	ctx             context.Context
	mu              sync.Mutex
	root            tool.Root
	anchor          *os.Root
	handles         map[uint64]fileHandle
	next            uint64
	volume          uint64
	canonical       string
	caseInsensitive bool
	denied          []string
}

// New pins the same directory currently held by the session.
func New(ctx context.Context, root tool.Root) (*View, error) {
	if _, err := root.ResolveExact("."); err != nil {
		return nil, err
	}
	anchor, err := os.OpenRoot(root.Dir())
	if err != nil {
		return nil, err
	}
	a, err := anchor.Stat(".")
	if err == nil {
		var b os.FileInfo
		b, err = root.Stat(root.Dir())
		if err == nil && !os.SameFile(a, b) {
			err = fs.ErrPermission
		}
	}
	if err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	f, err := anchor.Open(".")
	if err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	canonical, volume, _, err := identity(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	insensitive, err := volumeCaseInsensitive(root.Dir())
	if err != nil {
		return nil, errors.Join(err, anchor.Close())
	}
	denied := root.DeniedUnder(root.Dir())
	for i := range denied {
		denied[i] = strings.ToLower(denied[i])
	}
	return &View{ctx: ctx, root: root, anchor: anchor, canonical: canonical, volume: volume, caseInsensitive: insensitive, denied: denied, handles: make(map[uint64]fileHandle)}, nil
}

// Properties reports the source volume semantics before the helper mounts its view.
func (v *View) Properties(_ struct{}, p *Properties) error {
	p.CaseInsensitive = v.caseInsensitive
	return nil
}

// Close releases every descriptor, including handles held by a disconnected helper.
func (v *View) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	var err error
	for id, f := range v.handles {
		delete(v.handles, id)
		err = errors.Join(err, f.file.Close())
	}
	return errors.Join(err, v.anchor.Close())
}

// Call serves the helper over net/rpc. OS errors are mapped without exposing host paths.
func (v *View) Call(q Request, r *Reply) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	err := v.operate(q, r)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		r.Error = "missing"
	case errors.Is(err, fs.ErrExist):
		r.Error = "exists"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, tool.ErrDenied), errors.Is(err, tool.ErrOutsideRoot):
		r.Error = "denied"
	case errors.Is(err, fs.ErrInvalid):
		r.Error = "invalid"
	default:
		r.Error = "io"
	}
	return nil
}

func (v *View) resolve(path string) (string, error) {
	if err := v.ctx.Err(); err != nil {
		return "", err
	}
	if path == "/" {
		path = "."
	} else {
		if !strings.HasPrefix(path, "/") {
			return "", fs.ErrPermission
		}
		path = path[1:]
		for _, name := range strings.Split(path, "/") {
			if name == "" || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.ContainsAny(name, "\\:\x00") || !filepath.IsLocal(name) {
				return "", fs.ErrPermission
			}
		}
	}
	rel := filepath.FromSlash(path)
	p := strings.ToLower(path)
	for _, d := range v.denied {
		if p == d || strings.HasPrefix(p, d+"/") {
			return "", fs.ErrPermission
		}
	}
	_, err := v.root.ResolveExact(rel)
	return rel, err
}

func samePath(a, b string, insensitive bool) bool {
	if insensitive {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// checkHandle verifies the kernel's spelling and identity before using an opened object.
// Aliases, reparse points, other volumes and multiply linked files stay outside the view.
func (v *View) checkHandle(f *os.File, rel string) (os.FileInfo, error) {
	name, volume, singleLink, err := identity(f)
	if err != nil {
		return nil, err
	}
	if !samePath(name, filepath.Join(v.canonical, rel), v.caseInsensitive) {
		return nil, fs.ErrPermission
	}
	if _, err = v.root.ResolveExact(rel); err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && (!info.Mode().IsRegular() || !singleLink) {
		return nil, fs.ErrPermission
	}
	if volume != v.volume {
		return nil, fs.ErrPermission
	}
	return info, nil
}

func (v *View) parent(rel string) (*os.Root, error) {
	dir := filepath.Dir(rel)
	p, err := v.anchor.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	f, err := p.Open(".")
	if err == nil {
		_, err = v.checkHandle(f, dir)
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		return nil, errors.Join(err, p.Close())
	}
	return p, nil
}

func (v *View) open(rel string, flags int, mode fs.FileMode) (f *os.File, info os.FileInfo, err error) {
	p, err := v.parent(rel)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		err = errors.Join(err, p.Close())
		if err != nil && f != nil {
			err = errors.Join(err, f.Close())
			f = nil
		}
	}()
	name := filepath.Base(rel)
	if flags&os.O_CREATE == 0 {
		i, e := p.Lstat(name)
		if e != nil {
			return nil, nil, e
		}
		if !i.IsDir() && !i.Mode().IsRegular() {
			return nil, nil, fs.ErrPermission
		}
	}
	f, err = p.OpenFile(name, flags|safeOpenFlags, mode.Perm())
	if err != nil {
		return nil, nil, err
	}
	info, err = v.checkHandle(f, rel)
	return f, info, err
}

func entry(name string, i os.FileInfo) Entry {
	return Entry{Name: name, Mode: uint32(i.Mode().Perm()), Inode: inode(i), Directory: i.IsDir(), Size: i.Size(), Modified: i.ModTime().UnixNano()}
}

// MaxIO bounds one request on the private pipe.
const MaxIO = 1 << 20

func (v *View) handleOperation(q Request, r *Reply) (err error) {
	h := v.handles[q.ID]
	f := h.file
	if f == nil {
		return fs.ErrInvalid
	}
	if q.Op == "release" {
		delete(v.handles, q.ID)
		return f.Close()
	}
	if err = v.ctx.Err(); err != nil {
		return err
	}
	info, err := v.checkHandle(f, h.rel)
	if err != nil {
		return err
	}
	switch q.Op {
	case "sync":
		return f.Sync()
	case "stat":
		r.Entry = entry("", info)
		return nil
	case "truncate":
		if q.Offset < 0 {
			return fs.ErrInvalid
		}
		return f.Truncate(q.Offset)
	case "read":
		if q.Offset < 0 || q.Size < 0 || q.Size > MaxIO {
			return fs.ErrInvalid
		}
		data := make([]byte, q.Size)
		n, err := f.ReadAt(data, q.Offset)
		r.Data = data[:n]
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	case "write", "append", "write-in-file":
		if q.Offset < 0 || len(q.Data) > MaxIO {
			return fs.ErrInvalid
		}
		switch q.Op {
		case "append":
			q.Offset = info.Size()
		case "write-in-file":
			if q.Offset >= info.Size() {
				return nil
			}
			q.Data = q.Data[:min(int64(len(q.Data)), info.Size()-q.Offset)]
		}
		r.N, err = f.WriteAt(q.Data, q.Offset)
		return err
	default:
		return fs.ErrInvalid
	}
}

func (v *View) operate(q Request, r *Reply) error {
	if q.ID != 0 {
		return v.handleOperation(q, r)
	}
	rel, err := v.resolve(q.Path)
	if err != nil {
		return err
	}
	switch q.Op {
	case "space":
		return diskSpace(v.canonical, r)
	case "stat", "list", "open", "create", "truncate", "chmod":
		return v.pathOperation(q, r, rel)
	case "mkdir", "remove", "rmdir", "rename":
		return v.changeEntry(q, rel)
	default:
		return fs.ErrInvalid
	}
}

func (v *View) pathOperation(q Request, r *Reply, rel string) (resultErr error) {
	flags := os.O_RDONLY
	if q.Write || q.Op == "truncate" {
		flags = os.O_WRONLY
		if q.Read {
			flags = os.O_RDWR
		}
	}
	if q.Op == "create" {
		flags |= os.O_CREATE | os.O_EXCL
	}
	f, i, err := v.open(rel, flags, fs.FileMode(q.Mode))
	if err != nil {
		return err
	}
	if q.Op == "open" || q.Op == "create" {
		if i.IsDir() || len(v.handles) >= 65536 {
			return errors.Join(fs.ErrPermission, f.Close())
		}
		v.next++
		r.ID = v.next
		v.handles[v.next] = fileHandle{file: f, rel: rel}
		return nil
	}
	defer func() { resultErr = errors.Join(resultErr, f.Close()) }()
	switch q.Op {
	case "stat":
		r.Entry = entry("", i)
	case "truncate":
		return f.Truncate(q.Offset)
	case "chmod":
		if i.IsDir() {
			return fs.ErrPermission
		}
		return f.Chmod(fs.FileMode(q.Mode & 0777))
	case "list":
		return v.list(f, q.Path, r)
	}
	return nil
}

func (v *View) changeEntry(q Request, rel string) (resultErr error) {
	if rel == "." {
		return fs.ErrPermission
	}
	p, err := v.parent(rel)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, p.Close()) }()
	name := filepath.Base(rel)
	if q.Op == "mkdir" {
		return p.Mkdir(name, fs.FileMode(q.Mode&0777))
	}
	f, i, err := v.open(rel, os.O_RDONLY, 0)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if (q.Op == "rmdir") != i.IsDir() {
		return fs.ErrPermission
	}
	if q.Op != "rename" {
		return p.Remove(name)
	}
	dest, err := v.resolve(q.Target)
	if err != nil {
		return err
	}
	if filepath.Dir(dest) != filepath.Dir(rel) {
		return fs.ErrPermission
	}
	target := filepath.Base(dest)
	// Validate the actual destination spelling and deny replacing directories or aliases.
	other, info, err := v.open(dest, os.O_RDONLY, 0)
	if err == nil {
		if err = other.Close(); err != nil {
			return err
		}
		if info.IsDir() {
			return fs.ErrPermission
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return p.Rename(name, target)
}

func (v *View) list(f *os.File, path string, r *Reply) error {
	for {
		names, e := f.Readdirnames(128)
		for _, name := range names {
			if err := v.ctx.Err(); err != nil {
				return err
			}
			sub, e := v.resolve(strings.TrimSuffix(path, "/") + "/" + name)
			if e != nil {
				continue
			}
			c, i, e := v.open(sub, os.O_RDONLY, 0)
			if e != nil {
				continue
			}
			r.Entries = append(r.Entries, entry(name, i))
			if e = c.Close(); e != nil {
				return e
			}
			if len(r.Entries) > 65536 {
				return fmt.Errorf("directory too large")
			}
		}
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return e
		}
	}
	return nil
}
