package catalog

import (
	"archive/zip"
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"minedeck/internal/diskguard"
	"minedeck/internal/inst"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modcart"
	"minedeck/internal/modpack"
	"minedeck/internal/serverpack"
	"minedeck/internal/serverprops"
	"minedeck/internal/zipguard"
)

// importWorldProps 扫描时（req 为空）只判断是否为转换器生成的单行配置。
// 提交时重新核对，避免客户端决定能否覆盖作者的配置。建服会整份采用包里的 server.properties，
// 所以要在任务接管之前把用户选择写进导入副本，保留原产物和校验失败后可重新提交的暂存包。
func importWorldProps(ctx context.Context, pack *modpack.Pack, req *inst.CreateReq) (bool, error) {
	if pack.Format != modpack.FormatServer || !pack.InstallCore || pack.Root != "" {
		return false, nil
	}
	zr, err := zipguard.OpenContext(ctx, pack.ZipPath, zipguard.Default)
	if err != nil {
		return false, err
	}
	defer zr.Close()
	var props *zip.File
	var readme bool
	for _, f := range zr.File {
		name, err := modpack.EntryRel(f, pack.Root)
		if err != nil {
			return false, err
		}
		switch {
		case name == serverpack.ReadmeName:
			readme = true
		case strings.EqualFold(name, "server.properties"):
			if props != nil || name != "server.properties" {
				return false, nil
			}
			props = f
		}
	}
	if !readme || props == nil {
		return false, nil
	}
	b, err := readZipFileCappedGuard(props, 128)
	if err != nil {
		return false, nil
	}
	level, ok := inst.CheckLevelNameData(b)
	if !ok || level == "" || string(b) != "level-name="+level+"\n" {
		return false, nil
	}
	if req == nil {
		return true, nil
	}
	p := serverprops.ParseProps(b)
	p.Set("online-mode", strconv.FormatBool(req.OnlineMode))
	p.Set("allow-flight", strconv.FormatBool(req.AllowFlight))
	// 副本会覆盖安装核心时写入的新建配置。端口和白名单在解压后统一处理。
	p.Set("motd", cmp.Or(req.MOTD, "MineDeck 服务器"))
	if req.Difficulty != "" {
		p.Set("difficulty", req.Difficulty)
	}
	if req.Gamemode != "" {
		p.Set("gamemode", req.Gamemode)
	}
	if !req.OnlineMode {
		newer, known := mcsrc.NewerOrEqualCached(pack.MC, "1.19")
		if newer || !known && modcart.InRange(pack.MC, ">=1.19") {
			p.Set("enforce-secure-profile", "false")
		}
	}
	data := append([]byte(inst.ImportWorldPropsMarker+"\n"), p.Bytes()...)
	path, err := copyWithWorldProps(ctx, pack.ZipPath, zr.File, props, data)
	if err != nil {
		return false, err
	}
	pack.ZipPath = path
	return true, nil
}

// 除配置外直接复制已压缩的条目，避免解开整份存档和模组。
func copyWithWorldProps(ctx context.Context, src string, files []*zip.File, props *zip.File, data []byte) (string, error) {
	st, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	lease, err := diskguard.Acquire(ctx, filepath.Dir(src), diskguard.Options{Need: st.Size()})
	if err != nil {
		return "", err
	}
	defer lease.Close()
	tmp, err := os.CreateTemp(filepath.Dir(src), "world-*.zip")
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(lease.Writer(tmp))
	left := uint64(st.Size())
	for _, f := range files {
		if f.CompressedSize64 > left {
			err = zip.ErrFormat
			break
		}
		left -= f.CompressedSize64
		// 只替换扫描时按解压路径确认过的唯一条目，保留其他条目的原始编码。
		if f == props {
			w, e := zw.Create("server.properties")
			err = e
			if err == nil {
				_, err = w.Write(data)
			}
		} else {
			err = zw.Copy(f)
		}
		if err != nil {
			break
		}
	}
	if err == nil {
		err = zw.Close()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}
