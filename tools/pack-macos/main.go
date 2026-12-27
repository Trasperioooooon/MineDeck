// Command pack-macos 从仓库根目录构建自用的 Apple 芯片应用包。
// 每次打包先从同一检出重新将工具编译到仓库外，再在根目录执行该工具并指定 -out。
package main

import (
	"bytes"
	"debug/macho"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"minedeck/internal/app"
)

func main() {
	out := flag.String("out", "", "仓库外尚不存在的 MineDeck.app 路径")
	flag.Parse()
	if err := pack(*out); err != nil {
		fmt.Fprintln(os.Stderr, "pack-macos:", err)
		os.Exit(1)
	}
}

// 在解析过的父目录创建新包。已有的应用可能还在运行，不能就地覆盖。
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
	// 在不区分大小写的文件系统上，用目录身份判断祖先关系。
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
	return filepath.Join(parent, filepath.Base(out)), nil
}

func run(tool string, args ...string) error {
	cmd := exec.Command(tool, args...)
	if tool == "go" {
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "MACOSX_DEPLOYMENT_TARGET=13.0",
			"CGO_CFLAGS=-O2 -g -mmacosx-version-min=13.0", "CGO_LDFLAGS=-O2 -g -mmacosx-version-min=13.0")
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func pack(out string) error {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return fmt.Errorf("请在 Apple 芯片的 Mac 上打包")
	}
	target, err := destination(out)
	if err != nil {
		return err
	}
	template, err := os.ReadFile("deploy/macos/Info.plist")
	if err != nil {
		return err
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		return fmt.Errorf("目标应用包已存在或无法访问")
	}
	tmp, err := os.MkdirTemp(filepath.Dir(target), ".minedeck-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	bundle := filepath.Join(tmp, "MineDeck.app")
	contents := filepath.Join(bundle, "Contents")
	binDir := filepath.Join(contents, "MacOS")
	if err = os.MkdirAll(binDir, 0755); err != nil {
		return err
	}
	plist := filepath.Join(contents, "Info.plist")
	if err = os.WriteFile(plist, bytes.ReplaceAll(template, []byte("@VERSION@"), []byte(app.Version)), 0644); err != nil {
		return err
	}
	if err = run("/usr/bin/plutil", "-lint", plist); err != nil {
		return err
	}
	if err = copyResources(filepath.Join(contents, "Resources")); err != nil {
		return err
	}
	bin := filepath.Join(binDir, "MineDeck")
	if err = run("go", "build", "-o", bin, "./cmd/minedeck"); err != nil {
		return err
	}
	if err = checkWindow(bin); err != nil {
		return err
	}
	if err = run("/usr/bin/codesign", "--force", "--sign", "-", "--identifier", "com.minedeck.app", bundle); err != nil {
		return err
	}
	if err = run("/usr/bin/codesign", "--verify", "--strict", "--verbose=2", bundle); err != nil {
		return err
	}
	return os.Rename(bundle, target)
}

// 应用图标由 Info.plist 的 CFBundleIconFile 指定。菜单栏图标由 internal/machost 按名称加载，
// 文件名以 Template 结尾时系统按模板图处理。三个文件由 tools/mac-icon/draw.py 生成。
var resources = []string{"MineDeck.icns", "StatusTemplate.png", "StatusTemplate@2x.png"}

func copyResources(dir string) error {
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	for _, name := range resources {
		data, err := os.ReadFile(filepath.Join("deploy", "macos", name))
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			return err
		}
	}
	return nil
}

// 无 cgo 的构建只能打开浏览器，不应作为自用窗口版交付。
func checkWindow(bin string) error {
	f, err := macho.Open(bin)
	if err != nil {
		return err
	}
	defer f.Close()
	libs, err := f.ImportedLibraries()
	if err != nil {
		return err
	}
	for _, lib := range libs {
		if filepath.Base(lib) == "WebKit" {
			return nil
		}
	}
	return fmt.Errorf("未链接 WebKit，请启用 cgo 构建窗口版")
}
