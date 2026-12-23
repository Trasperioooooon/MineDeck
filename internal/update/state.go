package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/dl"
	"minedeck/internal/errhint"
)

// DownloadState 两步更新（先下载、后重启安装）的当前状态快照，供 GET /api/update/status 轮询展示。
type DownloadState struct {
	Phase      string `json:"phase"` // idle | downloading | ready | error
	Tag        string `json:"tag,omitempty"`
	Notes      string `json:"notes,omitempty"`
	Prerelease bool   `json:"prerelease,omitempty"`
	Channel    string `json:"channel,omitempty"`
	Done       int64  `json:"done,omitempty"`
	Total      int64  `json:"total,omitempty"`
	Error      string `json:"error,omitempty"`
	ErrHint    string `json:"errHint,omitempty"`
	Source     string `json:"source,omitempty"`
}

var (
	swapRunner     = startSwap
	currentExePath = os.Executable

	dlMu      sync.Mutex
	dlState   = DownloadState{Phase: "idle"}
	dlGen     uint64
	dlCancel  context.CancelFunc
	readyRel  *Release
	readyPath string
)

// Status 返回当前两步更新的下载状态快照。
func Status() DownloadState {
	dlMu.Lock()
	defer dlMu.Unlock()
	if dlState.Phase == "" {
		return DownloadState{Phase: "idle"}
	}
	return dlState
}

// ResetDownload 重置两步更新的下载状态并取消正在进行的下载（切换渠道、仓库或线路时调用）。
func ResetDownload() {
	dlMu.Lock()
	cancel := dlCancel
	dlCancel = nil
	dlGen++
	dlState = DownloadState{Phase: "idle"}
	readyRel = nil
	readyPath = ""
	dlMu.Unlock()
	resetPlatformState()
	if cancel != nil {
		cancel()
	}
}

