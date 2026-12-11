//go:build darwin || linux

package workspacefs

import "golang.org/x/sys/unix"

func diskSpace(path string, r *Reply) error {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return err
	}
	r.BlockSize = uint64(st.Bsize)
	r.Blocks = st.Blocks
	r.Free = st.Bfree
	r.Available = st.Bavail
	return nil
}
