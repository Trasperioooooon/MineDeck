package catalog

import (
	"context"
	"errors"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/msg"
	"minedeck/internal/serverprops"
)

// 服务器执行 whitelist on / off 时，按内存里的值改写整份 server.properties（原版、Paper、Fabric、NeoForge、Forge 上实测）。
// 服务器启动以后才保存、要等重启生效的项不在它的内存里，于是被改回原值，界面上没有任何提示。
//
// 这里记下每台服务器这一次运行里经 MineDeck 保存过的项。服务器说白名单开关变了（这句话在它改写完文件以后才说），
// 就把记下的项里被改回去的重新写进文件。命令是谁发的都一样：玩家页的开关、「游戏内 AI」页的一键开启、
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
}

// whitelistChangedRe 服务器说白名单开关变了的那一行。1.13 起是「Whitelist is now turned on / off」，
// 更早是「Turned on / off the whitelist」。「already turned on」不在内：那时开关没有变，服务器也不改写文件。
var whitelistChangedRe = regexp.MustCompile(`(?i)whitelist is now turned (?:on|off)|turned (?:on|off) the whitelist`)

// rememberProps 记下 i 刚写进 server.properties 的项，返回撤销这次记录的函数（随后存盘没成时调用）。
// 要在文件的锁里调用：写回那一步（restoreKeptProps）也在同一把锁里读这份记录，两边的先后才不会错。
//
// 只在服务器进程在的时候记：停着时保存的，下次启动服务器自己就读到了。white-list 不记：
// 这一项以服务器改写的为准，把设置页早先保存的值写回去，文件就和运行中的服务器不一致了。
func (c *cat) rememberProps(i *inst.Instance, pairs []serverprops.KV) (undo func()) {
	undo = func() {}
	if i.Status() == "stopped" {
		return undo
	}
	run := i.LastStart()
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.byInst == nil {
		c.kept.byInst = map[string]*keptProps{}
	}
	k := c.kept.byInst[i.Name]
	if k == nil || !k.run.Equal(run) {
		k = &keptProps{run: run, pairs: map[string]string{}}
		c.kept.byInst[i.Name] = k
	}
	type was struct {
		val string
		had bool
	}
	before := map[string]was{}
	for _, kv := range pairs {
		key, val := cleanProp(kv)
		if key == "" || key == "white-list" {
			continue
		}
		if _, seen := before[key]; !seen {
			old, had := k.pairs[key]
			before[key] = was{old, had}
		}
		k.pairs[key] = val
	}
	return func() {
		c.kept.mu.Lock()
		defer c.kept.mu.Unlock()
		if c.kept.byInst[i.Name] != k {
			return
		}
		for key, w := range before {
			if w.had {
				k.pairs[key] = w.val
			} else {
				delete(k.pairs, key)
			}
		}
	}
}

// keptFor 这一次运行里为 i 记下的项的副本；进程不在了，或者已经换了一次运行，返回 nil 并丢掉旧记录。
func (c *cat) keptFor(i *inst.Instance) map[string]string {
	alive, run := i.Status() != "stopped", i.LastStart()
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	k := c.kept.byInst[i.Name]
	if k == nil {
		return nil
	}
	if !alive || !k.run.Equal(run) {
		delete(c.kept.byInst, i.Name)
		return nil
	}
	out := make(map[string]string, len(k.pairs))
	for key, val := range k.pairs {
		out[key] = val
	}
	return out
}

// onServerLine 服务器每输出一行调用一次（在读输出的协程里，要快）：认出白名单开关变了，就另起协程把被改写掉的项写回去。
func (c *cat) onServerLine(name, line string) {
	// 绝大多数行和白名单无关，先用便宜的办法筛掉
	if !strings.Contains(line, "hitelist") || !whitelistChangedRe.MatchString(line) {
		return
	}
	i, err := c.Mgr.Get(name)
	if err != nil {
		return
	}
	go func() {
		if err := c.restoreKeptProps(context.Background(), i); err != nil {
			log.Printf("server.properties 被服务器改写以后，没能把「%s」这次运行里保存的设置写回去：%v", name, err)
		}
	}()
}

// restoreKeptProps 把这一次运行里记下的项里、现在文件中不是保存时那个值的，重新写进 server.properties。
// 没有记录、或者文件里的值都对，就不动文件。
func (c *cat) restoreKeptProps(ctx context.Context, i *inst.Instance) error {
	if len(c.keptFor(i)) == 0 {
		return nil
	}
	// 和别的保存一样登记着：正在换地图（那时进程已经不在）就不写
	release, err := c.Mgr.UseWorldMessage(i, msg.New("start.saving", nil, "保存设置"))
	if err != nil {
		return nil
	}
	defer release()
	err = inst.UpdatePropsContext(ctx, i.PropsPath(), func(p *serverprops.Props) error {
		// 在文件的锁里再取一次记录：等锁的时候可能又保存过，或者进程已经退出
		pairs := c.keptFor(i)
		// 服务器改写出来的文件里一定有 white-list。没有的话，读到的不是它写完的那一份，不往里写
		if _, ok := p.Get("white-list"); !ok || len(pairs) == 0 {
			return errKeepProps
		}
		changed := false
		for key, val := range pairs {
			if cur, ok := p.Get(key); !ok || cur != val {
				p.Set(key, val)
				changed = true
			}
		}
		if !changed {
			return errKeepProps
		}
		return nil
	})
	if errors.Is(err, errKeepProps) {
		return nil
	}
	return err
}
