// Package forgeinstaller 运行 Forge 和 NeoForge 官方安装器，预下载和缓存依赖库，保留安装日志。
// inst 包在新建服务器、重新安装核心和切换构建时调用本包。transfer 包导入交接包时使用本包解析原版服务端路径。
// 本包不下载安装器 jar，不查找或核对启动文件，也不管理实例的生命周期。
package forgeinstaller

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/errhint"
	"minedeck/internal/procutil"
	"minedeck/internal/tasks"
)

// Run 以匹配的 Java 运行 Forge/NeoForge 官方安装器（--installServer）。
// 加固：共享库缓存复用 + 镜像参数（--mirror 指向 BMCLAPI）+ 网络抖动自动重试 + 失败时保留安装日志。
func Run(ctx context.Context, t *tasks.Task, javaExe, dir, installerJar string, copyFileContext CopyFileFunc) error {
	installerPath := filepath.Join(dir, installerJar)
	// B5-32：依赖库先由 MineDeck 自己下进共享缓存（见 installer_libs.go），下面再放进服务器文件夹
	if err := prefetchInstallerLibraries(ctx, t, dir, installerPath); err != nil {
		return err
	}
	restoreCachedLibraries(ctx, t, dir, installerPath, copyFileContext)
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		if attempt > 1 {
			t.Logf("安装器第 %d 次重试（多为瞬时网络问题，已下载的库会被复用）...", attempt)
			t.NetRetry("", fmt.Sprintf("安装器出错退出，第 %d 次重试", attempt))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		}
		lastErr = runInstallerOnce(ctx, t, javaExe, dir, installerJar)
		// 无论成败，立即把校验通过的依赖库回收到共享缓存，防止失败清理目录后重复下载
		harvestInstalledLibraries(dir, installerPath)
		if lastErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			PreserveLog(dir, installerJar)
			return ctx.Err()
		}
	}
	if savedLog := PreserveLog(dir, installerJar); savedLog != "" {
		t.Logf("安装器日志已保存到：%s", savedLog)
		return errhint.Wrap(fmt.Errorf("安装器多次运行失败：%w。安装日志已保存到 %s，也可在「设置 → 下载与网络」中切换下载源后重试。", lastErr, savedLog), "可以在「设置 → 下载与网络」切换下载源重试，或查看已保存的安装日志")
	}
	return errhint.Wrap(fmt.Errorf("安装器多次运行失败：%w。可在「设置 → 下载与网络」中切换下载源后重试，或展开任务日志查看输出。", lastErr), "可以在「设置 → 下载与网络」切换下载源重试，或查看安装日志")
}

// installerArgs 跑安装器的参数。--mirror 只给认它的：老式安装器（1.7.10 到 1.12.2 的 14.23.5.2847）没有这个选项，带上就报
// 「'mirror' is not a recognized option」退出，这些版本用默认的下载源一直装不上。2026-12-22 抽查了 1.7.10 到 26.3 的 108 个
// 安装器，老式的 44 个都不认，新的 64 个都认。
func installerArgs(dir, installerJar string) []string {
	args := []string{"-jar", installerJar, "--installServer", "."}
	if !app.OfficialOnly() && !legacyInstaller(filepath.Join(dir, installerJar)) {
		args = append(args, "--mirror", "https://bmclapi2.bangbang93.com/maven/")
	}
	return args
}

func runInstallerOnce(ctx context.Context, t *tasks.Task, javaExe, dir, installerJar string) error {
	cctx, cancel := context.WithTimeout(ctx, 40*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, javaExe, installerArgs(dir, installerJar)...)
	cmd.Dir = dir
	cmd.Env = procutil.JavaEnv()
	procutil.HideWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return errhint.Wrap(fmt.Errorf("无法启动安装器: %w", err), "请检查所选 Java 能不能用，或者是不是被安全软件拦住了")
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var nw installerNet
	var said installerSaid
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n ")
		if strings.TrimSpace(line) != "" {
			t.Logf("[安装器] %s", line)
			said.line(line)
			if what := nw.line(line); what != "" {
				t.NetRetry(nw.host, what)
			}
		}
	}
	// 输出没读完（某一行长得离谱、管道出错）：后面的话没看到，不能拿「没说装成功」下结论。
	// 剩下的输出读掉扔了，免得安装器卡在写不进去的管道上。
	scanErr := sc.Err()
	if scanErr != nil {
		t.Logf("⚠ 安装器的输出没有读完（%v），装没装成只能看它的退出码", scanErr)
		_, _ = io.Copy(io.Discard, stdout)
	}
	if err := cmd.Wait(); err != nil {
		return errhint.Wrap(fmt.Errorf("安装器退出异常: %w", err), "可以在「设置 → 下载与网络」切换下载源重试，或查看安装日志")
	}
	if scanErr != nil {
		return nil
	}
	if err := said.err(); err != nil {
		return err
	}
	if !said.success {
		t.Logf("⚠ 安装器正常退出了，但没有看到它说安装成功。服务器开不起来的话，可以在服务器详情页的「···」里重新安装核心")
	}
	return nil
}

