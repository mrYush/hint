package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/mrYush/hint/internal/tool"
	"golang.org/x/sys/unix"
)

// view serves workspace files through the same rooted authority as the file tools.
// The host directory itself is never bind-mounted into the shell.
type view struct {
	root tool.Root
	dir  *os.File
}

type viewNode struct {
	fs.Inode
	view *view
	rel  string
}

func (v *view) authorize(rel string) error {
	if rel != "." && (!filepath.IsLocal(rel) || strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.")) {
		return syscall.EACCES
	}
	abs, err := v.root.ResolveExact(rel)
	if err != nil {
		return syscall.EACCES
	}
	// Stat also runs the dynamic session ownership check, including reserved roots.
	if _, err = v.root.Stat(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
		return syscall.EACCES
	}
	return nil
}

// pin resolves without following links or crossing host mounts. Opening this
// descriptor for data later cannot redirect the operation to another object.
func (v *view) pin(rel string) (*os.File, syscall.Stat_t, error) {
	var st syscall.Stat_t
	if err := v.authorize(rel); err != nil {
		return nil, st, err
	}
	fd, err := unix.Openat2(int(v.dir.Fd()), rel, &unix.OpenHow{Flags: unix.O_PATH | unix.O_CLOEXEC, Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV})
	if err != nil {
		return nil, st, err
	}
	file := os.NewFile(uintptr(fd), rel)
	err = syscall.Fstat(fd, &st)
	if err == nil && st.Mode&syscall.S_IFMT != syscall.S_IFDIR && (st.Mode&syscall.S_IFMT != syscall.S_IFREG || st.Nlink != 1) {
		err = syscall.EACCES
	}
	if err != nil {
		return nil, st, errors.Join(err, file.Close())
	}
	return file, st, nil
}

func errno(err error) syscall.Errno {
	if err == nil {
		return 0
	}
	var code syscall.Errno
	if errors.As(err, &code) {
		return code
	}
	return syscall.EIO
}

func (n *viewNode) attr(out *fuse.Attr) syscall.Errno {
	file, st, err := n.view.pin(n.rel)
	if err != nil {
		return errno(err)
	}
	out.FromStat(&st)
	out.Mode &^= syscall.S_ISUID | syscall.S_ISGID
	return errno(file.Close())
}

func (n *viewNode) Getattr(_ context.Context, _ fs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	return n.attr(&out.Attr)
}

func (n *viewNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fs.Inode, syscall.Errno) {
	child := &viewNode{view: n.view, rel: filepath.Join(n.rel, name)}
	if e := child.attr(&out.Attr); e != 0 {
		return nil, e
	}
	return n.NewInode(ctx, child, fs.StableAttr{Mode: out.Mode}), 0
}

func reopen(pinned *os.File, flags int) (*os.File, error) {
	return os.OpenFile(fmt.Sprintf("/proc/self/fd/%d", pinned.Fd()), flags, 0)
}

func (n *viewNode) Readdir(ctx context.Context) (stream fs.DirStream, code syscall.Errno) {
	pinned, st, err := n.view.pin(n.rel)
	if err != nil {
		return nil, errno(err)
	}
	defer closeFile(pinned, &code)
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, syscall.ENOTDIR
	}
	dir, err := reopen(pinned, unix.O_RDONLY|unix.O_DIRECTORY)
	if err != nil {
		return nil, errno(err)
	}
	defer closeFile(dir, &code)
	var entries []fuse.DirEntry
	for {
		names, err := dir.Readdirnames(128)
		for _, name := range names {
			if ctx.Err() != nil {
				return nil, syscall.EINTR
			}
			child := viewNode{view: n.view, rel: filepath.Join(n.rel, name)}
			var attr fuse.Attr
			if child.attr(&attr) == 0 {
				entries = append(entries, fuse.DirEntry{Name: name, Mode: attr.Mode})
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errno(err)
		}
		if len(entries) > 65536 {
			return nil, syscall.EOVERFLOW
		}
	}
	return fs.NewListDirStream(entries), 0
}

// workspaceFile supports data I/O only; it never exposes a raw host FD to the caller.
type workspaceFile struct{ file *os.File }

func (f *workspaceFile) Read(_ context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, err := f.file.ReadAt(dest, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, errno(err)
	}
	return fuse.ReadResultData(dest[:n]), 0
}
func (f *workspaceFile) Write(_ context.Context, data []byte, off int64) (uint32, syscall.Errno) {
	n, err := f.file.WriteAt(data, off)
	return uint32(n), errno(err)
}
func (f *workspaceFile) Release(context.Context) syscall.Errno       { return errno(f.file.Close()) }
func (f *workspaceFile) Fsync(context.Context, uint32) syscall.Errno { return errno(f.file.Sync()) }

