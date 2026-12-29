package inst

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"minedeck/internal/winname"
)

type restoreCase int

const (
	caseExact restoreCase = iota
	caseUpper
	caseSimple
	caseFull
)

// 只按还原目标所在卷的规则比较落点。备份文件可能来自另一种文件系统。
type restoreNames struct {
	fat       bool
	fold      restoreCase
	normalize bool
	probeDir  string // 旧式卷的 Unicode 比较规则需要由目标文件系统确认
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

func (r restoreNames) key(name string) string {
	if r.normalize {
		name = norm.NFD.String(name)
	}
	switch r.fold {
	case caseFull:
		return norm.NFD.String(foldNames.String(name))
	case caseSimple:
		return strings.Map(simpleCaseKey, name)
	case caseUpper:
		return strings.Map(func(c rune) rune {
			if unicode.SimpleFold(c) == c {
				return c
			}
			return unicode.ToUpper(c)
		}, name)
	}
	return name
}

// 在包里认世界沿用原来的大小写和分隔符规则。目标卷会合并 Unicode 等价名称时，
// 世界入口、区块、下界和末地也必须按同一规则查找，否则可能只解出 level.dat。
func (r restoreNames) worldKey(name string) string {
	if !r.normalize {
		return winname.Fold(name)
	}
	if r.fold == caseExact {
		r.fold = caseSimple
	}
	// 识别 level.dat 等固定名称的常量使用 ASCII 大写。
	return strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' {
			return c - 'a' + 'A'
		}
		return c
	}, r.key(strings.ReplaceAll(name, `\`, "/")))
}

func (r restoreNames) checkName(name string) error {
	if !r.fat {
		return nil
	}
	if strings.Contains(name, ":") {
		return fmt.Errorf("备份里的「%s」包含冒号，目标磁盘不允许，没有还原", name)
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.TrimRight(part, ". ") != part || strings.ContainsAny(part, "*?\"<>|") || strings.IndexFunc(part, func(c rune) bool { return c < 0x20 }) >= 0 {
			return fmt.Errorf("备份内含非法路径: %s", name)
		}
	}
	return nil
}

// 外接卷和 HFS+ 的大小写表随驱动而异。先用宽松的等价键找出可能重名的条目，
// 例如 HFS+ 忽略部分格式控制符。只有候选路径中不同的非 ASCII 分量需要访问磁盘。
func (r restoreNames) candidate(name string) string {
	if r.probeDir == "" {
		return r.key(name)
	}
	if isASCII(name) {
		return strings.ToLower(name)
	}
	r.fold, r.normalize = caseFull, true
	name = strings.Map(func(c rune) rune {
		if unicode.Is(unicode.Cf, c) {
			return -1
		}
		return c
	}, name)
	return r.key(name)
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
		if isASCII(x) && isASCII(y) && strings.EqualFold(x, y) {
			continue
		}
		same, err := sameVolumeName(r.probeDir, x, y)
		if err != nil || !same {
			return false, err
		}
	}
	return true, nil
}

// 只在本次独占的空目录内创建一个空子目录。两个分量均已通过 packPath，
// 且只允许在此目录内操作，不写入备份内容，也不进入现有世界。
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
	if err := root.Mkdir(a, 0700); err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, root.Remove(a)) }()
	_, err = root.Lstat(b)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}
