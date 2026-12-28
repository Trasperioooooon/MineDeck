package tasks

import (
	"maps"

	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/msg"
)

// 失败任务一键重试的哨兵错误（供操作层映射到 404 / 409）。
var (
	ErrTaskNotFound = msg.Errorf("progress.retry.gone", nil, "任务不存在")
	ErrCannotRetry  = msg.Errorf("progress.retry.unsupported", nil, "该任务不支持重试")
)

const (
	failedFileName     = "failed.json"
	stashDirName       = "files"
	maxPersistedFailed = 50
)

var stashCounter atomic.Uint64

// RetrySpec 记录任务失败后「原样再提交一次」所需的操作名、原始参数与可选上传暂存文件。
type RetrySpec struct {
	Op         string          `json:"op"`
	Args       json.RawMessage `json:"args"`
	StashFile  string          `json:"stashFile,omitempty"`  // <storeDir>/files/ 下的暂存文件名
	RestoreRel string          `json:"restoreRel,omitempty"` // 重试时放回 cacheDir 下的相对路径（正斜杠）
	Persist    bool            `json:"-"`                    // 失败时是否持久化到 failed.json
	CanRetryFn func() bool     `json:"-"`                    // 运行期附加校验（例如内存里的 worldPlan 仍有效）
}

type persistedFailed struct {
	WebHint       string               `json:"webHint,omitempty"`
	TitleMsg      *msg.Message         `json:"titleMsg,omitempty"`
	ErrorMsg      *msg.Message         `json:"errorMsg,omitempty"`
	ErrHintMsg    *msg.Message         `json:"errHintMsg,omitempty"`
	LogMessages   map[int]*msg.Message `json:"logMessages,omitempty"`
	WebLines      map[int]string       `json:"webLines,omitempty"`
	WebNotes      map[int]string       `json:"webNotes,omitempty"`
	WebError      string               `json:"webError,omitempty"`
	ID            string               `json:"id"`
	Title         string               `json:"title"`
	Kind          string               `json:"kind,omitempty"`
	Inst          string               `json:"inst,omitempty"`
	Core          string               `json:"core,omitempty"`
	MC            string               `json:"mc,omitempty"`
	SourceName    string               `json:"sourceName,omitempty"`
	LogCut        int                  `json:"logCut,omitempty"`
	Steps         []Step               `json:"steps"`
	Log           []string             `json:"log"`
	Err           string               `json:"error"`
	ErrHint       string               `json:"errHint,omitempty"`
	Warnings      []Warning            `json:"warnings,omitempty"`
	CleanupFailed bool                 `json:"cleanupFailed,omitempty"`
	Retry         RetrySpec            `json:"retry"`
}

// NewManagerAt 创建带磁盘持久化的任务管理器；storeDir 为空时退回纯内存模式。
// 若 storeDir/failed.json 不存在，不会提前建目录，确保未同意协议前不落任何文件。
func NewManagerAt(storeDir string) *Manager {
	mg := &Manager{m: map[string]*Task{}, storeDir: strings.TrimSpace(storeDir)}
	if mg.storeDir != "" {
		mg.loadFailed()
	}
	return mg
}

func (mg *Manager) failedPath() string { return filepath.Join(mg.storeDir, failedFileName) }
func (mg *Manager) filesDir() string   { return filepath.Join(mg.storeDir, stashDirName) }

// SetRetry 为指定任务绑定失败重试信息（按编号查找，避免异步任务极快结束时的竞态）。
func (mg *Manager) SetRetry(id string, spec RetrySpec) {
	if t := mg.Get(id); t != nil {
		t.SetRetry(spec)
		return
	}
	if spec.StashFile != "" {
		mg.RemoveStash(spec.StashFile)
	}
}