// installerFailSaid 官方安装器在安装失败或中止时输出的总结句。
// 依据（对照官方安装器源码）：
//   - Forge 2.0（MinecraftForge/Installer 2.0 分支 SimpleInstaller.java）与 NeoForge
//     （neoforged/LegacyInstaller main 分支 SimpleInstaller.java）：动作返回失败时输出
//     "There was an error during installation"，抛异常时输出 "A problem installing was detected, install cannot continue"
//     （源码中这两处后接 System.exit(1)）；安装器路径含 "!/" 时输出
//     "Due to java limitation, please do not run this jar in a folder ending with !" 后直接 return（以 0 退出）。
//   - Forge 1.x（MinecraftForge/Installer 1.x 分支 SimpleInstaller.java）：对应为
//     "There was an error during server installation"、"A problem installing the server was detected, server install cannot continue"
//     及同一句 "Due to java limitation..."。
//
// 不匹配泛泛包含 error / Exception 的行：安装器下载重试时会打印异常栈，最后仍可能正常装完。
var installerFailSaid = []string{
	"There was an error during installation",
	"There was an error during server installation",
	"A problem installing was detected",
	"A problem installing the server was detected",
	"Due to java limitation, please do not run this jar in a folder ending with !",
}

// installerSaid 安装器的输出里和「到底装成没有」有关的几类总结句。
// 进程以 0 退出不等于装好了：老版本 Forge 的安装器开头会先连一下 files.minecraftforge.net 验证书，
// 这一步失败（网络一抖就会）它打两行提示就以 0 退出，什么都没装；路径含 "!/" 时也会打一句提示直接 return；
// 其余情况即使输出里已经宣告安装失败，若进程因包装脚本或异常原因仍以 0 退出，同样不能当成装好了。
// 第一次安装时这会在后面找启动文件的地方报出来；可要是发生在重试的那一次，上一次已经把启动文件解出来了，
// 后几步要生成的库却没有，只看退出码就会把这半截安装当成装好的，服务器一开就崩（实测遇到过：Forge 1.16.5 的交接包导入）。
type installerSaid struct {
	success   bool   // 说了「The server installed successfully」
	certAbort bool   // 说了证书校验没过
	failLine  string // 第一次见到的宣告安装出错的那一行
}

func (o *installerSaid) line(s string) {
	if strings.Contains(s, "installed successfully") {
		o.success = true
	}
	if strings.Contains(s, "Failed to validate certificates") {
		o.certAbort = true
	}
	if o.failLine == "" {
		for _, kw := range installerFailSaid {
			if strings.Contains(s, kw) {
				o.failLine = strings.TrimSpace(s)
				break
			}
		}
	}
}

// err 以 0 退出以后还要不要算失败。分三种情况：
//   - 说了装成功：不算失败（即使前面下载重试时打过异常栈或错误提示）；
//   - 没说装成功，但输出了证书预检失败或安装出错总结句：算失败，交由 Run 走现有重试与保留安装日志；
//   - 既没说装成功、也没见到已知的出错总结句：不拦（没法保证每个版本的安装器成功时都说同一句话），调用方只记一行提醒。
func (o installerSaid) err() error {
	if o.success {
		return nil
	}
	if o.certAbort {
		return fmt.Errorf("安装器连不上 Forge 的服务器（证书校验没过），什么都没装就退出了")
	}
	if o.failLine != "" {
		return fmt.Errorf("安装器以 0 退出，但输出里报了安装出错：%s", o.failLine)
	}
	return nil
}

// installerNet 从安装器的输出里认出网络问题（测试报告 B-01：NeoForge 安装器直连 maven.neoforged.net，
// 每次连接超时等 30 秒，界面上只看到进度不动）：记下最近一行提到的下载地址；一段异常栈只算一次。
type installerNet struct {
	host    string // 最近提到的下载地址（主机名）
	inTrace bool   // 正在一段已经算过的异常栈里
}

var (
	installerURL    = regexp.MustCompile(`https?://([^/\s"'<>]+)`)
	installerNetErr = regexp.MustCompile(`(?i)SocketTimeoutException|timed out|ConnectException|UnknownHostException|NoRouteToHostException`)
	installerNoHost = regexp.MustCompile(`UnknownHostException:\s*([A-Za-z0-9.-]+)`)
)

// line 看一行输出（已去掉首尾空白）：是一次新的网络问题时返回是什么问题，否则返回空串。
func (w *installerNet) line(s string) string {
	if m := installerURL.FindStringSubmatch(s); m != nil {
		w.host = m[1]
	} else if m := installerNoHost.FindStringSubmatch(s); m != nil {
		w.host = m[1]
	}
	// 异常栈的后续行（at …、Caused by …、... 12 more）还算同一段；别的行另起一段
	cont := strings.HasPrefix(s, "at ") || strings.HasPrefix(s, "Caused by") || strings.HasPrefix(s, "...") || strings.HasPrefix(s, "Suppressed")
	if !cont {
		w.inTrace = false
	}
	if w.inTrace || !installerNetErr.MatchString(s) {
		return ""
	}
	w.inTrace = true
	if strings.Contains(strings.ToLower(s), "timed out") || strings.Contains(s, "SocketTimeoutException") {
		return "连接超时"
	}
	return "连不上"
}
