//go:build windows && !(amd64 || arm64)

package trash

import (
	"fmt"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

// unsupported is used on Windows architectures where the shell structs are
// not laid out for us; trashing reports ErrUnavailable so the user can
// choose permanent deletion explicitly instead.
type unsupported struct{}

// New returns the trash for this OS.
func New(fsys.FS) Trasher { return unsupported{} }

// Name implements Trasher.
func (unsupported) Name() string { return "Recycle Bin" }

// Trash implements Trasher.
func (unsupported) Trash(path string) error {
	return fmt.Errorf("%w: Recycle Bin is not supported on this architecture (%s)", ErrUnavailable, path)
}
