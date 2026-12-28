package main

import "strings"

const (
	ui       = "界面文字"
	plan     = "操作目录标题与确认内容"
	userErr  = "用户可见的报错"
	task     = "任务日志"
	diag     = "诊断结论"
	host     = "系统通知与原生窗口"
	check    = "代码判定用的文字"
	logText  = "内部日志"
	cli      = "命令行"
	model    = "给模型的提示与工具说明"
	example  = "内置示例或输入样本"
	external = "识别第三方输出的规则"
	offline  = "游戏内消息与导出文件"
	pending  = "待人工判断"
)

var translation = map[string]string{ui: "是", plan: "是", userErr: "是", task: "是", diag: "是", host: "是",
	check: "否", logText: "否", cli: "否", model: "否", example: "否", external: "否", offline: "否", pending: "待定"}

func one(s string, choices ...string) bool {
	for _, v := range choices {
		if v == s {
			return true
		}
	}
	return false
}

func anyCall(l literal, names ...string) string {
	for _, c := range l.calls {
		if one(c, names...) {
			return c
		}
	}
	return ""
}

func classify(l literal) (string, string) {
	switch l.kind {
	case "Objective-C":
		if strings.Contains(l.before, "NSLog(") {
			return logText, "NSLog 输出"
		}
		return host, "macOS 窗口、系统菜单或桥接返回值"
	case "CSS", "HTML text", "HTML attribute":
		if l.kind == "CSS" && strings.HasSuffix(l.before, "=") {
			return check, "CSS 属性选择器"
		}
		return ui, "样式生成内容或页面文本属性 " + l.field
	case "JS string", "JS template", "JS regexp":
		return classifyJS(l)
	default:
		return classifyGo(l)
	}
}

func classifyJS(l literal) (string, string) {
	if l.variable == "AT_BAD" {
		return check, "时间校验常量用于定位错误字段"
	}
	if l.path == "internal/web/ui/js/core/api.js" && one(l.function, "DOMException", "Error") {
		return pending, "请求控制流使用的异常，检查是否被拦截"
	}
	if one(l.before, "===", "!==", "==", "!=", "case") || one(l.after, "===", "!==", "==", "!=") {
		return check, "JS 比较或 case 分支"
	}
	if l.kind == "JS regexp" {
		return check, "JS 正则匹配或替换"
	}
	if l.field == "map key" {
		return check, "对象查找键"
	}
	if one(l.function, "includes", "startsWith", "endsWith", "indexOf", "lastIndexOf", "replace", "replaceAll",
		"split", "match", "search", "RegExp", "has", "get") {
		return check, "JS 匹配调用 " + l.function
	}
	if c := anyCall(l, "toastErr", "ApiError", "Error", "setError", "showError", "fail"); c != "" {
		return userErr, "前端错误入口 " + c
	}
	if one(l.field, "example", "sample") || one(l.variable, "EXAMPLES", "SAMPLES", "SAMPLE_LINE") {
		return example, "示例数据字段"
	}
	if l.field != "" && one(l.field, "text", "aria-label", "title", "placeholder", "label", "data-tip", "tip",
		"reason", "body", "okText", "cancelText") {
		return ui, "界面字段 " + l.field
	}
	if c := anyCall(l, "h", "toast", "el", "setTip", "setAttribute", "text", "setNote", "setDisabled",
		"createTextNode", "append", "add", "push", "confirm"); c != "" {
		return ui, "页面组件 " + c
	}
	module := strings.TrimPrefix(l.path, "internal/web/ui/js/")
	if strings.HasPrefix(module, "pages/") ||
		strings.HasPrefix(module, "kit/") ||
		strings.HasPrefix(module, "shell/") ||
		strings.HasPrefix(module, "parts/") ||
		one(module, "main.js", "core/env.js", "lib/md.js", "lib/props-catalog.js") {
		return ui, "页面、组件或平台文案表 " + module
	}
	return pending, "未识别展示入口 " + module
}

