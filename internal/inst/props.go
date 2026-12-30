package inst

import (
	"context"
	"sync"

	"minedeck/internal/atomicfile"
	"minedeck/internal/serverprops"
)

// 同一个文件的「读、改、写」要串起来：两个请求同时改 server.properties，各自读到的都是改之前的内容，
// 后存的那一份会把先存的改动盖掉。临时文件名不同只保证存下去的每一份是完整的，保证不了这个。
// 登记（UseWorld）不管这件事：它故意让几个保存可以同时进行。
type keyedLock struct {
	slot chan struct{}
	refs int
}

var fileLocks = struct {
	sync.Mutex
	byKey map[string]*keyedLock
}{byKey: map[string]*keyedLock{}}

// LockKey 按逻辑键排队；不能在持有同一键时重入。请求路径用可取消的 LockKeyContext。
func LockKey(key string) func() {
	release, _ := LockKeyContext(context.Background(), key)
	return release
}

func LockKeyContext(ctx context.Context, key string) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fileLocks.Lock()
	l := fileLocks.byKey[key]
	if l == nil {
		l = &keyedLock{slot: make(chan struct{}, 1)}
		fileLocks.byKey[key] = l
	}
	l.refs++
	fileLocks.Unlock()
	drop := func() {
		fileLocks.Lock()
		l.refs--
		if l.refs == 0 {
			delete(fileLocks.byKey, key)
		}
		fileLocks.Unlock()
	}
	select {
	case l.slot <- struct{}{}:
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
	var once sync.Once
	release := func() { once.Do(func() { <-l.slot; drop() }) }
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// UpdateProps 读出 path 这份 server.properties，交给 fn 改，再存回去；整个过程和别的 UpdateProps、serverprops.ForceProp 排队。
// fn 返回错误就不存。
func UpdateProps(path string, fn func(p *serverprops.Props) error) error {
	return UpdatePropsContext(context.Background(), path, fn)
}

func UpdatePropsContext(ctx context.Context, path string, fn func(p *serverprops.Props) error) error {
	return UpdatePropsSavedContext(ctx, path, fn, nil)
}

// UpdatePropsSavedContext 同 UpdatePropsContext；存盘成功以后、放开文件的锁以前调用 saved（可以为 nil）。
// 要和这次保存一起生效的记录放在 saved 里：没存成就不会记，下一个拿到锁的人看到的文件和记录也对得上。
// 放在 fn 里记的话，存盘失败以后要另外撤销，而那时锁已经放开，撤销可能落在别人的保存之后。
func UpdatePropsSavedContext(ctx context.Context, path string, fn func(p *serverprops.Props) error, saved func()) error {
	release, err := atomicfile.LockPathContext(ctx, path)
	if err != nil {
		return err
	}
	defer release()
	p, err := serverprops.LoadProps(path)
	if err != nil {
		return err
	}
	if err := fn(p); err != nil {
		return err
	}
	if err := p.Save(path); err != nil {
		return err
	}
	if saved != nil {
		saved()
	}
	return nil
}
