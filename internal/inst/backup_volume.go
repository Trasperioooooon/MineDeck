package inst

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"minedeck/internal/winname"
)

// 只按还原目标所在卷的规则比较落点。备份文件可能来自另一种文件系统。
type restoreNames struct {
	fat         bool
	windows     bool
	fold        bool
	normalize   bool
	probeDir    string            // 需要由目标文件系统确认 Unicode 等价关系时使用
	worldParts  map[string]string // 世界名中的分量 → 卷上同名的一种写法
	worldGroups map[string][]string

	// 个别卷列出的名字无法用于删除。还原前也要检查将被清理的旧世界。
	checkOldWorld func(string) error
}

var restoreVolumeNames = volumeNames

// SimpleFold 给出等价字符构成的环。取其中最小的码点作为比较键。
func simpleCaseKey(r rune) rune {
	least := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		least = min(least, next)
	}
	return least
}

var foldNames = cases.Fold()

// 世界名沿用原来忽略 ASCII 大小写的约定。识别包内独立的世界时不做多字符
// 展开（如 ß 与 ss），文件实际落点则仍须按目标卷的完整规则检查重名。
func (r restoreNames) worldKey(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	if isASCII(name) {
		return strings.ToUpper(name)
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		base, suffix := worldPart(part)
		switch {
		case isASCII(base):
			base = strings.ToUpper(base)
		case r.probeDir != "":
			if alias, ok := r.worldParts[base]; ok {
				base = alias
			}
		default:
			if r.normalize {
				base = norm.NFD.String(base)
			}
			if r.fold {
				base = strings.Map(simpleCaseKey, base)
			}
		}
		parts[i] = base + suffix
	}
	return strings.Join(parts, "/")
}

// 下界和末地与主世界共用名称前缀。先分开后缀，主世界验证过的写法也能用于它们。
func worldPart(part string) (string, string) {
	for _, s := range worldSuffixes[1:] {
		if n := len(part) - len(s); n > 0 && strings.EqualFold(part[n:], s) {
			return part[:n], strings.ToUpper(s)
		}
	}
	return part, ""
}

// indexWorldName 为同一份备份中的不同写法确定比较键。只在不同拼写可能等价时
// 查询实际卷，每种目录分量只查一次。原文件名不变，不影响之后的落点检查。
func (r *restoreNames) indexWorldName(name string) error {
	if r.probeDir == "" || isASCII(name) {
		return nil
	}
	if r.worldParts == nil {
		r.worldParts = make(map[string]string)
		r.worldGroups = make(map[string][]string)
	}
	for part := range strings.SplitSeq(strings.ReplaceAll(name, `\`, "/"), "/") {
		base, _ := worldPart(part)
		if _, ok := r.worldParts[base]; ok || isASCII(base) {
			continue
		}
		key := strings.Map(simpleCaseKey, stripFormat(norm.NFD.String(base)))
		group := r.worldGroups[key]
		// 纯 ASCII 分量直接走大写键，不在表中逐个登记。
		if len(group) == 0 && isASCII(key) && winname.OK(key) {
			group = []string{key}
		}
		alias := base
		for _, other := range group {
			same, err := sameVolumeName(r.probeDir, base, other)
			if err != nil {
				return fmt.Errorf("检查备份落点失败: %s（%w）", part, err)
			}
			if same {
				alias = other
				break
			}
		}
		if alias == base {
			group = append(group, base)
		}
		r.worldGroups[key] = group
		r.worldParts[base] = alias
	}
	return nil
}

func (r restoreNames) checkName(name string) error {
	if r.windows && !winname.PathOK(name) {
		return fmt.Errorf("备份内含非法路径: %s", name)
	}
	if !r.fat {
		return nil
	}
	if strings.Contains(name, ":") {
		return fmt.Errorf("备份里的「%s」包含冒号，目标磁盘不允许，没有还原", name)
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, `*?"<>|\`) || strings.IndexFunc(part, func(c rune) bool { return c < 0x20 }) >= 0 {
			return fmt.Errorf("备份内含非法路径: %s", name)
		}
	}
	return nil
}

// 外接卷和 HFS+ 的大小写表随驱动而异。先用宽松的等价键找出可能重名的条目，
// 例如 HFS+ 忽略部分格式控制符。只有候选路径中不同的非 ASCII 分量需要访问磁盘。
func (r restoreNames) candidate(name string) string {
	if r.probeDir != "" {
		// 候选键只做初筛。区分大小写的卷也可能接受规范等价的多个拼写。
		r.fold, r.normalize = true, true
		if !isASCII(name) {
			name = stripFormat(name)
		}
	}
	if r.fold {
		// U+0345 折叠后变成独立字母，后面的重音符就不能再移到它前面。
		// 先按规范顺序排列组合符号，折叠后再统一规范形式。
		if r.normalize {
			name = norm.NFD.String(name)
		}
		name = foldNames.String(name)
	}
	if r.normalize {
		name = norm.NFD.String(name)
	}
	return name
}

func stripFormat(name string) string {
	return strings.Map(func(c rune) rune {
		if unicode.Is(unicode.Cf, c) {
			return -1
		}
		return c
	}, name)
}

func (r restoreNames) samePath(a, b string) (bool, error) {
	if a == b || r.probeDir == "" {
		return true, nil
	}
	for a != "" || b != "" {
		x, restA, _ := strings.Cut(a, "/")
		y, restB, _ := strings.Cut(b, "/")
		a, b = restA, restB
		if x == y {
			continue
		}
		if x == "" || y == "" {
			return false, nil
		}
		if isASCII(x) && isASCII(y) {
			if !r.fold || !strings.EqualFold(x, y) {
				return false, nil
			}
			continue
		}
		same, err := sameVolumeName(r.probeDir, x, y)
		if err != nil || !same {
			return false, err
		}
	}
	return true, nil
}

// 只在本次独占的临时目录内比较两个分量，不写入备份内容，也不进入现有世界。
// FAT32 短文件名可能只在一种创建顺序下重名，例如先创建 é.dat 再查 É.dat。
// 只要任一顺序可能覆盖，就不能按两个独立落点解压。
func sameVolumeName(dir, a, b string) (same bool, err error) {
	tmp, err := os.MkdirTemp(dir, ".minedeck-restore-*")
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, os.Remove(tmp)) }()
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return false, err
	}
	defer root.Close()
	same, err = volumeNameExists(root, a, b)
	if err != nil || same {
		return same, err
	}
	return volumeNameExists(root, b, a)
}

func volumeNameExists(root *os.Root, a, b string) (same bool, err error) {
	if err := createVolumeProbe(root, a); err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, root.Remove(a)) }()
	_, err = root.Lstat(b)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func createVolumeProbe(root *os.Root, name string) error {
	// Mac 在 FAT 上给 ._ 开头的目录另外创建 ._._ 附属文件，删目录时会留下它。
	// 这类名字用独占的空文件探测，避免把附属文件带入下一次比较。
	if runtime.GOOS != "darwin" || !strings.HasPrefix(name, "._") {
		return root.Mkdir(name, 0700)
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}