// 先识别判定与外来输入，避免把规则字符串误交给译者。
func goCondition(l literal, call string) (string, string) {
	p, fn := l.path, l.function
	if l.field == "map key" && (strings.HasPrefix(p, "internal/ops/catalog/") ||
		one(p, "internal/cases/anonymize.go", "internal/cases/report.go", "internal/chatai/ask.go",
			"internal/inst/inst.go", "internal/transfer/export.go")) {
		return check, "作为状态、协议或过滤映射的键 " + l.variable
	}
	if one(l.variable, "StartMark", "scheduledLabel", "hostMismatchTitle", "anyVersion", "endServerStopping",
		"deleteHold", "modTrashWhy", "switchBuildHold", "reinstallHold", "libraryDirHold", "FilesJarHold", "FilesUse",
		"StageDir", "blockedHeadVirus", "blockedHeadGone", "blockedHeadGoneLinux") ||
		p == "internal/modcart/modcart.go" && l.variable == "notFound" ||
		p == "internal/cases/anonymize.go" && strings.HasPrefix(l.variable, "Ph") ||
		p == "internal/assistant/redact.go" && strings.HasPrefix(l.variable, "ph") ||
		p == "internal/chatai/ask.go" && fn == "optPrefixOf" {
		return check, "常量参与匹配、索引或保留值判断 " + l.variable
	}
	match := l.compare
	if one(call, "strings.Contains", "strings.HasPrefix", "strings.HasSuffix", "strings.ContainsAny",
		"strings.EqualFold", "strings.Index", "strings.Cut", "strings.Split", "strings.TrimPrefix",
		"strings.TrimSuffix", "bytes.Contains", "bytes.HasPrefix", "regexp.MustCompile", "regexp.Compile",
		"regexp.MatchString") ||
		l.before == "第二参数" && one(call, "strings.ReplaceAll", "strings.Replace") {
		match = call
	}
	if match != "" {
		switch p {
		case "internal/diag/rules.go":
			if strings.HasPrefix(match, "regexp.") || l.value == "所有版本" {
				return external, "解析加载器日志 " + match
			}
		case "internal/ai/capability.go", "internal/frpacct/errors.go", "internal/frpacct/natfrp.go",
			"internal/frpacct/openfrp.go", "internal/tunnel/output.go", "internal/tunnel/run.go",
			"internal/ops/catalog/netifaces.go", "internal/worldimport/scan.go", "internal/cases/anonymize.go":
			if p != "internal/cases/anonymize.go" || strings.HasPrefix(match, "regexp.") {
				return external, "外部响应、设备名或文件名 " + match
			}
		}
		return check, "Go 条件或标记 " + match
	}
	return "", ""
}

