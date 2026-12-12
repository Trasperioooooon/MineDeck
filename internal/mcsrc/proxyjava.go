package mcsrc

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"minedeck/internal/dl"
)

// 代理端该用哪个 Java。代理端的版本号是它自己的，不能查 Minecraft 的官方元数据，以前每种写死一个（FixedJava）。
// Velocity 4.0 起要 Java 25，写死的 21 起不来（UnsupportedClassVersionError），所以改成：取 FixedJava 和这个版本
// 要的最低 Java 里大的那个。只往上加、不往下降：老版本照旧用 FixedJava，和以前一样。
//
// 「这个版本要的最低 Java」先问 Fill v3（版本信息里的 java.version.minimum），问不到时用本次运行里问到过的，
// 再不行按版本号推（velocityJavaByVersion）。Waterfall 不问：Fill 给它每个版本都写 8，而 1.21 的 jar 里
// 主类是 Java 11 的、另有五百多个类是 Java 17 的（2026-12-13 看过 615 这个构建），写死的 17 才对。

// proxyJavaTimeout 问一次 Fill 最多等多久。问不到只是退回按版本号推，不值得让新建、接管停在那里等。
const proxyJavaTimeout = 10 * time.Second

// fillJavaSeen 本次运行里从 Fill 看到过的最低 Java：键是「项目/版本」，值是 int。给不能联网的 MinJavaCached 用。
var fillJavaSeen sync.Map

// fillVersionInfo Fill v3 里一个版本的信息，版本列表和单个版本两个接口给的是同一种。构建的信息里没有 Java 这一项。
type fillVersionInfo struct {
	ID   string `json:"id"`
	Java struct {
		Version struct {
			Minimum int `json:"minimum"`
		} `json:"version"`
	} `json:"java"`
}

// noteJava 记下这个版本要的最低 Java，返回它；没写或者不像 Java 大版本时不记，返回 0。
func (v fillVersionInfo) noteJava(project, ver string) int {
	n := v.Java.Version.Minimum
	if n < 8 || n > 40 {
		return 0
	}
	fillJavaSeen.Store(project+"/"+ver, n)
	return n
}

// fillMinJava 问 Fill v3 这个版本要的最低 Java。
func fillMinJava(ctx context.Context, project, ver string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, proxyJavaTimeout)
	defer cancel()
	var resp struct {
		Version fillVersionInfo `json:"version"`
	}
	if err := dl.FetchJSON(ctx, []string{fillRoot + project + "/versions/" + url.PathEscape(ver)}, &resp); err != nil {
		return 0, err
	}
	if n := resp.Version.noteJava(project, ver); n > 0 {
		return n, nil
	}
	return 0, fmt.Errorf("版本信息里没有写")
}

// velocityJavaByVersion 按版本号推 Velocity 要的最低 Java，只认得比 FixedJava 高的（4.0 起 25）；别的返回 0。
func velocityJavaByVersion(ver string) int {
	major, _, _ := strings.Cut(ver, ".")
	if n, err := strconv.Atoi(major); err == nil && n >= 4 {
		return 25
	}
	return 0
}

// ProxyJava 代理类核心的 ver 这个版本该用哪个 Java 大版本（见文件开头），把依据记进日志。非代理类返回 0。
func ProxyJava(ctx context.Context, core Core, ver string, logf func(string, ...any)) int {
	fixed := FixedJavaOf(core)
	if fixed == 0 {
		return 0
	}
	ver = strings.TrimSpace(ver)
	if core == CoreVelocity {
		need, err := fillMinJava(ctx, "velocity", ver)
		if err != nil {
			major := ProxyJavaCached(core, ver)
			logf("没能从 PaperMC 查到 %s %s 需要的 Java（%v），按 Java %d 准备", core, ver, err, major)
			return major
		}
		if need > fixed {
			logf("代理端 %s %s 需要 Java %d（来自 PaperMC 的版本信息）", core, ver, need)
			return need
		}
	}
	logf("代理端 %s 使用 Java %d", core, fixed)
	return fixed
}

// ProxyJavaCached 同 ProxyJava，但不联网：用本次运行里问到过的，没有就按版本号推。非代理类返回 0。
func ProxyJavaCached(core Core, ver string) int {
	major, ver := FixedJavaOf(core), strings.TrimSpace(ver)
	if core != CoreVelocity {
		return major
	}
	if n, ok := fillJavaSeen.Load("velocity/" + ver); ok {
		return max(major, n.(int))
	}
	return max(major, velocityJavaByVersion(ver))
}