// SetRetry 为任务绑定失败重试信息；若任务已成功或已取消则立即清理暂存文件；若已失败则立即落盘。
func (t *Task) SetRetry(spec RetrySpec) {
	cp := spec
	if len(spec.Args) > 0 {
		cp.Args = append(json.RawMessage(nil), spec.Args...)
	}
	t.mu.Lock()
	if t.ended && (t.err == "" || t.endCancel) {
		t.mu.Unlock()
		if t.mgr != nil && cp.StashFile != "" {
			t.mgr.RemoveStash(cp.StashFile)
		}
		return
	}
	oldStash := ""
	if t.retry != nil && t.retry.StashFile != "" && t.retry.StashFile != cp.StashFile {
		oldStash = t.retry.StashFile
	}
	t.retry = &cp
	shouldPersist := t.ended && t.err != "" && !t.endCancel && cp.Persist
	t.mu.Unlock()
	if t.mgr != nil && oldStash != "" {
		t.mgr.RemoveStash(oldStash)
	}
	if shouldPersist && t.mgr != nil {
		t.mgr.saveFailed(nil)
	}
}

func (t *Task) stashOKLocked() bool {
	if t.retry == nil || t.retry.StashFile == "" {
		return true
	}
	if t.mgr == nil || t.mgr.storeDir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(t.mgr.filesDir(), filepath.Base(t.retry.StashFile)))
	return err == nil && !st.IsDir()
}

func (t *Task) canRetryLocked() bool {
	if !t.ended || t.err == "" || t.endCancel || t.retrying || t.retry == nil {
		return false
	}
	if t.retry.CanRetryFn != nil && !t.retry.CanRetryFn() {
		return false
	}
	return t.stashOKLocked()
}

// StashUpload 在异步导入删除 cache/ 下的原上传包之前，在 <storeDir>/files/ 留一份副本（优先硬链接，失败回退复制）。
// 纯内存模式（storeDir 为空）返回空文件名、nil 错误。
func (mg *Manager) StashUpload(srcPath string) (string, error) {
	if mg.storeDir == "" {
		return "", nil
	}
	st, err := os.Stat(srcPath)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("暂存上传文件失败：源文件不可读")
	}
	if err := os.MkdirAll(mg.filesDir(), 0o755); err != nil {
		return "", err
	}
	base := safeStashBase(filepath.Base(srcPath))
	name := fmt.Sprintf("%d-%d-%s", time.Now().UnixNano(), stashCounter.Add(1), base)
	dst := filepath.Join(mg.filesDir(), name)
	if err := linkOrCopy(srcPath, dst); err != nil {
		return "", err
	}
	return name, nil
}

// RemoveStash 删除一条暂存上传文件（忽略不存在）。
func (mg *Manager) RemoveStash(name string) {
	if mg.storeDir == "" || name == "" {
		return
	}
	_ = os.Remove(filepath.Join(mg.filesDir(), filepath.Base(name)))
}