func (n *viewNode) Open(_ context.Context, flags uint32) (handle fs.FileHandle, fuseFlags uint32, code syscall.Errno) {
	pinned, st, err := n.view.pin(n.rel)
	if err != nil {
		return nil, 0, errno(err)
	}
	defer closeFile(pinned, &code)
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, 0, syscall.EACCES
	}
	file, err := reopen(pinned, int(flags)&(unix.O_ACCMODE|unix.O_TRUNC))
	if err != nil {
		return nil, 0, errno(err)
	}
	return &workspaceFile{file}, 0, 0
}

func (n *viewNode) parentFor(name string) (*os.File, error) {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return nil, syscall.EINVAL
	}
	if err := n.view.authorize(filepath.Join(n.rel, name)); err != nil {
		return nil, err
	}
	parent, st, err := n.view.pin(n.rel)
	if err != nil {
		return nil, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return nil, errors.Join(syscall.ENOTDIR, parent.Close())
	}
	return parent, nil
}

func (n *viewNode) Create(ctx context.Context, name string, flags, mode uint32, out *fuse.EntryOut) (inode *fs.Inode, handle fs.FileHandle, fuseFlags uint32, code syscall.Errno) {
	parent, err := n.parentFor(name)
	if err != nil {
		return nil, nil, 0, errno(err)
	}
	defer closeFile(parent, &code)
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC|int(flags)&unix.O_ACCMODE, mode&0777)
	if err != nil {
		return nil, nil, 0, errno(err)
	}
	file := os.NewFile(uintptr(fd), name)
	node, e := n.Lookup(ctx, name, out)
	if e != 0 {
		return nil, nil, 0, errno(errors.Join(e, file.Close()))
	}
	return node, &workspaceFile{file}, 0, 0
}

func (n *viewNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (inode *fs.Inode, code syscall.Errno) {
	parent, err := n.parentFor(name)
	if err != nil {
		return nil, errno(err)
	}
	defer closeFile(parent, &code)
	if err := unix.Mkdirat(int(parent.Fd()), name, mode&0777); err != nil {
		return nil, errno(err)
	}
	return n.Lookup(ctx, name, out)
}

func (n *viewNode) Setattr(_ context.Context, _ fs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) (code syscall.Errno) {
	pinned, st, err := n.view.pin(n.rel)
	if err != nil {
		return errno(err)
	}
	defer closeFile(pinned, &code)
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return syscall.EPERM
	}
	if in.Valid & ^uint32(fuse.FATTR_SIZE|fuse.FATTR_MODE|fuse.FATTR_FH|fuse.FATTR_KILL_SUIDGID|fuse.FATTR_LOCKOWNER) != 0 {
		return syscall.EPERM
	}
	file, err := reopen(pinned, unix.O_WRONLY)
	if err != nil {
		return errno(err)
	}
	defer closeFile(file, &code)
	if size, ok := in.GetSize(); ok {
		if err := file.Truncate(int64(size)); err != nil {
			return errno(err)
		}
	}
	if mode, ok := in.GetMode(); ok {
		if err := file.Chmod(os.FileMode(mode & 0777)); err != nil {
			return errno(err)
		}
	}
	return n.attr(&out.Attr)
}

// closeFile preserves the operation error while reporting a deferred close failure.
func closeFile(file *os.File, code *syscall.Errno) {
	if err := file.Close(); err != nil && *code == 0 {
		*code = errno(err)
	}
}

func (n *viewNode) Unlink(_ context.Context, name string) (code syscall.Errno) {
	parent, err := n.parentFor(name)
	if err != nil {
		return errno(err)
	}
	defer closeFile(parent, &code)
	return errno(unix.Unlinkat(int(parent.Fd()), name, 0))
}

func (n *viewNode) Rmdir(_ context.Context, name string) (code syscall.Errno) {
	parent, err := n.parentFor(name)
	if err != nil {
		return errno(err)
	}
	defer closeFile(parent, &code)
	return errno(unix.Unlinkat(int(parent.Fd()), name, unix.AT_REMOVEDIR))
}

func (n *viewNode) Rename(_ context.Context, name string, dest fs.InodeEmbedder, newName string, flags uint32) (code syscall.Errno) {
	destination, ok := dest.(*viewNode)
	if !ok || destination.view != n.view {
		return syscall.EXDEV
	}
	if flags & ^uint32(unix.RENAME_NOREPLACE) != 0 {
		return syscall.EINVAL
	}
	parent, err := n.parentFor(name)
	if err != nil {
		return errno(err)
	}
	defer closeFile(parent, &code)
	target, err := destination.parentFor(newName)
	if err != nil {
		return errno(err)
	}
	defer closeFile(target, &code)
	pinned, st, err := n.view.pin(filepath.Join(n.rel, name))
	if err != nil {
		return errno(err)
	}
	defer closeFile(pinned, &code)
	// Moving a directory could move a protected descendant across its boundary.
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return syscall.EPERM
	}
	return errno(unix.Renameat2(int(parent.Fd()), name, int(target.Fd()), newName, uint(flags)))
}
