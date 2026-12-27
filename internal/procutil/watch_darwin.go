package procutil

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"minedeck/internal/atomicfile"
)

const guardFlag = "--minedeck-watch-children"

type watchState struct {
	Children []childIdentity
	Finished bool
}

var guard struct {
	sync.Mutex
	path     string
	writer   io.WriteCloser
	children map[int]childIdentity
}

// WatchdogMode 仅供同一可执行文件启动的辅助进程使用。管道只传递身份快照。
func WatchdogMode() bool {
	if len(os.Args) != 3 || os.Args[1] != guardFlag {
		return false
	}
	parent, err := strconv.Atoi(os.Args[2])
	st, statErr := os.Stdin.Stat()
	if err != nil || parent <= 1 || parent != os.Getppid() || statErr != nil || st.Mode()&os.ModeNamedPipe == 0 {
		return true
	}
	watch(os.Stdin, parent)
	return true
}

func watch(r io.Reader, parent int) {
	decoder := json.NewDecoder(r)
	var last []childIdentity
	for {
		var msg watchState
		if decoder.Decode(&msg) != nil {
			break
		}
		if msg.Finished {
			return
		}
		last = msg.Children
	}
	// 正常运行时管道意外断开不能中断服务器。父进程强退后等待系统完成重新托管。
	for i := 0; i < 20 && os.Getppid() == parent; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if os.Getppid() == parent {
		return
	}
	stopOrphans(last)
}

func stopOrphans(children []childIdentity) {
	if len(children) == 0 {
		return
	}
	waiting := make([]childIdentity, 0, len(children))
	for _, c := range children {
		if !c.orphan() {
			continue
		}
		if err := syscall.Kill(-c.PID, syscall.SIGTERM); err == nil {
			log.Printf("正在停止上次运行遗留的子进程，进程号 %d", c.PID)
			waiting = append(waiting, c)
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for len(waiting) > 0 && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		alive := waiting[:0]
		for _, c := range waiting {
			if t, ok := startStamp(c.PID, 1); ok && t == c.Started {
				alive = append(alive, c)
			}
		}
		waiting = alive
	}
	for _, c := range waiting {
		if c.orphan() {
			_ = syscall.Kill(-c.PID, syscall.SIGKILL)
		}
	}
}

func loadChildren(path string) []childIdentity {
	file, err := os.Lstat(path)
	if err != nil || !file.Mode().IsRegular() || file.Mode().Perm()&0077 != 0 || file.Size() > 1<<20 {
		return nil
	}
	stat, ok := file.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return nil
	}
	data, err := os.ReadFile(path)
	var saved watchState
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Finished {
		return nil
	}
	return saved.Children
}

func startHelper() (io.WriteCloser, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, guardFlag, strconv.Itoa(os.Getpid()))
	// 独立会话避免终端发出的中断信号同时打到辅助进程。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		pipe.Close()
		return nil, err
	}
	go func() { _ = cmd.Wait() }()
	return pipe, nil
}

// StartWatchdog 在数据目录的单实例锁内调用，先处理上一次的记录，再启动监护。
func StartWatchdog(base string) func() {
	path := filepath.Join(base, ".minedeck-children.json")
	old := loadChildren(path)
	if len(old) > 0 {
		stopOrphans(old)
	}
	guard.Lock()
	defer guard.Unlock()
	guard.path = path
	guard.children = make(map[int]childIdentity)
	pipe, err := startHelper()
	if err != nil {
		log.Printf("无法启动进程监护，将在下次启动时检查：%v", err)
	}
	guard.writer = pipe
	if len(old) > 0 {
		saveChildren(false)
	}
	return func() {
		guard.Lock()
		defer guard.Unlock()
		saveChildren(true)
		if guard.writer != nil {
			guard.writer.Close()
			guard.writer = nil
		}
		guard.children = nil
	}
}

// 同一个锁保护磁盘和管道顺序。写盘失败时仍保留管道监护，反之亦然。
func saveChildren(done bool) {
	state := watchState{Finished: done}
	for _, c := range guard.children {
		state.Children = append(state.Children, c)
	}
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	if len(state.Children) == 0 {
		if st, e := os.Lstat(guard.path); e == nil && st.Mode().IsRegular() && len(loadChildren(guard.path)) > 0 {
			err = os.Remove(guard.path)
		}
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else {
		// 正常收尾超时仍有子进程时，留给下一次启动再次核实。
		if done {
			pending := state
			pending.Finished = false
			data, _ = json.Marshal(pending)
		}
		err = atomicfile.WriteProtected(guard.path, data, 0600)
	}
	if err != nil {
		log.Printf("无法保存进程监护记录：%v", err)
	}
	if guard.writer != nil {
		if err := json.NewEncoder(guard.writer).Encode(state); err != nil {
			log.Printf("进程监护已断开，保留启动检查：%v", err)
			guard.writer.Close()
			guard.writer = nil
		}
	}
}

func TrackChild(cmd *exec.Cmd) func() {
	guard.Lock()
	defer guard.Unlock()
	if guard.children == nil {
		return func() {}
	}
	child, ok := childRecord(cmd)
	if !ok || !child.valid() {
		log.Printf("无法核实子进程 %d 的身份，未登记监护", cmd.Process.Pid)
		return func() {}
	}
	guard.children[child.PID] = child
	saveChildren(false)
	return func() {
		guard.Lock()
		defer guard.Unlock()
		if guard.children[child.PID] == child {
			delete(guard.children, child.PID)
			saveChildren(false)
		}
	}
}
