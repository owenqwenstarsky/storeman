//go:build darwin || linux

package disk

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// Stat returns stats for the volume containing path.
func Stat(path string) (Stats, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return Stats{}, err
	}
	bsize := int64(st.Bsize)
	return Stats{
		ID:    fmt.Sprintf("%x:%x", st.Fsid.Val[0], st.Fsid.Val[1]),
		Total: int64(st.Blocks) * bsize,
		Free:  int64(st.Bavail) * bsize,
	}, nil
}
