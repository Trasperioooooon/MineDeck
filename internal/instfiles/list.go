package instfiles

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/linkmode"
	"minedeck/internal/ops"
)

// Entry 列表里的一项（字段意思见 docs/设计与参考/API.md「服务器文件」）。
type Entry struct {
	Name   string `json:"name"`
	Dir    bool   `json:"dir"`
	Size   int64  `json:"size"`
	MTime  string `json:"mtime"`
	Link   string `json:"link"`
	Text   bool   `json:"text"`
	Zip    bool   `json:"zip"`
	Secret bool   `json:"secret,omitempty"`
	Lock   string `json:"lock"`
	Read   string `json:"read"`
}

// Listing 一层的内容。
type Listing struct {
	Path    string  `json:"path"`
	Entries []Entry `json:"entries"`
	Total   int     `json:"total"`
	More    bool    `json:"more"`
	Into    string  `json:"into"`
	Running bool    `json:"running"`
}

// textExts 能在编辑区打开的扩展名（再加上限：不超过 EditMax）。打开时还会再看一眼内容（见 catalog）。
var textExts = map[string]bool{
	".toml": true, ".json": true, ".json5": true, ".jsonc": true, ".yml": true, ".yaml": true, ".cfg": true, ".conf": true,
	".properties": true, ".txt": true, ".ini": true, ".snbt": true, ".log": true, ".md": true, ".mcmeta": true, ".xml": true,
	".csv": true, ".lang": true, ".sh": true, ".bat": true, ".cmd": true, ".ps1": true, ".js": true, ".zs": true,
	".mcfunction": true, ".secret": true, ".list": true, ".env": true,
}

// TextName 按名字看能不能在编辑区打开：认得的扩展名（末尾的 .bak、.old 去掉再看）；没有扩展名的不认。
func TextName(name string) bool {
	low := strings.ToLower(name)
	for _, suf := range []string{".bak", ".old", ".orig"} {
		low = strings.TrimSuffix(low, suf)
	}
	return textExts[filepath.Ext(low)]
}

// List 列文件夹 d 的一层：隐藏的不列，链接标出来，每一项带上不能改（lock）、不能读（read）的原因。
// 文件夹在前，再按名字（不分大小写）排；超过 MaxList 项只回前面那些。
func (s *Space) List(d *Target) (*Listing, error) {
	if !d.IsDir() {
		return nil, ops.Errorf(400, "%s 不是文件夹", d.Rel)
	}
	if why := s.ReadWhy(d); why != "" {
		return nil, ops.Errorf(403, "%s", why)
	}
	ents, err := os.ReadDir(d.Abs)
	if err != nil {
		return nil, ops.Errorf(500, "读不了这个文件夹：%v", err)
	}
	out := &Listing{Path: d.Rel, Entries: []Entry{}, Running: s.Running}
	out.Into, _ = s.IntoWrite(d)
	for _, de := range ents {
		name := de.Name()
		t := &Target{Rel: joinRel(d.Rel, name), Abs: filepath.Join(d.Abs, name), RealRel: joinRel(d.RealRel, name)}
		if s.hidden(t.RealRel) {
			continue
		}
		st, err := de.Info()
		if err != nil {
			continue // 列的时候刚被删掉
		}
		t.Info = st
		e := Entry{Name: name, Size: st.Size(), MTime: st.ModTime().Format(time.RFC3339)}
		if linkmode.IsLink(st.Mode()) {
			// 链接按它实际指着的地方判：在服务器文件夹里面的照常点得进去、读得了；外面的（或查不清的）只列出来
			real, err := inst.RealPathStrict(t.Abs)
			if err != nil || !inst.InsideReal(s.real, real) {
				e.Link, e.Read, e.Lock = "outside", whyOutside, whyLink
				out.Entries = append(out.Entries, e)
				continue
			}
			t.Link, t.RealRel = "inside", s.relOfReal(real)
			e.Link = "inside"
			if s.hidden(t.RealRel) {
				continue
			}
		}
		e.Dir = t.IsDir()
		if e.Dir {
			e.Size = 0
		}
		e.Lock, _ = s.ItemWrite(t)
		e.Read = s.ReadWhy(t)
		kind := s.lanMain(t)
		e.Secret = kind == ops.ProxyConfigSecret
		e.Zip = !e.Dir && strings.EqualFold(filepath.Ext(name), ".zip")
		e.Text = !e.Dir && e.Read == "" && !e.Secret && e.Size <= EditMax && TextName(name)
		if !s.LAN && s.KindOf(t) != ops.ProxyConfigOther {
			e.Text = !e.Dir && e.Size <= EditMax // 本机：forwarding.secret 没有常见扩展名，也在编辑区里打开
		}
		out.Entries = append(out.Entries, e)
	}
	sort.SliceStable(out.Entries, func(a, b int) bool {
		x, y := out.Entries[a], out.Entries[b]
		if x.Dir != y.Dir {
			return x.Dir
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	out.Total = len(out.Entries)
	if len(out.Entries) > MaxList {
		out.Entries, out.More = out.Entries[:MaxList], true
	}
	return out, nil
}
