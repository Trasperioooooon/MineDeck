package update

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMinideckServiceCloudMetadataHardening(t *testing.T) {
	servicePath := filepath.Join("..", "..", "deploy", "linux", "minedeck.service")
	raw, err := os.ReadFile(servicePath)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", servicePath, err)
	}
	if bytes.Contains(raw, []byte("\r")) {
		t.Fatalf("%s 必须保持纯 LF 换行", servicePath)
	}
	content := string(raw)
	for _, want := range []string{
		"[Service]",
		"Environment=LANG=C.UTF-8",
		"NoNewPrivileges=yes",
		"ProtectSystem=strict",
		"OOMPolicy=continue",
		"IPAddressDeny=169.254.0.0/16 100.100.100.200/32 fd00:ec2::254/128",
		"SystemCallArchitectures=native",
		"RestrictRealtime=yes",
		"RemoveIPC=yes",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("%s 缺少必需配置项 %q", servicePath, want)
		}
	}
}

func TestInstallScriptHintsAndArchiveStagingContract(t *testing.T) {
	scriptPath := filepath.Join("..", "..", "deploy", "linux", "install.sh")
	raw, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", scriptPath, err)
	}
	if bytes.Contains(raw, []byte("\r")) {
		t.Fatalf("%s 必须保持纯 LF 换行", scriptPath)
	}
	content := string(raw)

	for _, forbidden := range []string{
		"若当前版本尚未合并命令行初始化子命令",
		"journalctl -u minedeck -n 50",
		"ssh -L 27333",
	} {
		if strings.Contains(content, forbidden) {
			t.Errorf("%s 不应再包含过时提示 %q", scriptPath, forbidden)
		}
	}

	const setupBranchStart = `if [ "$READONLY_BIN" -eq 1 ]; then`
	idx := strings.LastIndex(content, setupBranchStart)
	if idx < 0 {
		t.Fatalf("%s 未找到末尾 READONLY_BIN 提示分支", scriptPath)
	}
	tail := content[idx:]
	elseIdx := strings.Index(tail, "\nelse\n")
	endIdx := strings.Index(tail, "\nfi\n")
	if elseIdx < 0 || endIdx < 0 || elseIdx > endIdx {
		t.Fatalf("%s READONLY_BIN 提示分支结构异常", scriptPath)
	}
	readonlyBranch := tail[:elseIdx]
	defaultBranch := tail[elseIdx:endIdx]
	for name, branch := range map[string]string{
		"READONLY_BIN": readonlyBranch,
		"default":      defaultBranch,
	} {
		setupPos := strings.Index(branch, "minedeck setup")
		restartPos := strings.Index(branch, "sudo systemctl restart minedeck")
		if setupPos < 0 || restartPos < 0 || restartPos < setupPos {
			t.Errorf("%s %s 分支必须在 minedeck setup 后紧跟 sudo systemctl restart minedeck 生效提醒", scriptPath, name)
		}
	}

	const archiveBranchStart = `if [ -n "$LOCAL_ARCHIVE" ]; then`
	aIdx := strings.Index(content, archiveBranchStart)
	if aIdx < 0 {
		t.Fatalf("%s 未找到 LOCAL_ARCHIVE 分支", scriptPath)
	}
	aTail := content[aIdx:]
	aElif := strings.Index(aTail, "\nelif ")
	if aElif < 0 {
		t.Fatalf("%s LOCAL_ARCHIVE 分支结构异常", scriptPath)
	}
	archiveBranch := aTail[:aElif]
	for _, want := range []string{
		`chmod 0700 "$STAGING_DIR"`,
		`${STAGING_DIR}/extracted`,
		`${STAGING_DIR}/archive.tar.gz`,
		`calc_sha256 "$ARCHIVE_COPY"`,
		`verify_tar_archive_members "$ARCHIVE_COPY"`,
		`tar --no-same-owner --no-same-permissions -xzf "$ARCHIVE_COPY" -C "$EXTRACTED_DIR"`,
		`verify_extracted_dir "$EXTRACTED_DIR"`,
		`SRC_DIR="$EXTRACTED_DIR"`,
	} {
		if !strings.Contains(archiveBranch, want) {
			t.Errorf("%s --archive 分支缺少拷贝后校验/解包步骤 %q", scriptPath, want)
		}
	}
	for _, forbidden := range []string{
		`calc_sha256 "$LOCAL_ARCHIVE"`,
		`verify_tar_archive_members "$LOCAL_ARCHIVE"`,
		`-xzf "$LOCAL_ARCHIVE"`,
	} {
		if strings.Contains(archiveBranch, forbidden) {
			t.Errorf("%s --archive 分支不应直接对外部路径执行 %q", scriptPath, forbidden)
		}
	}
}
