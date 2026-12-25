// Package sidecheck 判断整合包里的模组是不是只在客户端用（只读 jar，不执行任何东西）。
//
// 分四层，先到先得：
//   - 声明：整合包清单写的 env.server、mods.toml 的 clientSideOnly、fabric.mod.json / quilt.mod.json 的 environment，
//     以及「必需、而且写明只在客户端」的依赖；
//   - 名单：双端都要的（一律留着）、纯客户端的、只给客户端界面用的库（留给依赖图决定）；
//   - 内容：读 class 常量池和注解、mixin 配置，看有没有注册方块物品网络包、服务端数据、服务端入口，
//     还是满篇 net/minecraft/client 而又没有服务端内容；
//   - 依赖图：被留下的模组依赖的救回来，只被客户端模组依赖的库也剔掉。
//
// 判不准就留着（宁可多留，不误删）。每个模组最后归到三栏之一（Group）：服务端也要的、只给客户端的、拿不准的。
// 工具箱的「整合包转服务端包」用它；以后导入整合包时想提示客户端模组，也可以直接调 AnalyzeDir。
//
// 算法和名单来自作者先前的独立转换工具（已归档），照三个样本整合包调出来的那几个模组 ID 已去掉。
package sidecheck

import "minedeck/internal/modinfo"

// Disposition 一个模组放不放在服务端。
type Disposition string

const (
	DispositionKeep       Disposition = "keep"        // 服务端留着
	DispositionClientOnly Disposition = "client-only" // 只在客户端用，服务端可以禁用
)

// Layer 结论是哪一层下的。
type Layer string

const (
	LayerL1            Layer = "L1"             // 声明
	LayerL2            Layer = "L2"             // class、mixin、数据文件
	LayerL3            Layer = "L3"             // 纯客户端名单
	LayerDepChain      Layer = "dep-chain"      // 依赖图
	LayerWhitelist     Layer = "whitelist"      // 双端必留名单
	LayerSidednessRisk Layer = "sidedness-risk" // 双端模组，但有没加保护的客户端引用
	LayerDefaultKeep   Layer = "default-keep"   // 没有确凿证据，留着
)

// Group 给人看的三栏。
type Group string

const (
	GroupServer Group = "server" // 服务端也要的
	GroupClient Group = "client" // 只给客户端的
	GroupUnsure Group = "unsure" // 拿不准的
)

// Dep 依赖（同 modinfo）。
type Dep = modinfo.Dep

// MixinConfig jar 里的一份 mixin 配置（*.mixins.json）。
type MixinConfig struct {
	Path    string   `json:"path"`
	Env     string   `json:"env,omitempty"` // client、server 或空
	Package string   `json:"package,omitempty"`
	Common  []string `json:"common,omitempty"` // mixins 段，两端都加载
	Client  []string `json:"client,omitempty"`
	Server  []string `json:"server,omitempty"`
}

// JarJarEntry jar 里套着的 jar（META-INF/jarjar、META-INF/jars、META-INF/core、mod.jar）读出来的要点。
type JarJarEntry struct {
	Path                     string   `json:"path"`
	ModID                    string   `json:"modId,omitempty"`
	Also                     []string `json:"also,omitempty"`
	Loader                   string   `json:"loader,omitempty"`
	Env                      string   `json:"env,omitempty"`
	HasServerData            bool     `json:"hasServerData,omitempty"`
	HasNonTagServerData      bool     `json:"hasNonTagServerData,omitempty"`
	HasGameplayRegs          bool     `json:"hasGameplayRegs,omitempty"`
	HasOnlyClientMixins      bool     `json:"hasOnlyClientMixins,omitempty"`
	HasClientEntrypointOnly  bool     `json:"hasClientEntrypointOnly,omitempty"`
	HasServerEntrypoint      bool     `json:"hasServerEntrypoint,omitempty"`
	CommonMixinClientTargets []string `json:"commonMixinClientTargets,omitempty"`
	ClassCount               int      `json:"classCount,omitempty"`
	ClientClassCount         int      `json:"clientClassCount,omitempty"`
}

// ModMetadata 一个 jar 的声明：modinfo 读出来的那些，加上 mixin 配置的内容和 jar 里套的 jar。
type ModMetadata struct {
	File           string              `json:"file"`
	RelPath        string              `json:"relPath,omitempty"`
	Size           int64               `json:"size"`
	Disabled       bool                `json:"disabled,omitempty"`
	Loader         string              `json:"loader"` // neoforge、forge、neoforge+forge、fabric、quilt、coremod、unknown
	ID             string              `json:"id,omitempty"`
	Name           string              `json:"name,omitempty"`
	Version        string              `json:"version,omitempty"`
	Env            string              `json:"env,omitempty"` // Fabric / Quilt 的 environment：client、server、*
	ClientSideOnly bool                `json:"clientSideOnly,omitempty"`
	DisplayTest    string              `json:"displayTest,omitempty"`
	Also           []string            `json:"also,omitempty"`
	Deps           []Dep               `json:"deps,omitempty"`
	Entrypoints    map[string][]string `json:"entrypoints,omitempty"`
	Mixins         []string            `json:"mixins,omitempty"`
	MixinConfigs   []MixinConfig       `json:"mixinConfigs,omitempty"`
	NestedJars     []JarJarEntry       `json:"nestedJars,omitempty"`
	Err            string              `json:"err,omitempty"`
}