func verifyFileSHA256(path, want string, minSize int64) (int64, bool) {
	if path == "" || want == "" {
		return 0, false
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() < minSize {
		return 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return 0, false
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		return 0, false
	}
	return st.Size(), true
}

func stagedDownloadPath() string {
	if runtime.GOOS == "linux" {
		return filepath.Join(linuxUpdateDir(), platformAssetName())
	}
	return filepath.Join(app.Base, "MineDeck.new.exe")
}

// StartDownload 发起后台下载新版本（两步更新的第一步）：下载期间持续更新 Done/Total，
// 下载校验通过后进入 ready 状态，由 ApplyReady 触发换血重启。重复调用在下载中直接返回当前进度。
func StartDownload(ctx context.Context, repo string) (DownloadState, error) {
	if err := ensureSelfUpdateSupported(); err != nil {
		return Status(), err
	}
	dlMu.Lock()
	if dlState.Phase == "downloading" {
		snap := dlState
		dlMu.Unlock()
		return snap, nil
	}
	dlMu.Unlock()

	rel, has, err := Check(ctx, repo)
	if err != nil {
		return Status(), err
	}
	if !has {
		return Status(), fmt.Errorf("已是最新版本")
	}
	if err := validateReleaseForDownload(rel); err != nil {
		return Status(), err
	}
	SetStartupUpdate(rel)

	newExe := stagedDownloadPath()
	if sz, ok := verifyFileSHA256(newExe, rel.SHA256, minUpdateExeSize); ok {
		dlMu.Lock()
		dlGen++
		dlCancel = nil
		readyRel = rel
		readyPath = newExe
		dlState = DownloadState{
			Phase:      "ready",
			Tag:        rel.Tag,
			Notes:      rel.Notes,
			Prerelease: rel.Prerelease,
			Channel:    rel.Channel,
			Done:       sz,
			Total:      sz,
			Source:     rel.Source,
		}
		snap := dlState
		dlMu.Unlock()
		return snap, nil
	}

	dctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	dlMu.Lock()
	if dlState.Phase == "downloading" {
		snap := dlState
		dlMu.Unlock()
		cancel()
		return snap, nil
	}
	dlGen++
	gen := dlGen
	dlCancel = cancel
	readyRel = nil
	readyPath = ""
	dlState = DownloadState{
		Phase:      "downloading",
		Tag:        rel.Tag,
		Notes:      rel.Notes,
		Prerelease: rel.Prerelease,
		Channel:    rel.Channel,
		Done:       0,
		Total:      rel.Size,
		Source:     rel.Source,
	}
	snap := dlState
	dlMu.Unlock()

	go func() {
		defer cancel()
		err := dl.Fetch(dctx, dl.Request{
			URLs:     downloadURLsOf(rel),
			Dest:     newExe,
			MinSize:  minUpdateExeSize,
			SHA256:   rel.SHA256,
			Probe:    app.ProbeUpdate(),  // 「自动」时先测速（B5-39）
			OnSwitch: switchLog(rel.Tag), // 慢了换线路（B5-40），界面上没有地方说，只写程序日志
		}, func(done, total int64) {
			dlMu.Lock()
			if dlGen == gen && dlState.Phase == "downloading" {
				dlState.Done = done
				if total > 0 {
					dlState.Total = total
				}
			}
			dlMu.Unlock()
		})
		dlMu.Lock()
		defer dlMu.Unlock()
		if dlGen != gen {
			return
		}
		dlCancel = nil
		if err != nil {
			wrapped := wrapUpdateFallbackHint(fmt.Errorf("下载新版本失败: %w", err), "请检查网络后重试，或去发布页手动下载")
			dlState.Phase = "error"
			dlState.Error = wrapped.Error()
			dlState.ErrHint = errhint.FromError(wrapped)
			return
		}
		sz := dlState.Total
		if st, serr := os.Stat(newExe); serr == nil {
			sz = st.Size()
		}
		readyRel = rel
		readyPath = newExe
		dlState.Phase = "ready"
		dlState.Done = sz
		dlState.Total = sz
		dlState.Error = ""
		dlState.ErrHint = ""
	}()

	return snap, nil
}

// ApplyReady 安装已下载并校验通过的新版本（两步更新的第二步）；若尚未预下载则兼容旧流程直接检查、下载并安装。
func ApplyReady(ctx context.Context, repo string) error {
	if err := ensureSelfUpdateSupported(); err != nil {
		return err
	}
	dlMu.Lock()
	phase := dlState.Phase
	rel := readyRel
	path := readyPath
	dlMu.Unlock()

	if phase == "downloading" {
		return fmt.Errorf("新版本正在下载中，请等待下载完成后再重启安装")
	}
	if phase == "ready" && rel != nil && path != "" {
		if _, ok := verifyFileSHA256(path, rel.SHA256, minUpdateExeSize); !ok {
			dlMu.Lock()
			dlState.Phase = "error"
			dlState.Error = "已下载的更新文件不存在或校验未通过，请重新下载"
			readyRel = nil
			readyPath = ""
			dlMu.Unlock()
			return fmt.Errorf("已下载的更新文件不存在或校验未通过，请重新下载")
		}
		if runtime.GOOS == "linux" {
			if err := applyLinuxArchive(path); err != nil {
				dl.RemoveDownload(path)
				dlMu.Lock()
				dlState.Phase = "error"
				dlState.Error = err.Error()
				dlState.ErrHint = errhint.FromError(err)
				readyRel = nil
				readyPath = ""
				dlMu.Unlock()
				return err
			}
			dlMu.Lock()
			readyRel = nil
			readyPath = ""
			dlMu.Unlock()
			return nil
		}
		exe, err := currentExePath()
		if err != nil {
			return err
		}
		return swapRunner(app.Base, exe, path, os.Getpid())
	}

	// 兼容一步式旧调用：直接检查并下载安装
	checked, has, err := Check(ctx, repo)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("已是最新版本")
	}
	return Apply(ctx, checked)
}
