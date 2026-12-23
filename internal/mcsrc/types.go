// Package mcsrc 封装六种服务端核心的版本列表与下载直链解析，
// 全部支持 BMCLAPI 国内镜像与官方源的双源故障转移。
package mcsrc

type Core string

const (
	CoreVanilla   Core = "vanilla"
	CorePaper     Core = "paper"
	CorePurpur    Core = "purpur"
	CoreForge     Core = "forge"
	CoreNeoForge  Core = "neoforge"
	CoreFabric    Core = "fabric"
	CoreLeaves    Core = "leaves"
	CoreFolia     Core = "folia"
	CoreMohist    Core = "mohist"
	CoreBanner    Core = "banner"
	CoreVelocity  Core = "velocity"
	CoreWaterfall Core = "waterfall"
	CoreOther     Core = "other"
)

type MCVersion struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Latest      bool   `json:"latest"`
	ReleaseTime string `json:"releaseTime,omitempty"` // 官方发布时间（Mojang 清单原样 ISO 8601）；上游无时间的核心留空
	Order       int    `json:"order,omitempty"`       // Mojang 官方版本清单中的顺序（从 1 起，数字越小越新；不在清单里为 0 省略）
}

type BuildInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
}

// Artifact 描述一个待下载的服务端文件（多源 + 校验信息）。
type Artifact struct {
	URLs     []string
	SHA1     string
	SHA256   string
	MD5      string
	FileName string
	MinSize  int64
	// Build 实际选中的构建号，通用 jar 型核心才填（见 GenericArtifact）。没指定构建时取的是当时最新的那个，
	// 装的人要把它记下来，以后才能按原样重新安装；拿它再调 GenericArtifact 得到的是同一个文件
	Build string
	// Note 下载之前要记进任务日志的一句，比如这份校验值是从哪来的（NeoForge 安装器）；没有就是空串
	Note string
}
