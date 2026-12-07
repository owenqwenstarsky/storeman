package fsys

import (
	"io/fs"
	"strings"
	"testing"
)

func TestWantsAllocatedSize(t *testing.T) {
	const (
		normal    = 0x80 // FILE_ATTRIBUTE_NORMAL
		archive   = 0x20 // FILE_ATTRIBUTE_ARCHIVE
		pinned    = 0x80000
		reparse   = fileAttributeReparsePoint
		sparse    = fileAttributeSparseFile
		comp      = fileAttributeCompressed
		dir       = fileAttributeDirectory
		cloudOnly = fileAttributeRecallOnDataAccess
	)
	cases := []struct {
		name  string
		attrs uint32
		mode  fs.FileMode
		size  int64
		want  bool
	}{
		{"plain file", archive, 0o666, 1 << 20, false},
		{"normal attribute", normal, 0o666, 1 << 20, false},
		{"ntfs compressed", archive | comp, 0o666, 1 << 20, true},
		{"sparse vhdx", archive | sparse, 0o666, 64 << 30, true},
		{"wof compactos", archive | reparse | sparse, fs.ModeIrregular | 0o666, 1 << 20, true},
		{"wof without sparse bit", archive | reparse, fs.ModeIrregular | 0o666, 1 << 20, true},
		{"dedup (regular mode)", archive | reparse | sparse, 0o666, 1 << 20, true},
		{"pinned cloud file", archive | reparse | pinned, fs.ModeIrregular | 0o666, 1 << 20, true},
		{"empty compressed file", archive | comp, 0o666, 0, false},
		{"compressed directory", dir | comp, fs.ModeDir | 0o777, 4096, false},
		{"file symlink", archive | reparse, fs.ModeSymlink | 0o666, 10, false},
		{"junction", dir | reparse, fs.ModeIrregular | 0o666, 0, false},
		{"online-only cloud file", archive | reparse | sparse | cloudOnly, fs.ModeIrregular | 0o666, 1 << 20, false},
		{"offline file", archive | fileAttributeOffline | comp, 0o666, 1 << 20, false},
		{"recall on open", archive | fileAttributeRecallOnOpen | sparse, 0o666, 1 << 20, false},
		{"reparse socket", archive | reparse, fs.ModeSocket | 0o666, 0, false},
	}
	for _, c := range cases {
		if got := wantsAllocatedSize(c.attrs, c.mode, c.size); got != c.want {
			t.Errorf("%s: wantsAllocatedSize(%#x, %v, %d) = %v, want %v", c.name, c.attrs, c.mode, c.size, got, c.want)
		}
	}
}

func TestIsOnlineOnly(t *testing.T) {
	for _, a := range []uint32{fileAttributeOffline, fileAttributeRecallOnOpen, fileAttributeRecallOnDataAccess} {
		if !isOnlineOnly(a | 0x20) {
			t.Errorf("isOnlineOnly(%#x) = false", a)
		}
	}
	if isOnlineOnly(0x20 | fileAttributeSparseFile | fileAttributeReparsePoint) {
		t.Error("a locally available sparse reparse file is not online-only")
	}
}

func TestExtendedPath(t *testing.T) {
	long := strings.Repeat(`node_modules\`, 25) + "index.js" // > 248 bytes
	cases := []struct{ in, want string }{
		{`C:\Users\me\file.txt`, `C:\Users\me\file.txt`}, // short: unchanged
		{`C:\` + long, `\\?\C:\` + long},
		{`d:\` + long, `\\?\d:\` + long},
		{`\\server\share\` + long, `\\?\UNC\server\share\` + long},
		{`\\?\C:\` + long, `\\?\C:\` + long},
		{`\\.\C:\` + long, `\\.\C:\` + long},
		{`relative\` + long, `relative\` + long},
		{`C:\a\..\` + long, `C:\a\..\` + long}, // not clean: \\?\ would not resolve ..
		{`C:\a\.\` + long, `C:\a\.\` + long},   // not clean
		{`C:/` + long, `C:/` + long},           // forward slashes are not allowed after \\?\
		{`1:\` + long, `1:\` + long},           // not a drive letter
	}
	for _, c := range cases {
		if got := extendedPath(c.in); got != c.want {
			t.Errorf("extendedPath(%.40q...) = %.48q..., want %.48q...", c.in, got, c.want)
		}
	}
}