func classifyGo(l literal) (string, string) {
	p := l.path
	fn := l.function
	call := ""
	if len(l.calls) > 0 {
		call = l.calls[0]
	}
	if call == "[]byte" && len(l.calls) > 1 {
		call = l.calls[1]
	}
	if cat, why := goCondition(l, call); cat != "" {
		return cat, why
	}
	if one(l.variable, "quotaWords", "contextWords") || call == "containsAny" && p == "internal/ai/ai.go" {
		return external, "按关键词识别模型服务响应 " + l.variable
	}
	if strings.Contains(p, "/dltest/") ||
		strings.Contains(p, "/companiontest/") ||
		strings.Contains(p, "/bridgetest/") ||
		strings.Contains(p, "/sshtest/") {
		return example, "非测试文件中的模拟端响应"
	}
	if one(p, "internal/mcp/rpc.go", "internal/mcp/tools.go", "internal/mcp/http.go") ||
		p == "internal/chatai/companion.go" && fn == "" ||
		fn == "fileReadTool" ||
		fn == "AddToolResults" ||
		p == "internal/assistant/fileread.go" && strings.HasSuffix(l.variable, "Text") {
		return model, "模型或外部工具协议 " + fn
	}
	if strings.HasPrefix(call, "flag.") ||
		strings.HasPrefix(p, "cmd/minedeck/cli_") ||
		one(fn, "usage", "printUsage", "minimizedUsage") {
		return cli, "命令行子命令或帮助"
	}
	if c := anyCall(l, "log.Printf", "log.Print", "log.Println", "log.Fatal", "log.Fatalf", "panic", "s.logf",
		"c.logf", "debugf", "tracef"); c != "" {
		return logText, "运行日志 " + c
	}
	if p == "cmd/minedeck/localsock_unix.go" && call == "fmt.Fprintf" {
		return logText, "本机套接字服务向标准错误输出的退出信息"
	}
	if p == "cmd/minedeck/webviewstatusbar_windows.go" {
		return logText, "设置失败仅记录日志"
	}
	if p == "internal/chatai/chatai.go" && strings.HasPrefix(l.value, "[MineDeck]") {
		return ui, "控制台命令回显"
	}
	if one(fn, "renderReadme", "buildSkinReadme", "writePendingReport", "RenderVariables", "buildPackMcmeta") ||
		p == "internal/chatai/texts.go" ||
		p == "internal/chatai/chatai.go" && one(fn, "limit", "notifyPrivacy", "sayAs", "broadcast") ||
		p == "internal/chatai/companion.go" && one(fn, "NotifyTask", "companionHelp", "quotaMsg") {
		return offline, "游戏聊天或导出包内的静态内容 " + fn
	}
	if one(fn, "diffEnv", "diffMods", "bugSections", "problem", "countMasked", "sections", "ago",
		"text") && strings.HasPrefix(p, "internal/cases/") {
		return diag, "故障报告预览或环境差异 " + fn
	}
	if l.enclosing == "tasks.Warning" ||
		l.enclosing == "tasks.WarnItem" ||
		one(fn, "addCaseWarning", "cfPendingOf", "cfWhySummary", "cfPlacement", "modpackCaseConflicts",
			"installCart") && call != "fmt.Errorf" && call != "ops.Errorf" {
		return task, "任务警告或文件处理记录 " + fn
	}
	if one(call, "s.log", "i.Console.Append") ||
		p == "internal/chatai/view.go" && fn == "describe" ||
		strings.HasPrefix(l.value, "[MineDeck]") ||
		one(fn, "scanServerDir", "inspectJar", "Judge", "LoaderWarn", "keptLabel", "ClosureWith", "diffMods",
			"configFrom", "summarizeSlice") ||
		p == "internal/modcart/closure_local.go" && fn == "check" {
		if call != "fmt.Errorf" && call != "errors.New" && call != "errorf" {
			return ui, "控制台或检查结果 " + fn
		}
	}
	if one(fn, "inspectPE", "inspectELF", "inspectMachO", "inspectExe", "officialURL", "AdoptBlock", "jarLiveWhy",
		"whyLinkFor", "ReinstallBlock", "WorldBusy", "FilesBusy", "voiceBlock", "missingWith", "log4jBusyNote",
		"log4jPendingNote", "log4jFetchErrNote", "saveDirNotAbs", "mapBackendError", "pendingTrustDownload",
		"codeName", "ErrorName", "incomingWhy", "fullErr", "ctxErr", "staleFor", "recoverTx") ||
		strings.HasSuffix(l.variable, ".Err") ||
		call == "fatal" {
		return userErr, "检查失败、错误码或不可用原因 " + fn
	}
	if fn == "pickDirTitle" {
		return host, "系统文件选择器标题"
	}
	if call == "logf" && strings.HasPrefix(p, "internal/hostdlg/") {
		return logText, "文件选择器回退日志"
	}
	return goPresentation(l, call)
}

