package forgeinstaller

import (
	"slices"
	"strings"
	"testing"
)

// 安装器输出里的网络问题（测试报告 B-01）：一段异常栈只算一次（包括 Caused by 里才出现超时的），记下最近的下载地址；
// 正常的输出不算。
func TestInstallerNetWatch(t *testing.T) {
	lines := []string{
		"Considering library net.neoforged:coremods:7.0.3",
		"  Downloading library from https://maven.neoforged.net/releases/net/neoforged/coremods/7.0.3/coremods-7.0.3.jar",
		"java.net.SocketTimeoutException: Connect timed out",
		"at java.base/sun.nio.ch.NioSocketImpl.timedFinishConnect(NioSocketImpl.java:546)",
		"at net.minecraftforge.installer.DownloadUtils.downloadLibrary(DownloadUtils.java:149)",
		"Considering library net.neoforged:bus:8.0.2",
		"  Downloading library from https://maven.neoforged.net/releases/net/neoforged/bus/8.0.2/bus-8.0.2.jar",
		"java.io.IOException: 下载失败",
		"at net.minecraftforge.installer.DownloadUtils.download(DownloadUtils.java:200)",
		"Caused by: java.net.SocketTimeoutException: Connect timed out",
		"... 12 more",
		"java.net.UnknownHostException: libraries.minecraft.net",
		"Downloaded library from https://bmclapi2.bangbang93.com/maven/foo.jar",
		"The server installed successfully",
	}
	var w installerNet
	var got []string
	for _, l := range lines {
		if what := w.line(strings.TrimSpace(l)); what != "" {
			got = append(got, w.host+" "+what)
		}
	}
	want := []string{"maven.neoforged.net 连接超时", "maven.neoforged.net 连接超时", "libraries.minecraft.net 连不上"}
	if !slices.Equal(got, want) {
		t.Fatalf("认出的网络问题：%q，应为 %q", got, want)
	}
	if w.host != "bmclapi2.bangbang93.com" {
		t.Fatalf("最近的下载地址：%q", w.host)
	}
}

// 安装器以 0 退出不等于装好了：老版本 Forge 的安装器证书预检失败时，打两行提示就以 0 退出，什么都没装。
// 这几段输出是实测里原样留下来的。
func TestInstallerSaid(t *testing.T) {
	feed := func(lines ...string) installerSaid {
		var s installerSaid
		for _, ln := range lines {
			s.line(ln)
		}
		return s
	}
	// 证书预检失败、什么都没装就退出（Forge 1.16.5，重试的那一次）
	aborted := feed(
		"JVM info: Temurin - 1.8.0_512 - 25.512-b09",
		"Host: files.minecraftforge.net [198.18.1.87]",
		"Error checking https://files.minecraftforge.net/: Remote host terminated the handshake",
		"Failed to validate certificates for https://files.minecraftforge.net/ this typically means you have an outdated java.",
		"If instalation fails try updating your java!",
	)
	if err := aborted.err(); err == nil || !strings.Contains(err.Error(), "什么都没装") {
		t.Errorf("证书预检失败又没说装成功，要算这一次失败（好让外面重试）：%v", err)
	}
	// 正常装完（Forge、NeoForge 的安装器结尾都是这两行）
	ok := feed("Target Directory: .", "The server installed successfully", "You can delete this installer file now if you wish")
	if err := ok.err(); err != nil || !ok.success {
		t.Errorf("正常装完不该算失败：%v %+v", err, ok)
	}
	// 证书那两行出现过，但后面照常装完了：以装完为准
	if err := feed("Failed to validate certificates for https://x/ this typically means you have an outdated java.", "The server installed successfully").err(); err != nil {
		t.Errorf("提示过证书问题但最后装成了，不算失败：%v", err)
	}
	// 报了安装出错、又没说装成功：算失败（Forge 2.0 / NeoForge）
	if err := feed(
		"Target Directory: .",
		"These libraries failed to download. Try again.",
		"There was an error during installation",
	).err(); err == nil || !strings.Contains(err.Error(), "There was an error during installation") {
		t.Errorf("报了安装出错又没说装成功，应算失败：%v", err)
	}
	// Forge 1.x 与其余几句官方出错/中止提示，没说成功时都算失败
	for _, msg := range []string{
		"There was an error during server installation",
		"A problem installing was detected, install cannot continue",
		"A problem installing the server was detected, server install cannot continue",
		"Due to java limitation, please do not run this jar in a folder ending with !",
	} {
		if err := feed("Target Directory: .", msg).err(); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("输出 %q 且没说成功，应算失败：%v", msg, err)
		}
	}
	// 中途下载重试打了异常栈、校验失败，最后仍装成了：不算失败
	if err := feed(
		"java.net.SocketTimeoutException: connect timed out",
		"\tat java.net.PlainSocketImpl.socketConnect(Native Method)",
		"Download failed: Checksum invalid, deleting file:",
		"The server installed successfully",
	).err(); err != nil {
		t.Errorf("中途有异常栈但最后装成功，不算失败：%v", err)
	}
	// 出现过失败句，但后面仍说了成功：以成功为准
	if err := feed("There was an error during installation", "The server installed successfully").err(); err != nil {
		t.Errorf("前面出过失败句但最后装成功，不算失败：%v", err)
	}
	// 带 Error 字样但不是安装出错总结句：不拦
	if err := feed(
		"Error checking https://files.minecraftforge.net/: Remote host terminated the handshake",
		"Done.",
	).err(); err != nil {
		t.Errorf("仅带 Error 字样而非安装出错总结句，不应拦：%v", err)
	}
	// 没见过成功那句话、也没有已知报错（不认识的安装器版本）：不拦，只由调用方提醒一句
	unknown := feed("Target Directory: .", "Done.")
	if err := unknown.err(); err != nil || unknown.success {
		t.Errorf("不认识的输出不该拦：%v %+v", err, unknown)
	}
}
