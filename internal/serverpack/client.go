package serverpack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"

	"minedeck/internal/clientpack"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/winname"
)

const FormatClient = "client"

type ClientSource struct {
	Path      string
	Folder    bool
	Candidate clientpack.Candidate
}

func ClientInfo(c clientpack.Candidate, folder bool) (PackInfo, error) {
	info := PackInfo{Format: FormatClient, Name: c.Name, Core: c.Core, MC: c.MC, Loader: c.Loader, Launcher: c.Launcher, Evidence: c.Evidence}
	if folder {
		info.Format = FormatFolder
	}
	if c.Conflict != "" {
		return info, errors.New(c.Conflict)
	}
	if info.Core == "" {
		return info, errors.New("未找到模组加载器")
	}
	if info.MC == "" {
		return info, errors.New("未找到 Minecraft 版本")
	}
	return info, CheckDeclarable(info.Core, info.MC, info.Loader)
}

// 完整客户端可能混有启动器、私人文件和不属于当前版本的内容。
// 只带走游戏数据目录。未知的顶层条目列在预览里，绝不直接复制整个启动器目录。
var gameDirs = map[string]bool{
	"mods": true, "config": true, "defaultconfigs": true, "kubejs": true, "scripts": true,
	"datapacks": true, "global_packs": true, "resourcepacks": true, "shaderpacks": true, "saves": true,
	"resources": true, "patchouli_books": true, "schematics": true, "structures": true, "globalpacks": true,
	"paxi": true, "openloader": true, "ftbquests": true, "groovy": true, "crafttweaker": true,
	"tacz": true,
}

func StageClient(ctx context.Context, src ClientSource, stageDir string, opt StageOptions) ([]string, error) {
	s, err := clientpack.Open(ctx, src.Path, src.Folder)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	c := src.Candidate
	maxBytes, maxFiles := opt.limits()
	total, count := int64(0), 0
	seen := map[string]string{}
	var skipped []string
	skip := func(name string) bool {
		if len(skipped) < 256 {
			skipped = append(skipped, name)
		}
		return false
	}
	accept := func(rel string, dir bool) bool {
		// WalkDir 先访问目录本身，在打开文件或进入子目录之前排除不能落盘的名字。
		if !winname.OK(path.Base(rel)) {
			opt.logf("跳过名字不能用的文件：%s", rel)
			return skip(rel)
		}
		low := strings.ToLower(rel)
		first, rest, nested := strings.Cut(low, "/")
		if !nested && (!dir || !gameDirs[first]) {
			return skip(rel)
		}
		if inst.IsControlFile(rel) {
			return skip(rel)
		}
		switch path.Ext(low) {
		case ".exe", ".cmd", ".bat", ".ps1", ".sh", ".vbs", ".com", ".lnk", ".dll", ".dylib", ".so":
			return skip(rel)
		}
		if first == "mods" && nested && dir && !strings.Contains(rest, "/") {
			if !clientpack.LegacyMods(c.MC) || c.Core != mcsrc.CoreForge || rest != c.MC {
				return skip(rel)
			}
		}
		if first == "mods" && nested && !dir {
			if !strings.HasSuffix(low, ".jar") && !strings.HasSuffix(low, ".jar.disabled") && !strings.HasSuffix(low, ".zip") {
				return skip(rel)
			}
			if strings.Count(rest, "/") > 1 {
				return skip(rel)
			}
		}
		return true
	}
	write := func(rel string, r io.Reader) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		head, tail, _ := strings.Cut(rel, "/")
		rel = strings.ToLower(head) + "/" + tail
		// 旧 Forge 的分版本模组目录只取当前版本，归入同一份分类和依赖检查清单。
		if strings.HasPrefix(rel, "mods/"+c.MC+"/") {
			rel = "mods/" + path.Base(rel)
		}
		if inst.IsControlFile(rel) {
			return nil
		}
		key := winname.Fold(rel)
		if prev, ok := seen[key]; ok {
			return fmt.Errorf("转换文件重名：%s、%s", prev, rel)
		}
		seen[key] = rel
		dest, err := stagePath(stageDir, rel)
		if err != nil {
			return err
		}
		count++
		if count > maxFiles {
			return fmt.Errorf("游戏文件夹的文件超过 %d 个", maxFiles)
		}
		n, err := writeStageFile(dest, r, maxBytes-total, &opt)
		total += n
		if opt.Progress != nil && count%100 == 0 {
			opt.Progress("提取游戏文件", total, -1)
		}
		return err
	}
	err = s.Visit(ctx, c.Game, accept, write)
	sort.Strings(skipped)
	return skipped, err
}