// 结构体字段与消费方比文案内容可靠，尤其是同名的 Title 和 Note。
func goPresentation(l literal, call string) (string, string) {
	p, fn := l.path, l.function
	if strings.HasPrefix(p, "internal/ops/") {
		if c := anyCall(l, "ops.String", "ops.Integer", "ops.Boolean", "ops.Number", "ops.Array", "ops.Enum"); c != "" {
			return model, "操作参数说明 " + c
		}
		if fn == "cloudOps" && call == "register" {
			return plan, "云服务器操作注册标题"
		}
		if fn == "playerOps" && l.variable == "actions" {
			return plan, "玩家操作表的标题和确认摘要"
		}
		if call == "pathS" || l.field == "Params" {
			return model, "操作参数结构或路径参数说明"
		}
		if l.variable == "lifecycle" {
			switch l.element {
			case 2:
				return plan, "生命周期操作表的 title 字段"
			case 4:
				return model, "生命周期操作表的 desc 字段"
			}
		}
		if one(l.field, "Text", "ConsentText") || one(l.variable, "plan.Consent", "pl.Summary", "pl.Warning") || call == "onlineWarning" {
			return plan, "确认卡同意项或操作警告"
		}
		if one(l.field, "Description", "Desc") {
			return model, "操作目录说明 " + l.field
		}
		if one(l.field, "Title", "Summary", "Warning", "What", "Before", "After", "Consent", "Confirm", "Reason") || one(l.variable, "plan.Warning", "plan.Summary") {
			return plan, "操作展示字段 " + l.field + " " + l.variable
		}
	}
	if c := anyCall(l, "t.AddWarning", "task.AddWarning", "c.Mgr.Tasks.New", "c.Mgr.Tasks.NewWithInfo", "s.spTasks().New", "s.spCheckDisk",
		"c.filesTask", "m.pendingLog"); c != "" {
		return task, "后台任务或警告 " + c
	}
	if one(l.variable, "InstallerStartLog", "createTunnelStepName") || fn == "logLines" {
		return task, "任务步骤或省略行"
	}
	if c := anyCall(l, "i.Console.Append", "con.Append", "m.Console().Append"); c != "" || fn == "javaPrecheckVerdict" {
		return ui, "自有控制台事件 " + fn
	}
	if strings.HasPrefix(p, "internal/diag/") {
		return diag, "排错规则的结论、详情或修复建议"
	}
	if c := anyCall(l, "t.Logf", "task.Logf", "t.appendLog", "t.Warn", "t.Warnf", "t.Warning", "t.Step",
		"t.Progress", "t.ProgressFn", "t.ProgressWith", "t.JavaDownloadProgress", "t.FileDownloadProgress",
		"task.FileDownloadProgress", "t.SetLabel", "t.Fail", "t.Done", "m.Tasks.New", "m.Tasks.NewWithInfo", "c.Tasks.New",
		"tasks.New"); c != "" {
		return task, "任务事件 " + c
	}
	if call == "logf" && (strings.HasPrefix(p, "internal/java/") ||
		strings.HasPrefix(p, "internal/mcsrc/") ||
		strings.HasPrefix(p, "internal/inst/")) {
		return task, "安装进度回调 logf"
	}
	if strings.HasSuffix(l.variable, "Steps") || strings.HasPrefix(p, "internal/tasks/") && fn == "snapshotLogLocked" {
		return task, "任务步骤或快照日志"
	}
	return goMessages(l, call)
}

