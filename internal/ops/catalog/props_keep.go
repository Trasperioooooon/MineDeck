package catalog

import (
	"bytes"
	"context"
	"errors"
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
// 写回的时刻还没到进程就退出了，照样写回；连下一次启动都赶在前面的，起进程以前补上（restorePendingProps）。
// 两种情形下，新进程读到的都是保存过的值。
//
// 记录只在同一次运行里、并且服务器没有被占过位时作数（keptKey）：换了一次运行，记下的已经随重启生效；
// 换地图、换回、还原备份这些事会占位，换地图还会有意改掉 server.properties 里的几项，之后再拿早先记下的值去盖是错的。
//
// 不经 MineDeck 改的（直接编辑文件）不在记录里，保不住。

// keptKey 一份记录是为哪一段时间记的。两项有一项变了，记录作废。
type keptKey struct {
	run   uint64 // 哪一次运行（inst.Instance.RunID）
	world uint64 // 服务器被占过几次位（inst.Instance.WorldChanges）
}

// keptKeyOf 这台服务器现在处在哪一段时间。两项都不取锁，可以在文件的锁里读。
func keptKeyOf(i *inst.Instance) keptKey { return keptKey{run: i.RunID(), world: i.WorldChanges()} }

// keptProps 一台服务器这一次运行开始以来保存过的项：进程在的时候保存的，和它退出以后、下一次启动以前保存的。
type keptProps struct {
	key   keptKey
	pairs map[string]string
}

// propsKeeper 各台服务器的记录，按服务器名存放。
type propsKeeper struct {
	mu     sync.Mutex
	byInst map[string]*keptProps
	said   map[string]uint64        // 各台服务器说过几次「白名单开关变了」，用来只在最后一次以后写回
	done   map[string]uint64        // 其中第几次已经轮到写回。比 said 小，说明最近的一次还没写
	work   map[string]*sync.Mutex   // 每台服务器一把：写回同时只做一个（见 restoreIfDue）
	heard  map[string]chan struct{} // 各台服务器下一次对白名单开关的命令回话时关掉的信号，见 whitelistAnswer
	queued map[string]uint64        // 各台服务器在哪一次启动中（inst.Instance.RunID）收到过开关的命令、还没回话，见 resendWhitelist
}

// whitelistChangedRe 服务器说白名单开关变了的那一行。1.13 起是「Whitelist is now turned on / off」，
// 更早是「Turned on / off the whitelist」。「already turned on」不在内：那时开关没有变，服务器也不改写文件。
//
// 服务端自己不翻译控制台，Mohist 会：系统语言是中文时按游戏的官方译文说。它只带简体和繁体（台湾）两种，
// 这里按 1.7.10 至 26.4.1 的语言文件列出两种译文的各种写法，香港的译文一并认：
//   - 简体：1.13 起「白名单已开启 / 已关闭」，更早「白名单验证已启用 / 已关闭」。
//   - 繁体：1.13 起「已啟用 / 已關閉白名單」，更早「啟用（開啟）/ 關閉白名單」；香港「白名單已啟用 / 已關閉」。
var whitelistChangedRe = regexp.MustCompile(`(?i)whitelist is now turned (?:on|off)|turned (?:on|off) the whitelist` +
	`|白名单(?:验证)?已(?:开启|启用|关闭)|(?:啟用|開啟|關閉)白名單|白名單已(?:啟用|關閉)`)

// whitelistAnswerRe 服务器对 whitelist on / off 的回话：开关变了的那一句，或者没有变时的「already turned on / off」。
// 只用来知道这条命令它已经执行完（见 sendWhitelist），不据此改任何东西。没有变时的中文译文是
// 「白名单原已开启 / 原已关闭」「白名單已經（原本已）啟用 / 關閉」。
var whitelistAnswerRe = regexp.MustCompile(whitelistChangedRe.String() + `|whitelist is already turned (?:on|off)` +
	`|白名单原已(?:开启|关闭)|白名單(?:已經|原本已)(?:啟用|關閉)`)

// whitelistCrashedRe 服务器执行 whitelist on / off 时自己出了异常、没有执行的那一行，见 resendWhitelist。
var whitelistCrashedRe = regexp.MustCompile(`\]: Command exception: /whitelist (?:on|off)\s*$`)

// propsRestoreDelay 服务器说白名单开关变了以后，等这么久没有再说才写回。两条命令挨着执行时（连点开、关），
// 服务器会连着改写两次：第一句话刚出来就动手的话，读到的可能是第一次改写的那一份，写回去就把第二次改写的 white-list 盖成了旧值。
// 是变量：测试里缩短。
var propsRestoreDelay = 250 * time.Millisecond

// 到了时刻却没写成（文件一时读不到、被别的程序占着落不了盘、一直在变）：隔 propsRestoreRetry 再试，一共试 propsRestoreTries 次。
// 次数有限，是为了让「还没写回」只存在几秒钟：起进程以前会把还没写回的补上（restorePendingProps），
// 这个状态留得久了，补的时候可能盖掉服务器停着的这段时间里换地图或者直接改文件留下的值。
// 间隔是变量：测试里缩短。
var propsRestoreRetry = time.Second

const propsRestoreTries = 3

// rememberProps 记下名为 name 的服务器刚写进 server.properties 的项。key 是它现在处在哪一段时间（keptKeyOf）。
// 在存盘成功以后、文件的锁放开以前调用（inst.UpdatePropsSavedContext 的 saved）：没存成的不记；
// 写回那一步（restoreKeptProps）也在同一把锁里读这份记录，两边的先后不会错。
// key 也要在这时取，不能在等锁以前取：等锁期间服务器可能已经启动。
//
// 服务器停着时保存的也记，记在刚结束的那一次运行名下：服务器说完那句话就退出时，写回在退出以后才做，
// 这中间保存的值比记录里原有的新，写回时要以它为准。下一次启动以后，这份记录随之作废。
// white-list 不记：这一项以服务器改写的为准，把设置页早先保存的值写回去，文件就和运行中的服务器不一致了。
func (c *cat) rememberProps(name string, key keptKey, pairs []serverprops.KV) {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.byInst == nil {
		c.kept.byInst = map[string]*keptProps{}
	}
	k := c.kept.byInst[name]
	if k == nil || k.key != key {
		k = &keptProps{key: key, pairs: map[string]string{}}
		c.kept.byInst[name] = k
	}
	for _, kv := range pairs {
		if key, val := cleanProp(kv); key != "" && key != "white-list" {
			k.pairs[key] = val
		}
	}
}

// keptFor 为 key 这一段时间记下的项的副本；记的是别的一段时间（换过一次运行，或者占过位），返回 nil 并丢掉旧记录。
// key 要是调用时现取的（keptKeyOf）：拿早先取的来问，会把这期间新建的记录当成旧的丢掉。
func (c *cat) keptFor(name string, key keptKey) map[string]string {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	k := c.kept.byInst[name]
	if k == nil {
		return nil
	}
	if k.key != key {
		delete(c.kept.byInst, name)
		return nil
	}
	out := make(map[string]string, len(k.pairs))
	for key, val := range k.pairs {
		out[key] = val
	}
	return out
}

// whitelistAnswer 名为 name 的服务器下一次对白名单开关的命令回话时关掉的信号。要在发命令以前取：回话可能比发命令的那一步返回得还早。
func (c *cat) whitelistAnswer(name string) <-chan struct{} {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.heard == nil {
		c.kept.heard = map[string]chan struct{}{}
	}
	ch := c.kept.heard[name]
	if ch == nil {
		ch = make(chan struct{})
		c.kept.heard[name] = ch
	}
	return ch
}

// heardWhitelistAnswer 服务器回话了：放行正在等的人。之后再来等的拿到一个新的信号。
func (c *cat) heardWhitelistAnswer(name string) {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if ch := c.kept.heard[name]; ch != nil {
		close(ch)
		delete(c.kept.heard, name)
	}
}

// onServerLine 服务器每输出一行调用一次（在读输出的协程里，要快）：认出服务器对白名单开关的命令回了话，放行等着的操作；
// 认出白名单开关变了，就定一个稍后的时刻去写回；认出启动中发的命令没有执行成，就补发一次。
func (c *cat) onServerLine(name, line string) {
	// 绝大多数行和白名单无关，先用便宜的办法筛掉
	if !strings.Contains(line, "hitelist") && !strings.Contains(line, "白名单") && !strings.Contains(line, "白名單") {
		return
	}
	if whitelistCrashedRe.MatchString(line) {
		if run, ok := c.takeQueuedWhitelist(name); ok {
			go c.resendWhitelist(name, run) // 要排队、写控制台，不在读输出的协程里做
		}
		return
	}
	if whitelistAnswerRe.MatchString(line) {
		c.takeQueuedWhitelist(name) // 执行了，不用再补
		c.heardWhitelistAnswer(name)
	}
	if !whitelistChangedRe.MatchString(line) {
		return
	}
	c.kept.mu.Lock()
	if c.kept.said == nil {
		c.kept.said = map[string]uint64{}
	}
	c.kept.said[name]++
	nth := c.kept.said[name]
	c.kept.mu.Unlock()
	// 这期间它又说了一次的，由那一次去写；已经在下一次启动以前补过的（restorePendingProps），不再写
	time.AfterFunc(propsRestoreDelay, func() { c.restoreIfDue(name, nth) })
}

// restoreIfDue 第 nth 次「白名单开关变了」是最近的一次、又还没有人写回，就写回。
func (c *cat) restoreIfDue(name string, nth uint64) { c.restoreAttempt(name, nth, 1) }

// restoreAttempt 是定时那一条线上的第 attempt 次尝试；attempt 为 0 是起进程以前插进来的那一次（restorePendingProps），
// 它不计次数，没写成也不另外定时再试：原来那条线上的下一次还在。
// 一台服务器同时只做一个：起进程以前的那一次因此会等定时的那一次做完才返回，新进程不会在写回做到一半时起来。
func (c *cat) restoreAttempt(name string, nth uint64, attempt int) {
	c.kept.mu.Lock()
	if c.kept.work == nil {
		c.kept.work = map[string]*sync.Mutex{}
	}
	w := c.kept.work[name]
	if w == nil {
		w = &sync.Mutex{}
		c.kept.work[name] = w
	}
	c.kept.mu.Unlock()
	w.Lock()
	defer w.Unlock()
	if !c.takeRestore(name, nth) {
		return
	}
	err := c.restoreNow(name)
	if err == nil {
		return
	}
	if attempt == 0 {
		log.Printf("server.properties 被服务器改写以后，没能把「%s」这次运行里保存的设置写回去（起进程以前的那一次）：%v", name, err)
		c.untakeRestore(name, nth) // 让回给定时的那条线
		return
	}
	log.Printf("server.properties 被服务器改写以后，没能把「%s」这次运行里保存的设置写回去（第 %d 次）：%v", name, attempt, err)
	if attempt >= propsRestoreTries {
		return // 不再试，也不留着等下一次启动；服务器再说一次时会重新来过
	}
	// 让出来，过一会儿再试。这期间服务器要是先启动了，起进程以前的那一步会补上
	c.untakeRestore(name, nth)
	time.AfterFunc(propsRestoreRetry, func() { c.restoreAttempt(name, nth, attempt+1) })
}

// takeRestore 第 nth 次「白名单开关变了」该不该由调用的人去写回：它是最近的一次，并且还没有人写过。
// 返回 true 的同时记下「已经轮到」，同一次不会写两遍。
func (c *cat) takeRestore(name string, nth uint64) bool {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.said[name] != nth || c.kept.done[name] >= nth {
		return false
	}
	if c.kept.done == nil {
		c.kept.done = map[string]uint64{}
	}
	c.kept.done[name] = nth
	return true
}

// untakeRestore 把 takeRestore 领走的第 nth 次让出来（这一次没写成，还要再试）。
func (c *cat) untakeRestore(name string, nth uint64) {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.done[name] == nth {
		c.kept.done[name] = nth - 1
	}
}

// restorePendingProps 起服务器进程以前调用：服务器说过白名单开关变了、写回的时刻还没到或者刚才没写成正等着再试，这时先补上。
// 新进程一启动就读这份文件。等到定下的时刻再写的话，它读到的是被改回去的值，记录也已经随新的一次运行作废。
func (c *cat) restorePendingProps(name string) {
	c.kept.mu.Lock()
	nth := c.kept.said[name]
	c.kept.mu.Unlock()
	if nth > 0 { // 它一次也没说过，就没有可补的
		c.restoreAttempt(name, nth, 0)
	}
}

// restoreNow 写回名为 name 的服务器记下的项。这是事后补救，没有等着结果的人：出错由调用的人记日志。
// 服务器已经不在（删掉了）不算出错。
func (c *cat) restoreNow(name string) error {
	i, err := c.Mgr.Get(name)
	if err != nil {
		return nil
	}
	return c.restoreKeptProps(context.Background(), i)
}

// restoreKeptProps 把这一次运行里记下的项里、现在文件中不是保存时那个值的，重新写进 server.properties。
// 没有记录，或者文件里的值都对，就不动文件。
//
// 不看进程还在不在：服务器改写完文件随即退出（崩溃，或者用户接着点了停止、重启）时更要写回，
// 否则下次启动读到的就是被改回去的值，保存过的设置再也回不来。记录按运行区分，进程退出以后、
// 下一次启动以前（起进程以前的回调也在这以前），进程的编号还是这一次的，记录仍然有效。
//
// 返回的错误表示这一次没写成、还该再试；正在换地图而放弃的不算（见下）。
func (c *cat) restoreKeptProps(ctx context.Context, i *inst.Instance) error {
	if len(c.keptFor(i.Name, keptKeyOf(i))) == 0 {
		return nil
	}
	// 和别的保存一样登记着。正在换地图、或者这台服务器已经被删掉重建时登记不上，就不写，以后也不补：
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
		// 在文件的锁里取记录，连同它对应的那一段时间：等锁的时候可能又保存过，也可能已经换了一次运行或者占过位
		pairs := c.keptFor(i.Name, keptKeyOf(i))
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
		// 服务器写这份文件不经过 MineDeck 的锁，这一眼和落盘之间仍有一小段空隙（刷盘的几十毫秒）。服务器恰好在这一段
		// 执行下一条让开关变回去的命令时，它那次改写会被这里盖掉，文件里的 white-list 停在前一条的值。
		// 运行中经 MineDeck 拨开关碰不上：玩家页的开关和一键开启都是先在这把文件锁里把 white-list 写成新值、再发命令，
		// 并且等服务器回话以后才发下一条（sendWhitelist），这里要么读到的已经是新值，要么在它写以前就落了盘。
		// 碰得上的是服务器里先后执行、又隔了一个 propsRestoreDelay 以上的两条命令：控制台或游戏里的管理员发的，
		// 服务器迟迟不回话、等到时限以后接着拨的，或者启动中排着的两条在启动完成时被卡开了
		if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, was) {
			continue
		}
		return p.Save(path)
	}
	return errors.New("文件一直在变，三次都没能写进去")
}
