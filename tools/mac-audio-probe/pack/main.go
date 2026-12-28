// Command pack 在仓库根目录构建独立的音频验证应用，输出到仓库外。
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func main() {
	out := flag.String("out", "", "仓库外尚不存在的 .app 路径")
	flag.Parse()
	if err := pack(*out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// 与 tools/pack-macos 一样，按目录身份检查父目录，避免符号链接和大小写别名。
func destination(out string) (string, error) {
	out = filepath.Clean(out)
	if filepath.Ext(out) != ".app" || filepath.Base(out) == ".app" {
		return "", fmt.Errorf("请指定 -out 应用包路径")
	}
	root, err := os.Stat(".")
	if err != nil {
		return "", err
	}
	parent, err := filepath.Abs(filepath.Dir(out))
	if err != nil {
		return "", err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	for dir := parent; ; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			return "", err
		}
		if os.SameFile(root, info) {
			return "", fmt.Errorf("输出目录须在仓库外")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	target := filepath.Join(parent, filepath.Base(out))
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		return "", fmt.Errorf("目标应用包已存在或无法访问")
	}
	return target, nil
}

func run(tool string, args ...string) error {
	cmd := exec.Command(tool, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if tool == "go" {
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH="+runtime.GOARCH, "CGO_ENABLED=1", "MACOSX_DEPLOYMENT_TARGET=13.0",
			"CGO_CFLAGS=-O2 -g -mmacosx-version-min=13.0", "CGO_LDFLAGS=-O2 -g -mmacosx-version-min=13.0")
	}
	return cmd.Run()
}

func pack(out string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("请在 Mac 上打包")
	}
	target, err := destination(out)
	if err != nil {
		return err
	}
	data, err := os.ReadFile("tools/mac-audio-probe/Info.plist")
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(target), ".minedeck-audio-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	bundle := filepath.Join(tmp, "MineDeck 音频验证.app")
	contents := filepath.Join(bundle, "Contents")
	bin := filepath.Join(contents, "MacOS", "MineDeckAudioProbe")
	if err = os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
		return err
	}
	plist := filepath.Join(contents, "Info.plist")
	if err = os.WriteFile(plist, data, 0644); err != nil {
		return err
	}
	if err = run("/usr/bin/plutil", "-lint", plist); err != nil {
		return err
	}
	if err = run("go", "build", "-o", bin, "./tools/mac-audio-probe"); err != nil {
		return err
	}
	if err = run("/usr/bin/codesign", "--force", "--sign", "-", "--identifier", "com.minedeck.audio-probe", bundle); err != nil {
		return err
	}
	if err = run("/usr/bin/codesign", "--verify", "--deep", "--strict", "--verbose=2", bundle); err != nil {
		return err
	}
	return os.Rename(bundle, target)
}