func goMessages(l literal, call string) (string, string) {
	p, fn := l.path, l.function
	if one(call, "m.UseWorldInstance", "c.Mgr.UseWorldInstance", "localOrRemoteAdminModifyErr") ||
		one(l.variable, "hrNames", "created.msg", "pt.Banned") ||
		strings.HasSuffix(l.variable, "LocalMsg") ||
		one(fn, "shortURL", "CheckBeforeBcrypt") {
		return userErr, "错误响应或操作阻塞原因 " + fn + " " + l.variable
	}
	if p == "internal/inst/import_server_jvm.go" && (strings.HasPrefix(l.variable, "why") ||
		strings.HasPrefix(l.variable, "jvmDenied") ||
		fn == "reportScriptJVM") {
		return task, "导入启动参数时的保留或跳过原因"
	}
	if p == "internal/serverpack/sanitize.go" && l.variable != "" {
		return ui, "制作服务端包时显示的排除原因 " + l.variable
	}
	if p == "internal/worldimport/compat.go" && l.field == "Msg" {
		return ui, "地图兼容性检查与确认说明"
	}
	if strings.HasPrefix(p, "internal/worldimport/") && l.field == "Msg" ||
		strings.HasPrefix(p, "internal/cloudssh/") && l.field == "Detail" {
		return userErr, "导入或远程连接失败字段 " + l.field
	}
	if p == "internal/chatai/command.go" && fn != "" {
		return model, "游戏助手命令参数的校验反馈 " + fn
	}
	if p == "internal/inst/install.go" && l.variable == "motd" ||
		fn == "platformName" ||
		p == "internal/java/java.go" && l.field == "label" {
		return ui, "平台名称或默认输入值 " + fn
	}
	if fn == "NeoInstallerArtifact" && one(l.variable, "sha", "note") {
		return task, "安装器工件的下载来源和校验说明"
	}
	if call == "t.NetRetry" || fn == "SwitchLine" || p == "internal/java/java.go" && l.variable == "why" {
		return task, "下载事件或回退原因 " + fn
	}
	if p == "internal/frpacct/errors.go" ||
		p == "internal/frpacct/tunnels.go" && one(fn, "findCreated", "CreateTunnel", "ImportTunnel") ||
		p == "internal/frpacct/openfrp_auth.go" ||
		one(fn, "credLocked", "expire", "checkExe", "planAdoptium", "newFetchFail", "sanitizeNetErr",
			"writeForbiddenHost", "volumeLabel", "localOrRemoteAdminModifyErr") ||
		one(l.variable, "javaDownloadHint", "javaMarkCleanHint") ||
		one(call, "sanitizeSymlinkTarget", "validateSymlinkGraph", "verifyExtractedSymlinksOnDisk") {
		return userErr, "服务响应、下载或校验的错误说明 " + fn
	}
	if one(fn, "errorForOS", "startBusyMsg", "brokenSettingsReason", "formatJavaCheckErr", "archiveHint",
		"javaFilesLostWhy", "httpStatusHint", "frpcBlockedHintFor", "UnreadableHintReason", "UnreadableReason",
		"statusHint", "failText", "NameWhy", "Problem", "errString", "HRText", "startEarlyExitMsg") ||
		one(l.variable, "startEarlyExitMsg", "WorldTxUnreadable") {
		return userErr, "构造错误原因 " + fn + " " + l.variable
	}
	if one(fn, "Error", "Hint", "ErrorHint") {
		return userErr, "错误方法 " + fn
	}
	if c := anyCall(l, "errorf", "newErr", "Errorf", "ErrBadRequest", "fsErr", "ErrNotFound", "hinted",
		"newErrHint", "wrapUpdateFallbackHint", "writeRPCError", "verifyRemoteAdminCurrentPassword", "fmt.Errorf",
		"errors.New", "ops.Errorf", "http.Error", "writeErr", "writeError", "errhint.New", "errhint.Wrap",
		"errhint.With", "errhint.WithHint", "localOrRemoteAdminErr", "headlessUnsupportedErr",
		"unsupportedOnLinuxMsg"); c != "" {
		return userErr, "错误返回或提示 " + c
	}
	if strings.HasPrefix(p, "internal/errhint/") || one(l.field, "Error", "Hint", "LocalMsg") {
		return userErr, "错误提示字段或 errhint"
	}
	if p == "cmd/minedeck/defender_windows.go" {
		return userErr, "系统排除项操作的错误与处理建议"
	}
	if strings.HasPrefix(p, "cmd/minedeck/") && p != "cmd/minedeck/main.go" ||
		strings.HasPrefix(p, "internal/machost/") ||
		strings.HasPrefix(p, "internal/hostdlg/") {
		return host, "桌面宿主窗口、托盘或对话框"
	}
	if one(p, "internal/assistant/prompt.go", "internal/assistant/guide.go", "internal/assistant/capability.go",
		"internal/assistant/pack.go", "internal/chatai/prompt.go") {
		return model, "助手上下文及指令"
	}
	if strings.HasPrefix(p, "internal/fakeserver/") {
		return example, "模拟服务端数据"
	}
	if one(p, "internal/mcsrc/registry.go", "internal/ai/presets.go", "internal/companion/texts.go",
		"internal/chatai/recognize.go", "internal/musicshare/status.go",
		"internal/cloudconn/state.go") && l.function != "checkVersions" {
		return ui, "产品展示名称、描述或状态 " + l.field
	}
	if one(fn, "planWarnings", "previewFromInstance", "previewFromDraft", "LoaderWarn", "exactNote",
		"notFoundNote", "blockText", "evaluate", "relation", "planMapping", "settingSuggestions", "playerNotes",
		"playNotes", "hardcoreNote", "classifySingleCore", "resolveDependencyGraph", "buildPackWarnings",
		"checkCandidate", "worldRootChecks", "modChecks", "supportOf", "describeRoot", "targetLabel", "StateText",
		"featureName", "ChannelLabel", "ModeName", "DeviceName") {
		return ui, "预览、兼容性说明或状态名称 " + fn
	}
	if one(fn, "Summary", "onlineWarning", "createChanges", "lineChange", "schedText",
		"undoLineChange") && strings.HasPrefix(p, "internal/ops/") {
		return plan, "操作预览 " + fn
	}
	return goDomain(l)
}

