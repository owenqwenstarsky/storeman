package safety

import "path/filepath"

// protectedPaths lists paths Storeman refuses to delete outright. Top-level
// directories and volume roots are refused separately by Check.
func protectedPaths(goos, home string, env func(string) string) []string {
	if env == nil {
		env = func(string) string { return "" }
	}
	j := func(p ...string) string {
		if home == "" {
			return ""
		}
		return filepath.Join(append([]string{home}, p...)...)
	}
	common := []string{home}
	switch goos {
	case "darwin":
		return append(common,
			j("Library"), j("Library", "Caches"), j("Library", "Application Support"),
			j("Library", "Containers"), j("Library", "Developer"), j("Library", "Logs"),
			j("Library", "Mobile Documents"), j("Library", "CloudStorage"),
			j("Documents"), j("Desktop"), j("Downloads"), j("Pictures"), j("Music"), j("Movies"),
			j(".Trash"), j(".ssh"), j(".gnupg"), j(".config"), j(".local"), j(".cache"),
			"/System/Library", "/Library/Caches", "/Applications/Utilities",
			"/private/var", "/private/etc", "/private/tmp", "/usr/local", "/opt/homebrew",
		)
	case "windows":
		sysRoot := env("SystemRoot")
		return append(common,
			j("AppData"), j("AppData", "Local"), j("AppData", "Roaming"), j("AppData", "LocalLow"),
			j("AppData", "Local", "Temp"), j("Documents"), j("Desktop"), j("Downloads"),
			j("Pictures"), j("Music"), j("Videos"), j("OneDrive"), j(".ssh"),
			env("LOCALAPPDATA"), env("APPDATA"), env("ProgramData"), env("ProgramFiles"),
			env("ProgramFiles(x86)"), sysRoot,
			join(sysRoot, "System32"), join(sysRoot, "SysWOW64"), join(sysRoot, "WinSxS"),
			join(sysRoot, "Temp"),
		)
	default:
		return append(common,
			j(".config"), j(".local"), j(".local", "share"), j(".local", "state"), j(".cache"),
			j(".ssh"), j(".gnupg"), j("Documents"), j("Desktop"), j("Downloads"),
			j("Pictures"), j("Music"), j("Videos"),
			"/usr/local", "/usr/lib", "/usr/bin", "/usr/share", "/var/lib", "/var/log",
			"/var/cache", "/etc/systemd",
		)
	}
}

func join(base, p string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(base, p)
}
