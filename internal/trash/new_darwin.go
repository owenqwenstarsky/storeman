//go:build darwin

package trash

import (
	"os"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// New returns the trash for this OS.
func New(f fsys.FS) Trasher {
	home, _ := os.UserHomeDir()
	return Mac{FS: f, Home: home, UID: os.Getuid()}
}