// 领域专用的回调和数据表。缺少明确归属的值交给人工核对。
func goDomain(l literal) (string, string) {
	p, fn, v := l.path, l.function, l.variable
	if one(fn, "ServerUnknownError", "unrecognizedPackError", "ValidVoiceHost") || anyCall(l, "fatal") != "" {
		return userErr, "启动或输入失败说明 " + fn
	}
	if v == "fileReadSchema" {
		return model, "文件读取工具的参数定义"
	}
	if fn == "fatal" && anyCall(l, "exec.Command") != "" {
		return host, "启动失败时由宿主显示的提示"
	}
	if fn == "exportDirExample" {
		return ui, "文件夹输入框的示例"
	}
	if fn == "shortList" {
		return task, "交接包日志的文件列表摘要"
	}
	if fn == "filesMgrOps" && one(l.value, "新建文件夹", "新建文件") {
		return plan, "操作表中的新建项目标题"
	}
	if fn == "musicOps" && l.field == "Pre" || fn == "PreviewInstall" && v == "p.Files" {
		return check, "复查安装前文件清单时使用的缺省值"
	}
	if fn == "BuildMrpack" && anyCall(l, "safeFileStem") != "" {
		return offline, "导出文件默认名称"
	}
	if fn == "actor" && strings.Contains(p, "/mcp/") {
		return model, "外部工具调用方标识"
	}
	if one(v, "OptPrivate", "OptHelp", "OptAsk", "OptQuota") && p == "internal/chatai/ask.go" ||
		fn == "filesPrint" ||
		p == "internal/ops/catalog/files.go" && v == "state" ||
		one(v, "PendingReportFile", "ModTrashDir", "TrashDir") {
		return check, "固定选项、前置条件或文件标识 " + v + " " + fn
	}
	if strings.HasPrefix(p, "internal/instfiles/") && (strings.HasPrefix(strings.ToLower(v), "why") ||
		one(fn, "ownRootWhy", "shellScriptWhy", "treeWhy", "containsOwn", "midFileWhy", "planCompress", "zipEntries",
			"ownDirs", "check")) {
		return userErr, "文件操作拒绝原因 " + fn + v
	}
	if strings.HasPrefix(p, "internal/secret/") && strings.HasPrefix(v, "hint") ||
		strings.HasSuffix(v, "TooLarge") ||
		one(l.field, "Step", "Err") ||
		one(v, "localMsg", "whyLANNoRead", "whyLANNoWrite", "spLocalOnly", "proxySubServerHoldMsg",
			"ErrExportDirMissing", "frpcDownloadHint", "frpcDamagedHint", "whyStopping", "whyReplacing", "whyRestoring",
			"whyNotOwner", "whyCanceling", "whyGone", "bedrockMsg", "structureMsg") {
		return userErr, "操作限制或失败原因 " + v + l.field
	}
	if strings.HasSuffix(fn, "Err") ||
		one(fn, "parseArgs", "FormatError", "resolveMacDataDir", "profile", "checkSSHLocked", "ReadLocalURL",
			"redirectTargetDesc", "notPublicName", "errSeveralWorlds", "CheckLevelName", "CheckLevelNameData",
			"resolveLocalSource", "runningElsewhere", "Restart", "restartGaveUp", "PendingWorldTx", "unreadableError",
			"KeyFileProblem", "truncatedAt", "spareUnsureFrpc", "openfrpExitReason", "checkFrpc", "worldTooLargeFor",
			"scanPathCtx", "singleNBT", "busyWhy", "noPath", "worldScanLocalMsgFor", "unsupportedOnLinuxMsgFor",
			"portOwnerUnknownNote", "openErrText", "validateAndNormalizeSkinPNG", "readOverride", "readRegularLimited",
			"readApproved", "checkServerDirPortsNonLocal", "checkTransferPackPortsNonLocal", "checkModpackPortsNonLocal") ||
		anyCall(l, "r.only", "barePathErr", "c.Mgr.BeginWorldChangeInstance", "m.BeginWorldChangeInstance",
			"m.BeginWorldChange", "m.UseWorld") != "" {
		return userErr, "失败原因或资源占用说明 " + fn
	}
	if fn == "LineDiff" ||
		p == "internal/assistant/fileread.go" && strings.Contains(v, ".Proposal") ||
		p == "internal/ops/catalog/inst_reinstall.go" && fn == "registerReinstallOps" {
		return plan, "操作预览或文件变更说明 " + fn
	}
	if one(l.field, "Actor", "Detail") && strings.HasPrefix(p, "internal/web/") ||
		one(fn, "deviceFromUA", "handleLogin", "handleLogout", "handleAuthSessionRevoke", "handleLocalPasswd",
			"handleLocalConfigUpdate", "flushSuppressedLocked", "itoaCountSummary", "RecordFailure",
			"RotateAfterPasswordChange", "recordCurrentPwFail") {
		return ui, "访问记录的设备或事件摘要 " + fn
	}
	return goDomainText(l)
}

