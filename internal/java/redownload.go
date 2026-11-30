package java

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
)

// fetchRuntimeTo 下载并解压指定大版本的便携 Java 到 dest 目录（测试可替换为离线假实现）。
var fetchRuntimeTo = defaultFetchRuntimeTo

func defaultFetchRuntimeTo(ctx context.Context, major int, dest string, logf func(string, ...any), prog dl.Progress) error {
	if err := autoInstallErr(major); err != nil {
		return err
	}
	errs, ok := fromAdoptiumBuildsTo(ctx, major, dest, logf, prog)
	if ok {
		return nil
	}
	if err := fromMojangTo(ctx, major, dest, logf, prog); err == nil {
		return nil
	} else {
		errs = append(errs, fmt.Errorf("Mojang 运行时: %w", err))
	}
	rawErr := fmt.Errorf("Java %d 全部下载源均失败: %w", major, errors.Join(errs...))
	if ctx.Err() != nil {
		return rawErr
	}
	return errhint.Wrap(rawErr, javaDownloadHint)
}

// RedownloadPortable 重新下载并替换 MineDeck 的便携 Java（v3.3.0 B5-36）：
//  1. 先下载并解压到旁边的临时文件夹 runtimes/.java-N-redownload，下载期间不动原 runtimes/java-N；
//  2. 对临时文件夹跑一次 java -version 检查，确认能启动且大版本正确，不通过则清理临时目录并保留原目录；
//  3. 调 beforeSwap 再次确认没有开着的服务器正在使用它；
//  4. 通过备份改名替换 runtimes/java-N（失败自动回滚），保持路径不变，已配置该 Java 的服务器无需改设置；
//  5. 替换成功后把检查缓存置为通过。
func RedownloadPortable(ctx context.Context, major int, beforeSwap func(dir string) error, onCheckStep func(), logf func(string, ...any), prog dl.Progress) error {
	if major < 8 || major > maxPortableMajor {
		return fmt.Errorf("不支持重新下载 Java %d", major)
	}
	ensureMu.Lock()
	defer ensureMu.Unlock()
	activeDownloads.Add(1)
	defer activeDownloads.Add(-1)

	if Removing(major) {
		return fmt.Errorf("Java %d 正在卸载，请稍后再试", major)
	}
	if err := os.MkdirAll(app.RuntimesDir, 0o755); err != nil {
		return fmt.Errorf("准备运行时目录失败：%w", err)
	}

	dest := Dir(major)
	tmpDir := filepath.Join(app.RuntimesDir, fmt.Sprintf(".java-%d-redownload", major))
	oldDir := filepath.Join(app.RuntimesDir, fmt.Sprintf(".java-%d-old", major))
	_ = os.RemoveAll(tmpDir)
	defer func() { _ = os.RemoveAll(tmpDir) }()

	logf("开始重新下载 Java %d 到临时目录（检查通过后再替换）", major)
	if err := fetchRuntimeTo(ctx, major, tmpDir, logf, prog); err != nil {
		return err
	}

	if onCheckStep != nil {
		onCheckStep()
	}
	logf("正在检查新下载的 Java %d 是否可以正常启动…", major)
	chk := checkExe(ctx, homeExe(tmpDir), major, true)
	if !chk.OK {
		clearCachedJavaZips(major)
		return fmt.Errorf("新下载的 Java %d 未通过启动检查：%s", major, chk.Reason)
	}

	if beforeSwap != nil {
		if err := beforeSwap(dest); err != nil {
			return err
		}
	}

	_ = os.RemoveAll(oldDir)
	hadOld := false
	if _, err := os.Lstat(dest); err == nil {
		if err := os.Rename(dest, oldDir); err != nil {
			return fmt.Errorf("替换 Java %d 失败（文件可能正被运行中的服务器占用）：%w", major, err)
		}
		hadOld = true
	}
	if err := os.Rename(tmpDir, dest); err != nil {
		if hadOld {
			_ = os.Rename(oldDir, dest)
		}
		return fmt.Errorf("启用新下载的 Java %d 失败：%w", major, err)
	}
	_ = os.Remove(incompleteMark(major))
	if hadOld {
		_ = os.RemoveAll(oldDir)
	}
	storeCheck(Exe(major), CheckResult{OK: true})
	logf("Java %d 已重新下载并通过检查：%s", major, Exe(major))
	return nil
}

// clearCachedJavaZips 当解压出来的 Java 校验失败时，清掉 cache/java 下同大版本的旧压缩包，避免下次继续解坏包。
func clearCachedJavaZips(major int) {
	if app.CacheDir == "" {
		return
	}
	dir := filepath.Join(app.CacheDir, "java")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("openjdk%d", major)
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		if strings.HasPrefix(strings.ToLower(e.Name()), prefix) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
