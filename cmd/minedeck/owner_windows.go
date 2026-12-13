//go:build windows

package main

func defaultCLIEUid() int {
	return -1
}

func defaultCLIStatOwner(_ string) (uid int, exists bool, err error) {
	return 0, false, nil
}

func defaultCLILookupUser(_ int) string {
	return ""
}
