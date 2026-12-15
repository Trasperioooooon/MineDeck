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
// Velocity 4.0 起要 Java 25，写死的 21 起不来（UnsupportedClassVersionError）。这里分清两个数：
//
//   - 这个版本真的要求的最低 Java（ProxyNeedJava）：先问 Fill v3（版本信息里的 java.version.minimum），问不到时用本次运行里
//     问到过的，再不行按版本号推（velocityJavaByVersion）；不知道时是 0。判断「现有的 Java 够不够」只能用它。
//   - MineDeck 替用户挑的（ProxyJava）：FixedJava 和上面那个里大的。新建、接管、导入时没有指定 Java 就用它。
//     只往上加、不往下降：Velocity 3.x 照旧用 21。
//
// Waterfall 不问，算不知道：Fill 给它每个版本都写 8，而 1.21 的 jar 里主类是 Java 11 的、另有五百多个类是 Java 17 的
// （2026-12-13 看过 615 这个构建），替用户挑时照旧用 17。

// proxyJavaTimeout 问一次 Fill 最多等多久。问不到只是退回按版本号推，不值得让新建、接管停在那里等。
var proxyJavaTimeout = 10 * time.Second // 是变量：测试里改短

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

// velocityJavaByVersion 按版本号推 Velocity 要的最低 Java，照 Fill v3 在 2026-12-13 写的；比 4 更新的按 25，没列的返回 0（不知道）。
func velocityJavaByVersion(ver string) int {
	majorStr, rest, _ := strings.Cut(ver, ".")
	minorStr, _, _ := strings.Cut(rest, ".")
	major, err := strconv.Atoi(majorStr)
	if err != nil {
		return 0
	}
	minor, _ := strconv.Atoi(minorStr)
	switch {
	case major >= 4:
		return 25
	case major == 3 && minor >= 5:
		return 21
	case major == 3 && minor >= 3:
		return 17
	case major == 3 && minor >= 1:
		return 11
	}
	return 0
}

// ProxyNeedJava 代理类核心的 ver 这个版本真的要求的最低 Java 大版本（见文件开头），把依据记进日志；不知道返回 0，非代理类也是 0。
// 出错只有一种：ctx 被取消或到了总时限，调用方应当直接结束。问 PaperMC 自己的那点时限到了不算出错，按问不到处理。
func ProxyNeedJava(ctx context.Context, core Core, ver string, logf func(string, ...any)) (int, error) {
	if core != CoreVelocity {
		return 0, ctx.Err()
	}
	ver = strings.TrimSpace(ver)
	need, err := fillMinJava(ctx, "velocity", ver)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err == nil {
		logf("代理端 %s %s 需要 Java %d 或更高（来自 PaperMC 的版本信息）", core, ver, need)
		return need, nil
	}
	if need = ProxyNeedJavaCached(core, ver); need > 0 {
		logf("没能从 PaperMC 查到 %s %s 需要的 Java（%v），按需要 Java %d 或更高处理", core, ver, err, need)
	} else {
		logf("没能从 PaperMC 查到 %s %s 需要的 Java（%v）", core, ver, err)
	}
	return need, nil
}

// ProxyNeedJavaCached 同 ProxyNeedJava，但不联网：用本次运行里问到过的，没有就按版本号推。
func ProxyNeedJavaCached(core Core, ver string) int {
	if core != CoreVelocity {
		return 0
	}
	ver = strings.TrimSpace(ver)
	if n, ok := fillJavaSeen.Load("velocity/" + ver); ok {
		return n.(int)
	}
	return velocityJavaByVersion(ver)
}

// ProxyJava 没有指定 Java 时，代理类核心的 ver 这个版本用哪个大版本（见文件开头），把依据记进日志。非代理类返回 0。出错同 ProxyNeedJava。
func ProxyJava(ctx context.Context, core Core, ver string, logf func(string, ...any)) (int, error) {
	fixed := FixedJavaOf(core)
	if fixed == 0 {
		return 0, nil
	}
	need, err := ProxyNeedJava(ctx, core, ver, logf)
	if err != nil {
		return 0, err
	}
	major := max(fixed, need)
	logf("代理端 %s 使用 Java %d", core, major)
	return major, nil
}

// ProxyJavaCached 同 ProxyJava，但不联网（见 ProxyNeedJavaCached）。非代理类返回 0。
func ProxyJavaCached(core Core, ver string) int {
	return max(FixedJavaOf(core), ProxyNeedJavaCached(core, ver))
}
