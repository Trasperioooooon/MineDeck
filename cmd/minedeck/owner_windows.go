//go:build windows

package main

func ensureDataDirOwnerForRoot(_, _ string) error {
	return nil
}
