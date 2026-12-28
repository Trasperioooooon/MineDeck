//go:build darwin && cgo

package main

/*
#include "probe_darwin.h"
*/
import "C"

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"
)

// 通过匿名管道控制测试音。控制进程退出时写端关闭，子进程也随之退出。
func childMain(exe, role string) error {
	switch role {
	case "parent":
		cmd := exec.Command(exe, "--child", "b")
		cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
		return cmd.Run()
	case "quiet":
		fmt.Println(1)
		_, err := io.Copy(io.Discard, os.Stdin)
		return err
	case "a", "b":
		freq := toneA
		if role == "b" {
			freq = toneB
		}
		return playTone(freq)
	default:
		return errors.New("未识别的测试进程")
	}
}

func playTone(freq int) error {
	in := bufio.NewReader(os.Stdin)
	defer C.MDStopTone()
	command := byte('r')
	for {
		switch command {
		case 'x':
			// 完全关闭输出，保留子进程。延迟测量使用的 s 命令只会输出零采样。
			if status := C.MDStopTone(); status != 0 {
				return fmt.Errorf("停止测试音失败（%d）", status)
			}
			fmt.Println(C.MDProbeNow())
		case 'r', 'p', 's':
			if command == 'r' {
				if status := C.MDStartTone(C.int(freq)); status != 0 {
					fmt.Println(-max(int64(status), -int64(status)))
					return fmt.Errorf("启动测试音失败（%d）", status)
				}
			} else {
				C.MDRequestTone(C.int(command))
			}
			deadline := time.Now().Add(3 * time.Second)
			for C.MDToneTime() == 0 && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			fmt.Println(C.MDToneTime())
		default:
			return errors.New("未识别的测试音命令")
		}
		var err error
		command, err = in.ReadByte()
		if err != nil {
			return nil
		}
	}
}

type child struct {
	cmd     *exec.Cmd
	control io.WriteCloser
	times   chan int64
}

func startChild(exe, role string) (*child, error) {
	cmd := exec.Command(exe, "--child", role)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	c := &child{cmd: cmd, control: in, times: make(chan int64, 1)}
	go func() {
		defer close(c.times)
		reader := bufio.NewReader(out)
		for {
			var ns int64
			if _, err := fmt.Fscan(reader, &ns); err != nil {
				return
			}
			c.times <- ns
		}
	}()
	select {
	case stamp, ok := <-c.times:
		if ok && stamp > 0 {
			return c, nil
		}
		c.close()
		return nil, fmt.Errorf("测试进程未开始输出（%d）", stamp)
	case <-time.After(5 * time.Second):
		c.close()
		return nil, errors.New("测试进程启动超时")
	}
}

func (c *child) pid() uint32 { return uint32(c.cmd.Process.Pid) }

func (c *child) close() {
	if c == nil || c.cmd.ProcessState != nil {
		return
	}
	c.control.Close()
	timer := time.AfterFunc(2*time.Second, func() { _ = c.cmd.Process.Kill() })
	defer timer.Stop()
	_ = c.cmd.Wait()
}

func (c *child) terminate() error {
	if err := c.cmd.Process.Kill(); err != nil {
		return err
	}
	c.control.Close()
	_ = c.cmd.Wait()
	return nil
}

func monotonicNow() int64 { return int64(C.MDProbeNow()) }
