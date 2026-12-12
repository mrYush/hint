//go:build linux && !android

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// This entry point runs only after bwrap has populated a private mount and
// network namespace. The stage can only reduce the caller's privileges.
func init() {
	if os.Args[0] != "/hint-stage" {
		return
	}
	probe := len(os.Args) == 2 && os.Args[1] == "--hint-linux-probe"
	if !probe && (len(os.Args) != 4 || os.Args[1] != "--hint-linux-stage") {
		return
	}
	runtime.LockOSThread()
	if err := restrict(); err != nil {
		fmt.Fprintln(os.Stderr, unavailable("Linux kernel policy: "+err.Error()))
		os.Exit(125)
	}
	if probe {
		if _, err := os.Stdout.WriteString("policy-ready"); err != nil {
			os.Exit(125)
		}
		os.Exit(0)
	}
	if err := unix.Exec(os.Args[2], []string{os.Args[2], "-c", os.Args[3]}, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, unavailable(err.Error()))
		os.Exit(125)
	}
}

func restrict() error {
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	if err := lockWrites(); err != nil {
		return err
	}
	arch := uint32(unix.AUDIT_ARCH_X86_64)
	if runtime.GOARCH == "arm64" {
		arch = unix.AUDIT_ARCH_AARCH64
	} else if runtime.GOARCH != "amd64" {
		return errors.New("unknown architecture")
	}
	// Reject alternate syscall ABIs, new sockets and asynchronous I/O. The
	// network namespace is independent of the syscall filter.
	bpf := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 4},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: arch, Jt: 1},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_KILL_PROCESS},
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 0},
		{Code: unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K, K: 0x40000000, Jf: 1},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_KILL_PROCESS},
	}
	for _, call := range []uint32{unix.SYS_SOCKET, unix.SYS_CONNECT, unix.SYS_BIND, unix.SYS_IO_URING_SETUP, unix.SYS_PTRACE, unix.SYS_BPF, unix.SYS_MOUNT, unix.SYS_UNSHARE, unix.SYS_SETNS, unix.SYS_PERF_EVENT_OPEN, unix.SYS_KEYCTL, unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY} {
		bpf = append(bpf, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: call, Jf: 1}, unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)})
	}
	bpf = append(bpf, unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ALLOW})
	prog := unix.SockFprog{Len: uint16(len(bpf)), Filter: &bpf[0]}
	_, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, 0, uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(bpf)
	if errno != 0 {
		return errno
	}
	return nil
}

func landlockABI() (uintptr, error) {
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0, fmt.Errorf("kernel Landlock unavailable: %w", errno)
	}
	if abi < 1 {
		return 0, errors.New("kernel must support Landlock ABI 1")
	}
	return abi, nil
}

// Keep the ruleset compatible with older kernels and never relax the namespace
// or seccomp policy when the kernel lacks newer Landlock restrictions.
func landlockPolicy(abi uintptr) (unix.LandlockRulesetAttr, uintptr) {
	rights := uint64(unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE | unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_DIR | unix.LANDLOCK_ACCESS_FS_MAKE_SYM | unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK | unix.LANDLOCK_ACCESS_FS_MAKE_CHAR)
	if abi >= 2 {
		rights |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		rights |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	attr := unix.LandlockRulesetAttr{Handled_access_fs: rights}
	size := unsafe.Offsetof(attr.Handled_access_net)
	if abi >= 4 {
		attr.Handled_access_net = unix.LANDLOCK_ACCESS_NET_BIND_TCP | unix.LANDLOCK_ACCESS_NET_CONNECT_TCP
		size = unsafe.Offsetof(attr.Scoped)
	}
	if abi >= 6 {
		attr.Scoped = unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET | unix.LANDLOCK_SCOPE_SIGNAL
		size = unsafe.Offsetof(attr.Quiet_access_fs)
	}
	return attr, size
}

// Recheck the ABI inside the namespace before applying the ruleset.
func lockWrites() (err error) {
	abi, err := landlockABI()
	if err != nil {
		return err
	}
	policy, size := landlockPolicy(abi)
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&policy)), size, 0)
	if errno != 0 {
		return errno
	}
	defer func() { err = errors.Join(err, unix.Close(int(fd))) }()
	for _, path := range []string{"/workspace", "/tmp", "/dev/null"} {
		dir, e := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if e != nil {
			return e
		}
		mask := policy.Handled_access_fs
		if path == "/dev/null" {
			mask &= unix.LANDLOCK_ACCESS_FS_WRITE_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE
		}
		attr := unix.LandlockPathBeneathAttr{Allowed_access: mask, Parent_fd: int32(dir)}
		_, _, errno = unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, fd, unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
		if e = unix.Close(dir); e != nil {
			return e
		}
		if errno != 0 {
			return errno
		}
	}
	_, _, errno = unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, fd, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}
