package safety

import (
	"errors"
	"testing"

	"github.com/owenqwenstarsky/storeman/internal/fsys"
)

func TestGuardCheck(t *testing.T) {
	g := NewGuard("darwin", "/Users/me", nil)
	refused := []string{
		"", "relative/path", "/", "/usr", "/Users", "/Users/me", "/Users/me/Library",
		"/users/ME/library", // case-insensitive on darwin
		"/Users/me/Library/Caches", "/Users/me/../me/x", "/Users/me/Documents",
	}
	for _, p := range refused {
		if err := g.Check(p); !errors.Is(err, ErrProtected) {
			t.Errorf("Check(%q) = %v, want ErrProtected", p, err)
		}
	}
	allowed := []string{
		"/Users/me/code/app/node_modules",
		"/Users/me/Library/Caches/com.spotify.client",
		"/Users/me/Library/Developer/Xcode/DerivedData",
	}
	for _, p := range allowed {
		if err := g.Check(p); err != nil {
			t.Errorf("Check(%q) = %v, want nil", p, err)
		}
	}
}

func TestGuardLinuxCaseSensitive(t *testing.T) {
	g := NewGuard("linux", "/home/me", nil)
	if err := g.Check("/home/me/.cache"); err == nil {
		t.Error("~/.cache should be protected")
	}
	if err := g.Check("/home/me/.Cache"); err != nil {
		t.Errorf("linux is case-sensitive; got %v", err)
	}
	if err := g.Check("/home/me/.cache/pip"); err != nil {
		t.Errorf("children of ~/.cache must be allowed: %v", err)
	}
}

func TestVerify(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/p/node_modules").AddDir("/mnt/vol").SetDev("/mnt/vol", 5)
	orig, _ := m.Lstat("/p/node_modules")
	if _, err := Verify(m, "/p/node_modules", &orig); err != nil {
		t.Fatalf("unchanged dir failed verify: %v", err)
	}
	// Replace the directory with a symlink.
	if err := m.Remove("/p/node_modules"); err != nil {
		t.Fatal(err)
	}
	m.AddSymlink("/p/node_modules", "/")
	if _, err := Verify(m, "/p/node_modules", &orig); !errors.Is(err, ErrChanged) {
		t.Fatalf("symlink swap not detected: %v", err)
	}
	// Replace with a new directory (different inode).
	m.Remove("/p/node_modules")
	m.AddDir("/p/node_modules")
	if _, err := Verify(m, "/p/node_modules", &orig); !errors.Is(err, ErrChanged) {
		t.Fatalf("inode swap not detected: %v", err)
	}
	if _, err := Verify(m, "/mnt/vol", nil); !errors.Is(err, ErrProtected) {
		t.Fatalf("mount point not refused: %v", err)
	}
}

func TestParseRisk(t *testing.T) {
	for in, want := range map[string]Risk{"safe": Safe, "Caution": Caution, "info": Info} {
		got, err := ParseRisk(in)
		if err != nil || got != want {
			t.Errorf("ParseRisk(%q) = %v %v", in, got, err)
		}
	}
	if _, err := ParseRisk("yolo"); err == nil {
		t.Error("expected error")
	}
}

func TestCheckWindowsSpelling(t *testing.T) {
	bad := []string{
		`\\?\C:\Windows`, `\\.\C:\x`, `//?/C:/x`,
		`C:\Users\me\Documents.`, `C:\Users\me\Documents `,
		`C:\PROGRA~1\x`, `C:\Users\OWENQW~1\AppData`,
	}
	for _, p := range bad {
		if err := checkWindowsSpelling(p); !errors.Is(err, ErrProtected) {
			t.Errorf("checkWindowsSpelling(%q) = %v, want ErrProtected", p, err)
		}
	}
	good := []string{`C:\Users\me\code\app\node_modules`, `C:\Users\me\AppData\Local\Temp\x~y`, `D:\proj\.next`}
	for _, p := range good {
		if err := checkWindowsSpelling(p); err != nil {
			t.Errorf("checkWindowsSpelling(%q) = %v, want nil", p, err)
		}
	}
}

func TestCheckIdentity(t *testing.T) {
	m := fsys.NewMem()
	m.AddDir("/Users/me/Documents").AddDir("/Users/me/code/x")
	g := NewGuard("darwin", "/Users/me", nil)
	docs, _ := m.Lstat("/Users/me/Documents")
	// The protected folder reached through another spelling is refused.
	if err := g.CheckIdentity(m, "/System/Volumes/Data/Users/me/Documents", docs); !errors.Is(err, ErrProtected) {
		t.Fatalf("alias of protected dir allowed: %v", err)
	}
	other, _ := m.Lstat("/Users/me/code/x")
	if err := g.CheckIdentity(m, "/Users/me/code/x", other); err != nil {
		t.Fatalf("ordinary dir refused: %v", err)
	}
}
