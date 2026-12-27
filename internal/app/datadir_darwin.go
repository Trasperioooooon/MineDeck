package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"minedeck/internal/macpath"
)

func appBundle(exe string) string {
	mac := filepath.Dir(exe)
	contents := filepath.Dir(mac)
	bundle := filepath.Dir(contents)
	if filepath.Base(mac) == "MacOS" && filepath.Base(contents) == "Contents" && strings.EqualFold(filepath.Ext(bundle), ".app") {
		return bundle
	}
	return ""
}

func underBundle(path string) bool {
	for dir := path; ; dir = filepath.Dir(dir) {
		if strings.EqualFold(filepath.Ext(dir), ".app") {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

func resolveMacDataDir(exe, flagDir, envDir string) (string, string, error) {
	path, source := flagDir, "-datadir"
	if path == "" {
		path, source = envDir, EnvDataDir
	}
	if path == "" {
		if appBundle(exe) != "" {
			home, err := os.UserHomeDir()
			if err != nil || !filepath.IsAbs(home) {
				return "", "", errors.New("无法确定用户主目录")
			}
			path, source = filepath.Join(home, "Library", "Application Support", "MineDeck"), "应用程序支持"
		} else {
			path, source = filepath.Dir(exe), "程序所在目录"
			if IsDevBinary(exe, path) {
				if wd, err := os.Getwd(); err == nil {
					path, source = wd, "开发工作目录"
				}
			}
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", "", err
	}
	real, err := macpath.RealPathStrict(abs)
	if err != nil {
		return "", "", err
	}
	// 同时拒绝显式包路径和通过链接进入应用包的路径，避免更新时丢失数据。
	if underBundle(abs) || underBundle(real) {
		return "", "", errors.New("数据目录不能位于应用程序包内")
	}
	return abs, source, nil
}

func platformDataDir(flagDir, envDir string) (string, string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	exe, err = macpath.RealPathStrict(exe)
	if err != nil {
		return "", "", err
	}
	return resolveMacDataDir(exe, flagDir, envDir)
}
