//go:build unix && !darwin

package trash

import (
	"os"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// New returns the trash for this OS.
func New(f fsys.FS) Trasher {
	home, _ := os.UserHomeDir()
	return XDG{FS: f, Home: home, DataHome: os.Getenv("XDG_DATA_HOME"), UID: os.Getuid()}
}