// BeginRetry 校验任务是否可重试并锁定本次重试；需要上传文件时恢复到 cacheDir 下对应位置。
// 调原操作成功拿到新 taskId 后必须调用 commit()；若同步报错未建出新任务，调用 rollback() 保留原任务可重试状态。
func (mg *Manager) BeginRetry(id, cacheDir string) (spec RetrySpec, commit func(), rollback func(), err error) {
	t := mg.Get(id)
	if t == nil {
		return RetrySpec{}, nil, nil, ErrTaskNotFound
	}
	t.mu.Lock()
	if !t.ended {
		t.mu.Unlock()
		return RetrySpec{}, nil, nil, msg.Errorf("progress.retry.running", nil, "%w：任务尚未结束", ErrCannotRetry)
	}
	if t.err == "" || t.endCancel {
		t.mu.Unlock()
		return RetrySpec{}, nil, nil, ErrCannotRetry
	}
	if t.retrying {
		t.mu.Unlock()
		return RetrySpec{}, nil, nil, msg.Errorf("progress.retry.pending", nil, "%w：正在重试中", ErrCannotRetry)
	}
	if t.retry == nil || (t.retry.CanRetryFn != nil && !t.retry.CanRetryFn()) {
		t.mu.Unlock()
		return RetrySpec{}, nil, nil, ErrCannotRetry
	}
	spec = *t.retry
	if len(t.retry.Args) > 0 {
		spec.Args = append(json.RawMessage(nil), t.retry.Args...)
	}
	t.retrying = true
	t.mu.Unlock()

	resetRetrying := func() {
		t.mu.Lock()
		t.retrying = false
		t.mu.Unlock()
	}

	var restoredPath string
	if spec.StashFile != "" {
		if mg.storeDir == "" || cacheDir == "" || spec.RestoreRel == "" {
			resetRetrying()
			return RetrySpec{}, nil, nil, fmt.Errorf("%w：原上传文件无法恢复", ErrCannotRetry)
		}
		src := filepath.Join(mg.filesDir(), filepath.Base(spec.StashFile))
		if st, serr := os.Stat(src); serr != nil || st.IsDir() {
			resetRetrying()
			return RetrySpec{}, nil, nil, fmt.Errorf("%w：原上传文件已不在", ErrCannotRetry)
		}
		dst, rerr := joinUnderDir(cacheDir, filepath.FromSlash(spec.RestoreRel))
		if rerr != nil {
			resetRetrying()
			return RetrySpec{}, nil, nil, fmt.Errorf("%w：恢复路径不合法", ErrCannotRetry)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			resetRetrying()
			return RetrySpec{}, nil, nil, err
		}
		if err := linkOrCopy(src, dst); err != nil {
			resetRetrying()
			return RetrySpec{}, nil, nil, err
		}
		restoredPath = dst
	}

	rollback = func() {
		if restoredPath != "" {
			_ = os.Remove(restoredPath)
		}
		resetRetrying()
	}
	commit = func() {
		t.mu.Lock()
		stash := ""
		if t.retry != nil {
			stash = t.retry.StashFile
			t.retry = nil
		}
		t.retrying = false
		t.mu.Unlock()
		if stash != "" {
			mg.RemoveStash(stash)
		}
		mg.saveFailed(nil)
	}
	return spec, commit, rollback, nil
}

func (mg *Manager) loadFailed() {
	b, err := os.ReadFile(mg.failedPath())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("读取失败任务列表失败：%v", err)
		}
		return
	}
	var list []persistedFailed
	if err := json.Unmarshal(b, &list); err != nil {
		log.Printf("解析失败任务列表失败：%v", err)
		return
	}
	referenced := map[string]bool{}
	mg.mu.Lock()
	for _, rec := range list {
		if rec.ID == "" || rec.Err == "" || rec.Retry.Op == "" {
			continue
		}
		if _, dup := mg.m[rec.ID]; dup {
			continue
		}
		rs := rec.Retry
		rs.Persist = true
		t := &Task{
			mgr:      mg,
			id:       rec.ID,
			title:    rec.Title,
			titleMsg: rec.TitleMsg, errorMsg: rec.ErrorMsg, errHintMsg: rec.ErrHintMsg, logMessages: rec.LogMessages,
			webLines: rec.WebLines, webError: rec.WebError, webHint: rec.WebHint,
			kind:          rec.Kind,
			inst:          rec.Inst,
			core:          rec.Core,
			mc:            rec.MC,
			sourceName:    rec.SourceName,
			steps:         rec.Steps,
			log:           rec.Log,
			ended:         true,
			err:           rec.Err,
			errHint:       rec.ErrHint,
			warnings:      rec.Warnings,
			cleanupFailed: rec.CleanupFailed,
			cancel:        func() {},
			retry:         &rs,
		}
		// 文件中仍保存原来的完整显示行，供旧版本读取。恢复内部缓冲时去掉插入的那一行。
		for i, note := range rec.WebNotes {
			if i >= 0 && i < len(t.warnings) {
				t.warnings[i].webNote = note
			}
		}
		if rec.LogCut > 0 && len(t.log) == logMax+1 {
			t.log = slices.Delete(t.log, logHead, logHead+1)
			t.logCut = rec.LogCut
		}
		mg.m[t.id] = t
		mg.order = append(mg.order, t)
		if rs.StashFile != "" {
			referenced[filepath.Base(rs.StashFile)] = true
		}
	}
	mg.mu.Unlock()
	mg.sweepOrphanStashes(referenced)
}

func (mg *Manager) sweepOrphanStashes(keep map[string]bool) {
	ents, err := os.ReadDir(mg.filesDir())
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() || keep[e.Name()] {
			continue
		}
		_ = os.Remove(filepath.Join(mg.filesDir(), e.Name()))
	}
}

