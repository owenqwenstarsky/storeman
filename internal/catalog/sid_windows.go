//go:build windows

package catalog

import "golang.org/x/sys/windows"

// currentUserSID returns the current user's SID string (used to locate the
// per-user Recycle Bin folder).
func currentUserSID() string {
	tok := windows.GetCurrentProcessToken()
	u, err := tok.GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}
