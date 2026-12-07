package scan

import "path/filepath"

// SystemExcludes returns pseudo/virtual or duplicate locations that should
// never be walked on the given OS.
func SystemExcludes(goos string) []string {
	switch goos {
	case "linux":
		return []string{"/proc", "/sys", "/dev", "/run", "/var/lib/docker/overlay2"}
	case "darwin":
		// /System/Volumes holds the firmlinked Data volume (a duplicate view
		// of /Users, /Applications, ...) plus VM/Preboot volumes.
		return []string{"/System/Volumes", "/Volumes", "/dev", "/net", "/home", "/private/var/vm"}
	default:
		return nil
	}
}

// HomeExcludes returns locations under home that project hunting should
// skip by default: OS-managed app data, trash, and photo libraries.
func HomeExcludes(goos, home string) []string {
	j := func(p ...string) string { return filepath.Join(append([]string{home}, p...)...) }
	switch goos {
	case "darwin":
		return []string{j("Library"), j(".Trash"), j("Pictures", "Photos Library.photoslibrary"), j("Music"), j("Movies")}
	case "windows":
		return []string{j("AppData"), j("OneDrive")}
	default:
		return []string{j(".local", "share", "Trash"), j(".cache")}
	}
}
