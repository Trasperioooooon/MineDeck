package catalog

import (
	"bytes"
	"context"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"minedeck/internal/atomicfile"
	"minedeck/internal/inst"
	"minedeck/internal/msg"
	"minedeck/internal/serverprops"
)

// 服务器执行 whitelist on / off 时，按内存里的值改写整份 server.properties（原版、Paper、Fabric、NeoForge、Forge 上实测）。
// 服务器启动以后才保存、要等重启生效的项不在它的内存里，于是被改回原值，界面上没有任何提示。
//
// 这里记下每台服务器这一次运行里经 MineDeck 保存过的项。服务器说白名单开关变了（这句话在它改写完文件以后才说），
// 稍等一下、确认它没有接着再改，就把记下的项里被改回去的重新写进文件。命令是谁发的都一样：玩家页的开关、「游戏内 AI」页的一键开启、
// 控制台或游戏里的管理员。启动中发的命令留到启动完成时执行，也是到那时才说这句话。
//
// 不经 MineDeck 改的（直接编辑文件）不在记录里，保不住。

// keptProps 一台服务器这一次运行里保存过的项。
type keptProps struct {
	run   time.Time // 哪一次运行（进程的启动时间）。换了一次运行，上一次记的已经随重启生效，作废
	pairs map[string]string
}

// propsKeeper 各台服务器的记录，按服务器名存放。
type propsKeeper struct {
	mu     sync.Mutex
	byInst map[string]*keptProps
	said   map[string]uint64 // 各台服务器说过几次「白名单开关变了」，用来只在最后一次以后写回
}

// whitelistChangedRe 服务器说白名单开关变了的那一行。1.13 起是「Whitelist is now turned on / off」，
// 更早是「Turned on / off the whitelist」。「already turned on」不在内：那时开关没有变，服务器也不改写文件。
var whitelistChangedRe = regexp.MustCompile(`(?i)whitelist is now turned (?:on|off)|turned (?:on|off) the whitelist`)

// propsRestoreDelay 服务器说白名单开关变了以后，等这么久没有再说才写回。两条命令挨着执行时（连点开、关），
// 服务器会连着改写两次：第一句话刚出来就动手的话，读到的可能是第一次改写的那一份，写回去就把第二次改写的 white-list 盖成了旧值。
// 是变量：测试里缩短。
var propsRestoreDelay = 250 * time.Millisecond

// rememberProps 记下名为 name 的服务器刚写进 server.properties 的项。
// 在存盘成功以后、文件的锁放开以前调用（inst.UpdatePropsSavedContext 的 saved）：没存成的不记；
// 写回那一步（restoreKeptProps）也在同一把锁里读这份记录，两边的先后不会错。
// alive、run 是进锁以前取的进程状态和启动时间：不在文件的锁里再去拿进程的锁。
//
// 只在服务器进程在的时候记：停着时保存的，下次启动服务器自己就读到了。white-list 不记：
// 这一项以服务器改写的为准，把设置页早先保存的值写回去，文件就和运行中的服务器不一致了。
func (c *cat) rememberProps(name string, alive bool, run time.Time, pairs []serverprops.KV) {
	if !alive {
		return
	}
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.byInst == nil {
		c.kept.byInst = map[string]*keptProps{}
	}
	k := c.kept.byInst[name]
	if k == nil || !k.run.Equal(run) {
		k = &keptProps{run: run, pairs: map[string]string{}}
		c.kept.byInst[name] = k
	}
	for _, kv := range pairs {
		if key, val := cleanProp(kv); key != "" && key != "white-list" {
			k.pairs[key] = val
		}
	}
}

// keptFor 为这一次运行（启动时间是 run）记下的项的副本；记的是别的一次运行，返回 nil 并丢掉旧记录。
func (c *cat) keptFor(name string, run time.Time) map[string]string {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	k := c.kept.byInst[name]
	if k == nil {
		return nil
	}
	if !k.run.Equal(run) {
		delete(c.kept.byInst, name)
		return nil
	}
	out := make(map[string]string, len(k.pairs))
	for key, val := range k.pairs {
		out[key] = val
	}
	return out
}

// onServerLine 服务器每输出一行调用一次（在读输出的协程里，要快）：认出白名单开关变了，就定一个稍后的时刻去写回。
func (c *cat) onServerLine(name, line string) {
	// 绝大多数行和白名单无关，先用便宜的办法筛掉
	if !strings.Contains(line, "hitelist") || !whitelistChangedRe.MatchString(line) {
		return
	}
	c.kept.mu.Lock()
	if c.kept.said == nil {
		c.kept.said = map[string]uint64{}
	}
	c.kept.said[name]++
	nth := c.kept.said[name]
	c.kept.mu.Unlock()
	time.AfterFunc(propsRestoreDelay, func() {
		c.kept.mu.Lock()
		last := c.kept.said[name] == nth
		c.kept.mu.Unlock()
		if !last { // 这期间它又说了一次：由那一次去写
			return
		}
		i, err := c.Mgr.Get(name)
		if err != nil {
			return
		}
		if err := c.restoreKeptProps(context.Background(), i); err != nil {
			log.Printf("server.properties 被服务器改写以后，没能把「%s」这次运行里保存的设置写回去：%v", name, err)
		}
	})
}

// restoreKeptProps 把这一次运行里记下的项里、现在文件中不是保存时那个值的，重新写进 server.properties。
// 没有记录，或者文件里的值都对，就不动文件。
//
// 不看进程还在不在：服务器改写完文件随即退出（崩溃，或者用户接着点了停止、重启）时更要写回，
// 否则下次启动读到的就是被改回去的值，保存过的设置再也回不来。记录按运行区分，进程退出以后、
// 下一次启动以前，启动时间还是这一次的，记录仍然有效。
func (c *cat) restoreKeptProps(ctx context.Context, i *inst.Instance) error {
	run := i.LastStart()
	if len(c.keptFor(i.Name, run)) == 0 {
		return nil
	}
	// 和别的保存一样登记着。正在换地图、或者这台服务器已经被删掉重建时登记不上，就不写：
	// 换地图会有意改掉文件里的几项，拿早先记下的值去盖是错的
	release, err := c.Mgr.UseWorldMessage(i, msg.New("start.saving", nil, "保存设置"))
	if err != nil {
		return nil
	}
	defer release()
	path := i.PropsPath()
	unlock, err := atomicfile.LockPathContext(ctx, path)
	if err != nil {
		return err
	}
	defer unlock()
	for try := 0; try < 3; try++ {
		was, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		p := serverprops.ParseProps(was)
		// 在文件的锁里取记录：等锁的时候可能又保存过
		pairs := c.keptFor(i.Name, run)
		// 服务器改写出来的文件里一定有 white-list。没有的话，读到的不是它写完的那一份，不往里写
		if _, ok := p.Get("white-list"); !ok || len(pairs) == 0 {
			return nil
		}
		changed := false
		for key, val := range pairs {
			if cur, ok := p.Get(key); !ok || cur != val {
				p.Set(key, val)
				changed = true
			}
		}
		if !changed {
			return nil
		}
		// 写以前再看一眼：读完到现在服务器又改写了一次的，照它新写的那一份重来。
		// 服务器写这份文件不经过 MineDeck 的锁，这一眼和落盘之间仍有极短的空隙，挡不住的只剩这一段
		if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, was) {
			continue
		}
		return p.Save(path)
	}
	return nil // 文件一直在变：这一次不写，它下一次说话时再来
}
