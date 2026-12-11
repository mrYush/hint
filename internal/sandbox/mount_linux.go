package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"golang.org/x/sys/unix"
)

const fuseHelper = "/usr/bin/fusermount3"

// mountView uses the system helper by absolute path for both mount and unmount.
// A project's build output must never become the core's mount helper through PATH.
func mountView(ctx context.Context, path string, root *viewNode) (func() error, error) {
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	local := os.NewFile(uintptr(pair[0]), "mount controller")
	remote := os.NewFile(uintptr(pair[1]), "mount helper")
	defer func() { _ = local.Close() }()
	cmd := exec.CommandContext(ctx, fuseHelper, "-o", "default_permissions,nosuid,nodev,fsname=hint-workspace", "--", path)
	cmd.ExtraFiles = []*os.File{remote}
	cmd.Env = []string{"_FUSE_COMMFD=3"}
	output, err := cmd.CombinedOutput()
	err = errors.Join(err, remote.Close())
	if err != nil {
		return nil, fmt.Errorf("mount helper: %w (%s)", err, output)
	}
	unmount := func() error {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cleanupCtx, fuseHelper, "-u", "--", path)
		cmd.Env = []string{}
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("unmount helper: %w (%s)", err, output)
		}
		return nil
	}
	fd, err := receiveMountFD(int(local.Fd()))
	if err != nil {
		return nil, errors.Join(err, unmount())
	}
	server, err := fs.Mount(fmt.Sprintf("/dev/fd/%d", fd), root, &fs.Options{MountOptions: fuse.MountOptions{Name: "hint-workspace", DisableXAttrs: true}, NullPermissions: true})
	if err != nil {
		return nil, errors.Join(err, unmount())
	}
	return func() error {
		if err := unmount(); err != nil {
			return err
		}
		server.Wait()
		return nil
	}, nil
}

func receiveMountFD(socket int) (int, error) {
	data := make([]byte, 1)
	control := make([]byte, unix.CmsgSpace(4))
	_, n, flags, _, err := unix.Recvmsg(socket, data, control, unix.MSG_CMSG_CLOEXEC)
	if err != nil {
		return -1, err
	}
	msgs, err := unix.ParseSocketControlMessage(control[:n])
	if err != nil {
		return -1, err
	}
	if len(msgs) != 1 || flags&unix.MSG_CTRUNC != 0 {
		return -1, errors.New("invalid mount helper response")
	}
	fds, err := unix.ParseUnixRights(&msgs[0])
	if err != nil {
		return -1, err
	}
	if len(fds) != 1 {
		for _, fd := range fds {
			_ = unix.Close(fd)
		}
		return -1, errors.New("mount helper did not supply a single descriptor")
	}
	return fds[0], nil
}
