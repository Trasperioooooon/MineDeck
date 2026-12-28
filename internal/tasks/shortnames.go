package tasks

import (
	"fmt"
	"strings"
)

// ShortNames 写进任务日志的文件清单：最多列 max 个，多的说一共几个。
func ShortNames(items []string, max int) string {
	return ShortNamesOf(items, len(items), max)
}

// ShortNamesOf 同 ShortNames，total 是一共几个（items 可能只记了前面一部分）。
func ShortNamesOf(items []string, total, max int) string {
	shown := items[:min(len(items), max)]
	if total <= len(shown) {
		return strings.Join(shown, "、")
	}
	return strings.Join(shown, "、") + fmt.Sprintf("、…等 %d 个", total)
}