func goDomainText(l literal) (string, string) {
	p, fn, v := l.path, l.function, l.variable
	if one(v, "steps", "whyCoreTaken", "launchTailReinstall", "launchTailInstall") || one(fn, "ImportModpackAsync", "SwitchBuildAsync", "javaRequiredBy", "skippedFiles", "notTakenWhy", "shortNamesOf", "applyServerProps", "NonLoopbackDebugJVMWarning", "applyServerPack", "runInstaller", "taskCancelOps", "runVoiceSetup", "runTunnelMoveTask", "startAnalysis", "runVerify", "runRestore", "runImport", "runExport", "StagePack", "StageClient", "packPath", "downloadAll", "cfWhy", "pendingReason") {
		return task, "安装、导入或导出任务的步骤及记录 " + fn
	}
	if one(fn, "onDown", "onEvent", "onWelcome", "HandleEvent") && p == "internal/companion/service.go" ||
		one(fn, "capThink", "title", "cleanUploadName", "SourceName", "supported", "loaderName", "installView",
			"ScanLaunchers", "inspectLauncherSave", "coreLabel", "onOff", "kindName", "searchNoun", "versionList",
			"detectVLANName", "moveProviderTitle", "platformTitle", "voiceProvTitle", "SlotsForMC", "selectionInfo",
			"mixedServerNote", "vanillaBesideNote", "suggestName", "recordedBuildNote", "craftBukkitFixNote",
			"log4jXMLConflictParts", "customLog4jConflictParts", "log4jFixOnDiskLocked", "reportMigratedLog4j",
			"runBatNote", "collectSafeConfigOverrides", "BuildPlan", "summarize", "OSVersion", "disambiguateTunnelName",
			"voicePort", "platformTitle") ||
		one(v, "weekdays", "schedTypeNames", "SystemWarning", "DomesticNote", "selfNote", "parentNote", "typeTitles",
			"log4jQuietNote", "log4jDropNote") ||
		strings.HasPrefix(v, "l.NatFrp.") ||
		strings.HasPrefix(v, "l.OpenFrp.") ||
		p == "internal/chatai/command.go" && one(l.field, "Title", "Usage", "Limit") {
		return ui, "配置、检查结果或状态说明 " + fn + " " + v
	}
	if one(fn, "maskMarks", "formatHostFile", "orderedResults", "outcomeText", "applyResolution", "dataBlock",
		"companionLines", "gameInfo", "summary", "runCommand", "companionAct", "pingTool", "addUser", "settleWait") ||
		one(v, "fileDataBegin", "interruptedText") ||
		strings.HasPrefix(l.value, `{"type"`) && strings.Contains(p, "ai/") {
		return model, "对话上下文或模型工具结果 " + fn
	}
	if one(fn, "newConfigProps", "writeUnresolvedReport", "ensureAdoptedEULA", "writeRunBat", "writeRunSh",
		"ExportName", "spFileName") ||
		one(v, "ReadmeName", "eulaText", "craftBukkitLog4jBody", "MoreHint") ||
		p == "internal/chatai/command.go" && l.field == "Does" ||
		strings.HasPrefix(l.value, "# 用户已在") {
		return offline, "写入文件或游戏帮助的内容 " + fn + v
	}
	return pending, strings.Join(strings.Fields("需核对消费方 "+fn+" "+strings.Join(l.calls, "/")+" "+v+" "+l.field), " ")
}

