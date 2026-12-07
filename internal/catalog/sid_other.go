//go:build !windows

package catalog

func currentUserSID() string { return "" }
