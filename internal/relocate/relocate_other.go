//go:build !windows

package relocate

type knownDirs struct {
	Desktop   string
	Downloads string
	Documents string
}

func platformKnownDirs() knownDirs                { return knownDirs{} }
func platformDriveInfo(string) (driveKind, int64) { return driveMissing, 0 }
func createDesktopShortcut(string, string) error  { return errNotSupported }
func startRelocateScript(string, string, string, int) error {
	return errNotSupported
}
