package app

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"minedeck/internal/secret"
)

func restoreAppState(t *testing.T) {
	t.Helper()
	oldBase, oldRt, oldCache, oldServers, oldBackups := Base, RuntimesDir, CacheDir, ServersDir, BackupsDir
	oldKeyDir := secret.KeyDir()
	oldReady := storageReady.Load()
	oldHad := hadConfigOnStart.Load()
	oldUnknown := backupKeepUnknown.Load()
	oldBroken := configBroken.Load()
	cfgMu.Lock()
	oldCfg := cfg
	cfgMu.Unlock()
	dataDirMu.RLock()
	oldCustom := customDataDir
	dataDirMu.RUnlock()

	t.Cleanup(func() {
		SetDataDir(oldCustom)
		secret.SetKeyDir(oldKeyDir)
		Base, RuntimesDir, CacheDir, ServersDir, BackupsDir = oldBase, oldRt, oldCache, oldServers, oldBackups
		storageReady.Store(oldReady)
		hadConfigOnStart.Store(oldHad)
		configBroken.Store(oldBroken)
		backupKeepUnknown.Store(oldUnknown)
		cfgMu.Lock()
		cfg = oldCfg
		cfgMu.Unlock()
	})
}

func TestResolveDataDirPriorityAndNormalization(t *testing.T) {
	restoreAppState(t)

	// 1. 均未设置时退回默认目录（测试二进制应与当前工作目录一致，与旧逻辑对齐）。
	SetDataDir("")
	t.Setenv(EnvDataDir, "")
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	gotDefault, err := ResolveDataDir()
	if err != nil {
		t.Fatalf("ResolveDataDir 默认分支失败: %v", err)
	}
	if gotDefault != filepath.Clean(wd) {
		t.Fatalf("默认数据目录 = %q, want %q", gotDefault, filepath.Clean(wd))
	}

	// 2. 仅设环境变量 MINEDECK_DATA_DIR。
	envDir := filepath.Join(t.TempDir(), "from-env")
	t.Setenv(EnvDataDir, "  "+envDir+string(filepath.Separator)+"  ")
	gotEnv, err := ResolveDataDir()
	if err != nil {
		t.Fatalf("ResolveDataDir 环境变量分支失败: %v", err)
	}
	if gotEnv != filepath.Clean(envDir) {
		t.Fatalf("环境变量数据目录 = %q, want %q", gotEnv, filepath.Clean(envDir))
	}

	// 3. -datadir（SetDataDir）优先于环境变量。
	flagDir := filepath.Join(t.TempDir(), "from-flag")
	SetDataDir(" " + flagDir + string(filepath.Separator) + " ")
	gotFlag, err := ResolveDataDir()
	if err != nil {
		t.Fatalf("ResolveDataDir 参数优先分支失败: %v", err)
	}
	if gotFlag != filepath.Clean(flagDir) {
		t.Fatalf("-datadir 数据目录 = %q, want %q", gotFlag, filepath.Clean(flagDir))
	}

	// 4. 仅空白字符的 -datadir 视为未设置，仍回退环境变量。
	SetDataDir("   ")
	gotFallback, err := ResolveDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if gotFallback != filepath.Clean(envDir) {
		t.Fatalf("空白 -datadir 应回退环境变量 = %q, want %q", gotFallback, filepath.Clean(envDir))
	}

	// 5. 相对路径应规范化为绝对路径。
	relBase := t.TempDir()
	t.Chdir(relBase)
	SetDataDir("./rel-sub/../final-dir")
	gotRel, err := ResolveDataDir()
	if err != nil {
		t.Fatal(err)
	}
	wantRel := filepath.Join(relBase, "final-dir")
	if gotRel != wantRel {
		t.Fatalf("相对路径规范化 = %q, want %q", gotRel, wantRel)
	}
}

