//go:build unix

package fsys

import (
	"io/fs"
	"os"
	"syscall"
)

func fromOS(_ string, fi fs.FileInfo) FileInfo {
	out := FileInfo{
		Name:    fi.Name(),
		Mode:    fi.Mode(),
		Size:    fi.Size(),
		Disk:    fi.Size(),
		ModTime: fi.ModTime(),
		Link:    fi.Mode()&fs.ModeSymlink != 0,
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		// st_blocks is always in 512-byte units regardless of block size.
		out.Disk = int64(st.Blocks) * 512
		out.Dev = uint64(st.Dev)
		out.Ino = uint64(st.Ino)
		out.Nlink = uint64(st.Nlink)
	}
	return out
}

func removeOS(path string) error { return os.Remove(path) }