// ScanSignals 从 jar 的条目、class 常量池、注解和 mixin 配置里收集到的证据。
type ScanSignals struct {
	legacyModID              string   // 旧版 Forge 允许只在主类注解里写模组 ID
	legacyClientEntry        bool     // 旧版 Forge 将尝试加载已被专用服务端剔除的入口
	ServerDataDirs           []string `json:"serverDataDirs,omitempty"`
	GameplayRegs             []string `json:"gameplayRegs,omitempty"`
	ClientClassRefs          []string `json:"clientClassRefs,omitempty"`
	UnguardedClientRefs      []string `json:"unguardedClientRefs,omitempty"`
	IsolatedClientRefs       []string `json:"isolatedClientRefs,omitempty"`
	CommonMixinClientTargets []string `json:"commonMixinClientTargets,omitempty"`
	HasOnlyClientMixins      bool     `json:"hasOnlyClientMixins,omitempty"`
	HasCoremod               bool     `json:"hasCoremod,omitempty"`
	HasUnguardedModClientRef bool     `json:"hasUnguardedModClientRef,omitempty"`
	HasServerEntrypoint      bool     `json:"hasServerEntrypoint,omitempty"`
	HasClientEntrypointOnly  bool     `json:"hasClientEntrypointOnly,omitempty"`
	ClassCount               int      `json:"classCount"`
	ClientClassCount         int      `json:"clientClassCount"`
	ServerClassCount         int      `json:"serverClassCount"`
	DataFileCount            int      `json:"dataFileCount"`
	OuterDataFileCount       int      `json:"outerDataFileCount"`
	OuterNonTagDataFileCount int      `json:"outerNonTagDataFileCount"`
	HasNonTagServerData      bool     `json:"hasNonTagServerData,omitempty"`
	AssetFileCount           int      `json:"assetFileCount"`
	MaxClassJavaMajor        int      `json:"maxClassJavaMajor,omitempty"`
}

// IndexHint 整合包清单里关于这个文件的说法（mrpack 的 env）。
type IndexHint struct {
	RelPath   string `json:"relPath"`
	EnvClient string `json:"envClient,omitempty"`
	EnvServer string `json:"envServer,omitempty"`
}

// ModInput AnalyzeFiles 要看的一个 jar。
type ModInput struct {
	Path    string
	RelPath string
	Hint    *IndexHint
}

// AnalyzeOptions 整包分析的选项。
type AnalyzeOptions struct {
	IndexHints  map[string]IndexHint
	Workers     int    // 同时读几个 jar；0 按 CPU 数（2 到 8）
	Loader      string // 目标加载器。未知时保留跨加载器的分类信息
	LegacyForge bool   // 旧版 Forge 按 mcmod.info 识别，忽略同包的新版声明
}

// ModReport 一个 jar 的结论。
type ModReport struct {
	Meta              ModMetadata `json:"meta"`
	Signals           ScanSignals `json:"signals"`
	Disposition       Disposition `json:"disposition"`
	Confidence        string      `json:"confidence,omitempty"` // high、medium、low
	Layer             Layer       `json:"layer,omitempty"`
	Reasons           []string    `json:"reasons,omitempty"` // 中文理由
	SidednessRisk     bool        `json:"sidednessRisk,omitempty"`
	SidednessEvidence []string    `json:"sidednessEvidence,omitempty"`
	DepChainRemovedBy []string    `json:"depChainRemovedBy,omitempty"`
}

// Group 这个模组归在哪一栏：只给客户端的（把握只有「中」的除外）、拿不准的、服务端也要的。见包注释。
func (r ModReport) Group() Group {
	switch {
	case r.Disposition == DispositionClientOnly && r.Confidence == "medium":
		return GroupUnsure
	case r.Disposition == DispositionClientOnly:
		return GroupClient
	case r.SidednessRisk || r.Meta.Err != "":
		return GroupUnsure
	case r.Layer == LayerDefaultKeep && r.Signals.ClientClassCount > 0:
		return GroupUnsure
	}
	return GroupServer
}

// DefaultDisable 按分类默认要不要在服务端禁用：结论是只在客户端用的就禁用（拿不准的那栏里，把握为「中」的客户端模组也禁用）。
func (r ModReport) DefaultDisable() bool { return r.Disposition == DispositionClientOnly }

// PackWarning 整包分析时值得提醒的事。
type PackWarning struct {
	Severity string   `json:"severity"` // high、medium、info
	Code     string   `json:"code"`     // sidedness-risk、missing-dependency、parse-error
	ModID    string   `json:"modId,omitempty"`
	File     string   `json:"file,omitempty"`
	Message  string   `json:"message"`
	Evidence []string `json:"evidence,omitempty"`
}

// PackReport 整包的结论。
type PackReport struct {
	Mods               []ModReport   `json:"mods"`
	KeptCount          int           `json:"keptCount"`
	ClientOnlyCount    int           `json:"clientOnlyCount"`
	SidednessRiskCount int           `json:"sidednessRiskCount"`
	Warnings           []PackWarning `json:"warnings,omitempty"`
}
