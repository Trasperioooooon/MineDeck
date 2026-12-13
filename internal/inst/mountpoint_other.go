//go:build !linux

package inst

func isMountPoint(string) bool        { return false }
func hasNestedMountPoint(string) bool { return false }