func TestInitKeyFileWarning(t *testing.T) {
	restoreAppState(t)
	dir := t.TempDir()
	SetDataDir(dir)
	if err := os.Mkdir(filepath.Join(dir, secret.KeyFileName), 0o700); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	if err := Init(); err != nil {
		t.Fatal(err)
	}
	msg := buf.String()
	if runtime.GOOS != "linux" {
		if strings.Contains(msg, "主密钥") {
			t.Fatal("非 Linux 不应提示主密钥文件异常")
		}
		return
	}
	if strings.Count(msg, "主密钥必须是普通文件") != 1 {
		t.Fatal("启动时应记录一次主密钥文件不可用的原因")
	}
	for _, want := range []string{"已保存的密钥无法读取", "secret.key", "0600", "属主", "运行 MineDeck 的用户", "重启 MineDeck"} {
		if !strings.Contains(msg, want) {
			t.Errorf("启动提醒缺少 %q", want)
		}
	}
}

func TestInitRespectsDataDirAndDefersStorageUntilConsent(t *testing.T) {
	restoreAppState(t)

	// 已有 config.json 的数据目录：Init() 读入配置并创建标准子目录。
	existingDir := filepath.Join(t.TempDir(), "existing")
	if err := os.MkdirAll(existingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(existingDir, "config.json"), []byte(`{"source":"mirror","backupKeep":7}`), 0o644); err != nil {
		t.Fatal(err)
	}
	SetDataDir("")
	t.Setenv(EnvDataDir, existingDir)
	if err := Init(); err != nil {
		t.Fatalf("Init(existing) 失败: %v", err)
	}
	if got := secret.KeyDir(); got != existingDir {
		t.Fatalf("Init 后主密钥目录为 %q，应为 %q", got, existingDir)
	}
	if Base != existingDir || ServersDir != filepath.Join(existingDir, "servers") || BackupsDir != filepath.Join(existingDir, "backups") ||
		CacheDir != filepath.Join(existingDir, "cache") || RuntimesDir != filepath.Join(existingDir, "runtimes") {
		t.Fatalf("Init 目录路径不对：Base=%q Servers=%q", Base, ServersDir)
	}
	if !HadConfigOnStart() || !StorageReady() {
		t.Fatalf("已有 config.json 时 HadConfigOnStart=%v StorageReady=%v，期望均为 true", HadConfigOnStart(), StorageReady())
	}
	if c := GetConfig(); c.Source != "mirror" || c.BackupKeep != 7 {
		t.Fatalf("未从指定数据目录读取配置：%+v", c)
	}
	for _, sub := range []string{RuntimesDir, CacheDir, ServersDir, BackupsDir} {
		if st, err := os.Stat(sub); err != nil || !st.IsDir() {
			t.Fatalf("期望创建子目录 %s，err=%v", sub, err)
		}
	}

	// 这里单独调用 Init()，全新数据目录要等同意协议后才由应用创建。
	// 实际启动时，类 Unix 上的单实例检查会在 Init() 之前创建数据目录和 .minedeck.lock。
	freshDir := filepath.Join(t.TempDir(), "fresh")
	SetDataDir(freshDir)
	if err := Init(); err != nil {
		t.Fatalf("Init(fresh) 失败: %v", err)
	}
	if got := secret.KeyDir(); got != freshDir {
		t.Fatalf("切换数据目录后主密钥目录为 %q，应为 %q", got, freshDir)
	}
	if Base != freshDir {
		t.Fatalf("Base = %q, want %q", Base, freshDir)
	}
	if HadConfigOnStart() || StorageReady() {
		t.Fatalf("全新目录未同意协议前应保持零落盘：had=%v ready=%v", HadConfigOnStart(), StorageReady())
	}
	if _, err := os.Stat(freshDir); !os.IsNotExist(err) {
		t.Fatalf("未同意协议前不应提前创建 %s，err=%v", freshDir, err)
	}
	if _, err := UpdateConfig(func(c *Config) error {
		c.TosAccepted = true
		c.TosVersion = CurrentTosVersion
		return nil
	}); err != nil {
		t.Fatalf("同意协议落盘失败: %v", err)
	}
	if !StorageReady() {
		t.Fatal("同意协议后 StorageReady 应为 true")
	}
	if _, err := os.Stat(filepath.Join(freshDir, "config.json")); err != nil {
		t.Fatalf("同意协议后 config.json 应落在指定数据目录: %v", err)
	}

	// 若 -datadir 指向普通文件，Init() 应明确报错。
	filePath := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	SetDataDir(filePath)
	if err := Init(); err == nil {
		t.Fatalf("数据目录为普通文件时 Init 应报错")
	}
}