// saveFailed 把所有已失败且标记 Persist 的任务落盘。justFailed 不为空时（Fail 落盘后再置 ended=true），
// 将该任务一并视为已失败写入，保证调用方看到 ended=true 时 failed.json 已经写完。
func (mg *Manager) saveFailed(justFailed *Task) {
	if mg.storeDir == "" {
		return
	}
	mg.persistMu.Lock()
	defer mg.persistMu.Unlock()

	mg.mu.Lock()
	all := append([]*Task(nil), mg.order...)
	mg.mu.Unlock()

	type item struct {
		t   *Task
		rec persistedFailed
	}
	var items []item
	for _, t := range all {
		t.mu.Lock()
		isFailed := (t.ended || t == justFailed) && t.err != "" && !t.endCancel
		if isFailed && t.retry != nil && t.retry.Persist {
			rs := *t.retry
			if len(t.retry.Args) > 0 {
				rs.Args = append(json.RawMessage(nil), t.retry.Args...)
			}
			var notes map[int]string
			for i, w := range t.warnings {
				if w.webNote != "" {
					if notes == nil {
						notes = map[int]string{}
					}
					notes[i] = w.webNote
				}
			}
			items = append(items, item{
				t: t,
				rec: persistedFailed{
					ID:       t.id,
					Title:    t.title,
					TitleMsg: t.titleMsg, ErrorMsg: t.errorMsg, ErrHintMsg: t.errHintMsg, LogMessages: maps.Clone(t.logMessages),
					WebLines: maps.Clone(t.webLines), WebNotes: notes, WebError: t.webError, WebHint: t.webHint,
					Kind:          t.kind,
					Inst:          t.inst,
					Core:          t.core,
					MC:            t.mc,
					SourceName:    t.sourceName,
					LogCut:        t.logCut,
					Steps:         append([]Step(nil), t.steps...),
					Log:           t.logLines(),
					Err:           t.err,
					ErrHint:       t.errHint,
					Warnings:      append([]Warning(nil), t.warnings...),
					CleanupFailed: t.cleanupFailed,
					Retry:         rs,
				},
			})
		}
		t.mu.Unlock()
	}

	// 超出上限时淘汰最旧的失败任务及其暂存上传文件
	if len(items) > maxPersistedFailed {
		drop := items[:len(items)-maxPersistedFailed]
		items = items[len(items)-maxPersistedFailed:]
		for _, d := range drop {
			d.t.mu.Lock()
			stash := ""
			if d.t.retry != nil {
				stash = d.t.retry.StashFile
				d.t.retry = nil
			}
			d.t.mu.Unlock()
			if stash != "" {
				mg.RemoveStash(stash)
			}
		}
	}

	if len(items) == 0 {
		if _, err := os.Stat(mg.failedPath()); err == nil {
			_ = os.Remove(mg.failedPath())
		}
		return
	}

	out := make([]persistedFailed, len(items))
	for i, it := range items {
		out[i] = it.rec
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Printf("序列化失败任务列表失败：%v", err)
		return
	}
	if err := os.MkdirAll(mg.storeDir, 0o755); err != nil {
		log.Printf("创建失败任务目录失败：%v", err)
		return
	}
	if err := atomicfile.Write(mg.failedPath(), b, 0o644); err != nil {
		log.Printf("保存失败任务列表失败：%v", err)
	}
}

func safeStashBase(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return "upload.bin"
	}
	if len(out) > 80 {
		ext := filepath.Ext(out)
		if len(ext) > 16 {
			ext = ""
		}
		out = out[:80-len(ext)] + ext
	}
	return out
}

func joinUnderDir(base, rel string) (string, error) {
	cleanBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	full, err := filepath.Abs(filepath.Join(cleanBase, rel))
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(cleanBase, full)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", errors.New("path escapes base")
	}
	return full, nil
}

func linkOrCopy(src, dst string) error {
	_ = os.Remove(dst)
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp-" + strconv.FormatUint(stashCounter.Add(1), 10)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