// 首期展示项由 markFirst 核对。这里分配其余领域及先于翻译处理的依赖。
func phaseOf(l literal, c string) int {
	p := strings.TrimPrefix(l.path, "internal/web/ui/js/")

	if c == check {
		switch p {
		case "kit/toast.js", "core/env.js", "pages/home/cards.js", "pages/home/notices.js", "internal/ops/ops.go", "internal/diag/diag.go":
			return 1
		case "pages/task/index.js":
			if !strings.Contains(l.value, "复制") && l.value != "下载服务端核心" {
				return 1
			}
			return 2
		case "internal/diag/rules.go":
			if l.value == "服务器的端口" {
				return 1
			}
		case "parts/create/submit.js", "internal/ops/catalog/instances.go":
			if one(l.value, "原版", "插件", "模组", "服务器名称", "最大内存") {
				return 1
			}
		case "internal/musicshare/watch.go", "internal/cases/anonymize.go":
			if strings.Contains(l.value, "MineDeck") {
				return 1
			}
		}
	}
	if c == external && one(p, "internal/frpacct/errors.go", "internal/frpacct/natfrp.go",
		"internal/frpacct/openfrp.go", "internal/ops/catalog/netifaces.go") {
		return 1
	}
	if c == external && p == "parts/net-panel.js" {
		return 1
	}
	if c == check && p == "internal/ops/catalog/instances.go" && one(l.value, "未占用", "已占用") {
		return 1
	}
	if c == host || c == cli || strings.HasPrefix(p, "cmd/") {
		return 5
	}
	if c == offline {
		return 4
	}
	if c == diag || c == model || c == plan {
		return 4
	}

	for _, prefix := range []string{"pages/new/", "parts/create/", "pages/task/", "internal/tasks/",
		"internal/transfer/", "internal/toolbox/", "internal/ops/catalog/modcart", "internal/ops/catalog/inst_build",
		"pages/import/", "pages/toolbox/", "parts/mod-cart", "parts/world-file", "internal/mcsrc/", "internal/java/",
		"internal/dl/", "internal/mod", "internal/serverpack/", "internal/worldimport/", "internal/inst/import",
		"internal/inst/create.go", "internal/inst/install", "internal/inst/launch_", "internal/inst/log4j_flags",
		"internal/inst/adopt", "internal/jvmscript/", "internal/serverprops/", "internal/launch/", "internal/forgeinstaller/"} {
		if strings.HasPrefix(p, prefix) {
			return 2
		}
	}
	for _, prefix := range []string{"pages/news/", "pages/inst/ext-", "shell/assistant", "parts/case-",
		"parts/feedback", "internal/ai/", "internal/assistant/", "internal/diag/", "internal/companion/",
		"internal/chatai/", "internal/music", "internal/case"} {
		if strings.HasPrefix(p, prefix) {
			return 4
		}
	}
	if strings.HasSuffix(p, ".css") ||
		strings.HasPrefix(p, "internal/inst/") ||
		strings.HasPrefix(p, "internal/instfiles/") ||
		strings.HasPrefix(p, "internal/web/") ||
		strings.HasPrefix(p, "internal/ops/catalog/") ||
		strings.HasSuffix(p, ".js") ||
		strings.HasPrefix(p, "internal/cloud") ||
		strings.HasPrefix(p, "internal/tunnel/") ||
		strings.HasPrefix(p, "internal/frpacct/") {
		return 3
	}
	return 4
}
