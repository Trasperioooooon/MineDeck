package instfiles

import (
	"fmt"
	"os"
	"strings"

	"minedeck/internal/winname"
)

// NameWhy 一个新名字（一段，不带路径）能不能用；不能返回一句短的原因（界面在行里那一格放得下）。
// 规矩同 internal/winname，不看现在是不是 Windows：服务器文件夹以后要打交接包、搬到别的电脑上，名字在哪里都得能用。
func NameWhy(name string) string {
	switch {
	case name == "":
		return "请输入名称"
	case len(name) > 255:
		return "名称太长"
	case strings.TrimRight(name, ". ") != name:
		return "不能以点或空格结尾"
	case winname.Reserved(name):
		return "不能使用 Windows 设备名"
	case !winname.OK(name):
		return `不能含 < > : " / \ | ? *`
	}
	return ""
}

// Sibling 文件夹 dir（绝对路径）里有没有和 name 同名的（不分大小写），有就返回它在磁盘上的名字。
// 只差大小写的两个名字在 Windows 上是同一个文件；在 Mac、Linux 上分得开，但打交接包搬到 Windows 上会撞，一律当重名。
func Sibling(dir, name string) (string, bool) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range ents {
		if strings.EqualFold(e.Name(), name) {
			return e.Name(), true
		}
	}
	return "", false
}

// Numbered 文件夹 dir 里给 name 找一个没被占的名字：name、「名字 (2).扩展名」、「名字 (3).扩展名」……
// 文件夹不拆扩展名。taken 里的名字（不分大小写）也算占着（同一批里刚起好、还没落盘的）。
func Numbered(dir, name string, isDir bool, taken map[string]bool) string {
	stem, ext := name, ""
	if !isDir {
		if i := strings.LastIndex(name, "."); i > 0 {
			stem, ext = name[:i], name[i:]
		}
	}
	for k := 1; ; k++ {
		cand := name
		if k > 1 {
			cand = fmt.Sprintf("%s (%d)%s", stem, k, ext)
		}
		if taken[strings.ToLower(cand)] {
			continue
		}
		if _, hit := Sibling(dir, cand); !hit {
			if taken != nil {
				taken[strings.ToLower(cand)] = true
			}
			return cand
		}
	}
}
