package modcart

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/dl"
	"minedeck/internal/modinfo"
	"minedeck/internal/winname"
)

// badName 文件名里不许有的字符（路径分隔符、Windows 不允许的字符、控制字符）。
var badName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)

// Download 把文件装进 destDir（mods 或 plugins）：同名文件已经在了就跳过（skipped）；
// 否则先下载到一个不以 .jar 结尾的临时文件（下载途中服务器重启也不会加载它），核对 SHA-1，再改成正式文件名。
// 用真的 Modrinth 时下载地址只认它的 CDN。onSwitch 是下载中换了线路时的回调（dl.Request.OnSwitch，任务里用 inst.SwitchLogger），可以为 nil。
func (s *Service) Download(ctx context.Context, f File, destDir string, prog func(done, total int64), onSwitch func(from, to string, bytesPerSec int64)) (path string, skipped bool, err error) {
	fn := f.FileName
	if fn == "" || fn != filepath.Base(fn) || badName.MatchString(fn) || strings.HasPrefix(fn, ".") ||
		!strings.HasSuffix(strings.ToLower(fn), ".jar") || !filepath.IsLocal(fn) || !winname.OK(fn) { // winname.OK 还挡住 nul.jar、COM1.jar 这类保留名（带扩展名的也算）
		return "", false, errorf(502, "Modrinth 给的文件名不对：%q", fn)
	}
	if len(f.SHA1) != 40 {
		return "", false, errorf(502, "Modrinth 没给 %s 的 SHA-1，不下载", fn)
	}
	u, perr := url.Parse(f.URL)
	if perr != nil || (s.official && (u.Scheme != "https" || !app.IsModrinthCDNHost(u.Hostname()))) {
		return "", false, errorf(502, "Modrinth 给的 %s 的下载地址不对", fn)
	}
	dest := filepath.Join(destDir, fn)
	release, lockErr := atomicfile.LockPathContext(ctx, dest)
	if lockErr != nil {
		return "", false, lockErr
	}
	defer release()
	if _, err := os.Stat(dest); err == nil {
		return dest, true, nil
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", false, errorf(500, "创建 %s 文件夹失败：%v", filepath.Base(destDir), err)
	}
	tf, err := os.CreateTemp(destDir, ".minedeck-download-*.download")
	if err != nil {
		return "", false, err
	}
	tmp := tf.Name()
	if err := tf.Close(); err != nil {
		os.Remove(tmp)
		return "", false, err
	}
	defer os.Remove(tmp)
	// MinSize 防的是代理塞回来的错误页；有的小库 jar 不到 1KB，所以不超过 Modrinth 报的大小（反正还要核对 SHA-1）
	minSize := min(int64(1024), max(f.Size, 1))
	urls := []string{f.URL}
	if s.official {
		urls = app.ModrinthCDNURLs(f.URL)
	}
	if s.official && app.CacheDir != "" {
		cachePath := filepath.Join(app.CacheDir, "mods", strings.ToLower(f.SHA1)+".jar")
		if err := dl.Fetch(ctx, dl.Request{URLs: urls, Dest: cachePath, SHA1: f.SHA1, MinSize: minSize, Probe: app.ProbeMods(), OnSwitch: onSwitch}, prog); err != nil {
			return "", false, errorf(502, "下载 %s 失败：%v", fn, err)
		}
		if err := copyFileToTemp(cachePath, tmp); err != nil {
			return "", false, errorf(500, "复制 %s 失败：%v", fn, err)
		}
	} else {
		if err := dl.Fetch(ctx, dl.Request{URLs: urls, Dest: tmp, SHA1: f.SHA1, MinSize: minSize, Probe: app.ProbeMods(), OnSwitch: onSwitch}, prog); err != nil {
			return "", false, errorf(502, "下载 %s 失败：%v", fn, err)
		}
	}
	if err := atomicfile.Replace(tmp, dest); err != nil {
		return "", false, errorf(500, "放进 %s 失败（可能正被占用，停服后再试）：%v", filepath.Base(destDir), err)
	}
	return dest, false, nil
}

func copyFileToTemp(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// ScanLocal 看服务器目录里已经有什么：jar 文件名和内容的 SHA-1、modinfo 读出来的模组 ID、按 SHA-1 在 Modrinth 认出来的项目。
// 认项目要联网，失败时只少了这一样（不报错）：文件名和模组 ID 照样能挡住大部分重复下载。
func (s *Service) ScanLocal(ctx context.Context, dir string) Local {
	l := Local{Projects: map[string]string{}, IDFile: map[string]string{}, Hashes: map[string]string{}}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return l
	}
	hashOf := map[string]string{} // 文件名 → SHA-1
	var hashes []string
	for _, e := range ents { // ReadDir 按文件名排好序了，下面「同一个项目两份 jar 取第一份」结果是固定的
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(n), ".jar") {
			continue // 停用的（.jar.disabled）不算已有：服务器不加载它
		}
		l.Files = append(l.Files, n)
		if h, err := cachedFileSHA1(filepath.Join(dir, n)); err == nil {
			hashOf[n] = h
			if _, seen := l.Hashes[h]; !seen {
				l.Hashes[h] = n
				hashes = append(hashes, h)
			}
		}
	}
	if mods, err := modinfo.ReadDir(dir); err == nil {
		for _, m := range mods {
			if m.Disabled || m.ID == "" {
				continue
			}
			l.IDs = append(l.IDs, m.ID)
			l.IDs = append(l.IDs, m.Also...)
			if id := strings.ToLower(m.ID); l.IDFile[id] == "" {
				l.IDFile[id] = m.File
			}
		}
	}
	if len(hashes) > 0 {
		if vs, err := s.versionFiles(ctx, hashes); err == nil {
			for _, n := range l.Files {
				v, ok := vs[hashOf[n]]
				if _, seen := l.Projects[v.ProjectID]; ok && v.ProjectID != "" && !seen {
					l.Projects[v.ProjectID] = n
				}
			}
		}
	}
	return l
}

// openJarForSHA1 打开要算 SHA-1 的本地 jar（同包测试可替换，统计实际读文件内容的次数）。
var openJarForSHA1 = func(path string) (*os.File, error) {
	return os.Open(path)
}

// hashOpenedSHA1 计算已打开文件的 SHA-1（小写十六进制），一并返回读到的字节数。
func hashOpenedSHA1(f *os.File) (string, int64, error) {
	h := sha1.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", n, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func fileSHA1(path string) (string, error) {
	f, err := openJarForSHA1(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum, _, err := hashOpenedSHA1(f)
	return sum, err
}
