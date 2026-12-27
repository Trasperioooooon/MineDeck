//go:build !darwin

package app

import (
	"os"
	"path/filepath"
)

func platformDataDir(flagDir, envDir string) (string, string, error) {
	dir, err := defaultDataDir(flagDir, envDir)
	return dir, "", err
}
func defaultDataDir(flagDir, envDir string) (string, error) {
	if flagDir != "" {
		return filepath.Abs(flagDir)
	}
	if envDir != "" {
		return filepath.Abs(envDir)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	base := filepath.Dir(exe)
	if IsDevBinary(exe, base) {
		if wd, werr := os.Getwd(); werr == nil {
			base = wd
		}
	}
	return filepath.Clean(base), nil
}
