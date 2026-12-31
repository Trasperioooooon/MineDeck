package catalog

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"minedeck/internal/inst"
	"minedeck/internal/msg"
	"minedeck/internal/ops"
	"minedeck/internal/serverprops"
)

// 白名单开关有两处：server.properties 的 white-list 由服务器启动时读取，已经启动的服务器收到 whitelist on / off 才改变。
// 两处由一次操作改完。原来由界面先后发两个请求，中间登录失效、断网或命令失败时，文件改了而服务器没有收到命令。

type whitelistArgs struct {
	Inst string `json:"inst"`
	On   bool   `json:"on"`
}

// whitelistResult instance.whitelist.set 的结果。
type whitelistResult struct {
	On bool `json:"on"` // 写进 server.properties 的值
	// Sent 命令是否已写进服务器进程的控制台。没有进程时为 false，文件已经写好，下次启动按它生效。
	// 写进控制台不等于已经执行：运行中的服务器等过它回话，没等到也照常返回；启动中的在启动完成时执行，正在停止的可能不再执行。
	Sent bool `json:"sent"`
}

// lockWhitelist 这台服务器的白名单开关同时只让一个操作改。写文件和发命令是两步，不排队时两个操作可能交错：
// 甲写开、乙写关、乙发 off、甲发 on，结果文件是关、服务器是开。
// 改 white-list 的三处都先拿它：这里的开关、「游戏内 AI」页的一键开启、instance.props.set 带着这一项时。
func (c *cat) lockWhitelist(ctx context.Context, i *inst.Instance) (func(), error) {
	return inst.LockKeyContext(ctx, "whitelist|"+i.Name)
}

// isNotRunning 发命令时没有服务器进程。
func isNotRunning(err error) bool {
	m := msg.FromError(err)
	return m != nil && m.ID == "start.notRunning"
}

// whitelistCommands 把开关改成 on 要往控制台写的命令。
// 开启以前先让服务器重读名单：启动中加减名单只改名单文件（inst.PlayerAction 只在运行中发命令），
// 服务器内存里的名单可能还是旧的，直接打开会按旧名单放行和拦人。不看这时是不是启动中：
// 按状态决定的话，请求跨过启动完成的那一刻、或者启动中改了名单到运行以后才打开，都会漏掉。
func whitelistCommands(on bool) []string {
	if on {
		return []string{"whitelist reload", "whitelist on"}
	}
	return []string{"whitelist off"}
}

// whitelistAnswerWait 命令写进控制台以后，最多等服务器这么久回话（见 sendWhitelist）。是变量：测试里改。
var whitelistAnswerWait = 2 * time.Second

// sendWhitelist 把开关改成 on 的命令写进服务器进程的控制台。服务器在运行中的，等它回话以后才返回，最多等 whitelistAnswerWait。
//
// 等它回话，是为了不让经 MineDeck 发的两条白名单命令同时排在服务器里。调用的人都是先在 server.properties 的路径锁里
// 把 white-list 写成新值、再到这里发命令，并且一直拿着白名单的锁。等到回话再放开的话，下一条命令发出以前文件里已经是它的新值：
// 服务器为上一条改写以后的写回（props_keep.go），要么在那次写文件以前做完，要么读到的就是新值，盖掉服务器随后的改写也不会把
// white-list 改错。不等的话，两条命令可以都先于服务器执行第一条到达；服务器在两条之间卡得比 propsRestoreDelay 久时，
// 为第一条做的写回可能撞上它为第二条的改写，把刚写好的 white-list 盖成前一条的值，文件从此与运行中的服务器相反。
//
// 启动中不等：命令留到启动完成时执行，可能是几分钟以后；那时排着的几条在同一刻挨着执行。正在停止的也不等，它可能不再回话。
// 没等到（服务器卡住，或者插件改了这条命令的输出）照常返回：命令已经写进去了。回话只当作「可以不等了」的信号，
// 聊天里出现同样的句子只会让这里少等一会儿。等到的也可能是更早排着的一条命令的回话（启动中发的，或者上一次没等到的）：
// 那时这一条还排在它后面，两条要到服务器挨着执行时才分先后。
func (c *cat) sendWhitelist(i *inst.Instance, on bool) error {
	answered := c.whitelistAnswer(i.Name) // 发以前先取，见 whitelistAnswer
	if i.Status() == "starting" {
		c.noteQueuedWhitelist(i.Name, i.RunID())
	}
	for _, cmd := range whitelistCommands(on) {
		if err := c.Mgr.Command(i.Name, cmd); err != nil {
			return err
		}
	}
	if i.Status() != "running" {
		return nil
	}
	wait := time.NewTimer(whitelistAnswerWait)
	defer wait.Stop()
	select {
	case <-answered:
	case <-wait.C:
	}
	return nil
}

// noteQueuedWhitelist 记下：名为 name 的服务器在 run 这一次启动中收到了开关的命令。要在发命令以前记。
func (c *cat) noteQueuedWhitelist(name string, run uint64) {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	if c.kept.queued == nil {
		c.kept.queued = map[string]uint64{}
	}
	c.kept.queued[name] = run
}

// takeQueuedWhitelist 取走上面记下的那一次；没有记过、或者已经取走过，ok 为 false。
func (c *cat) takeQueuedWhitelist(name string) (run uint64, ok bool) {
	c.kept.mu.Lock()
	defer c.kept.mu.Unlock()
	run, ok = c.kept.queued[name]
	delete(c.kept.queued, name)
	return run, ok
}

// resendWhitelist 启动中发的开关命令没有执行成，照文件里现在的值补发一次。
//
// Paper 和 Folia 有些版本（实测 1.21.11、26.1.2、26.3 如此，1.21.4、1.21.10、26.4.1 不会）在世界加载以前收到的控制台命令，等启动完成执行时一律抛空指针异常：
// 「Command exception: /whitelist on」。这时文件已经是新值，服务器却还按启动时读到的运行。启动完成以后再发的不受影响。
//
// 每次启动只补一次：几条排着的命令各报一次异常，补的是最后的结果，只认第一次；补发的在运行中，不会再记下来。
// 和别的开关操作排队，拿到锁以后重新读文件：这期间又拨过的，按新的值发。
func (c *cat) resendWhitelist(name string, run uint64) {
	i, err := c.Mgr.Get(name)
	if err != nil {
		return
	}
	unlock, err := c.lockWhitelist(context.Background(), i)
	if err != nil {
		return
	}
	defer unlock()
	value, set := serverprops.JavaPropsOf(i.PropsPath())["white-list"]
	if !set || i.RunID() != run || i.Status() != "running" {
		return
	}
	if err := c.sendWhitelist(i, value == "true"); err != nil {
		log.Printf("「%s」启动中收到的白名单开关没有执行成，补发也失败：%v", name, err)
	}
}

// errKeepProps 交给 inst.UpdatePropsContext 的回调用：这次不改，文件也不必重新存一遍。
var errKeepProps = errors.New("server.properties 不用改")

// setWhitelist 把白名单开关改成 on：先写 server.properties，再把命令写进服务器进程的控制台。
//
// 先写文件再发命令：写完以后才启动的进程读到的是新值；这时已经存在的进程，无论读没读过配置，都会收到命令。
// 启动中的进程也发：服务器把启动期间收到的控制台命令留到启动完成时执行。
//
// 成功表示文件已经写好，并且没有进程，或者命令已经写进它的控制台；服务器在运行中的，还等过它回话（见 sendWhitelist）。
// 进程在而命令没有写进去时，服务器仍按原来的开关运行，这里把文件改回原值再报错：界面按文件显示，不改回就显示成已经切换。
func (c *cat) setWhitelist(ctx context.Context, caller ops.Caller, i *inst.Instance, on bool) (whitelistResult, error) {
	// 等锁时请求断开就放弃，这时什么都还没改
	unlock, err := c.lockWhitelist(ctx, i)
	if err != nil {
		return whitelistResult{}, err
	}
	defer unlock()
	// 拿到锁以后做到底，不随请求断开而停：写了文件、还没发命令就停下，正是要避免的结果
	ctx = context.WithoutCancel(ctx)
	// 从写文件到可能的改回一直登记着，换地图不能在中间占位
	release, err := c.Mgr.UseWorldMessage(i, msg.New("start.saving", nil, "保存设置"))
	if err != nil {
		return whitelistResult{}, err
	}
	defer release()

	var old string
	var had bool
	write := []serverprops.KV{{Key: "white-list", Value: onOffProp(on)}}
	if err := c.setProps(ctx, caller, i, write, func(p *serverprops.Props) { old, had = p.Get("white-list") }); err != nil {
		return whitelistResult{}, err
	}
	res := whitelistResult{On: on}
	sendErr := c.sendWhitelist(i, on)
	if sendErr == nil {
		res.Sent = true
		return res, nil
	}
	if isNotRunning(sendErr) {
		return res, nil
	}
	restore := inst.UpdatePropsContext(ctx, i.PropsPath(), func(p *serverprops.Props) error {
		// 这一项已经不是这次写的值：有人直接改过文件，那是更新的决定，不去盖它。
		//（经 MineDeck 改这一项的都排在同一把锁后面，走不到这里。）
		if cur, ok := p.Get("white-list"); !ok || cur != onOffProp(on) {
			return errKeepProps
		}
		if had {
			p.Set("white-list", old)
		} else {
			p.Delete("white-list")
		}
		return nil
	})
	if errors.Is(restore, errKeepProps) {
		restore = nil
	}
	if restore != nil {
		// 两处都失败：文件里已经是新值。两条原因一并交回，调用方重新读取后按文件显示
		return whitelistResult{}, errors.Join(sendErr, restore)
	}
	return whitelistResult{}, sendErr
}

func (c *cat) whitelistOps() {
	c.reg.Register(&ops.Op{
		Name: "instance.whitelist.set", Title: "切换白名单开关", Level: ops.Write,
		Desc: "开启或关闭实例的白名单。一次完成两处：写 server.properties 的 white-list，并向服务器进程的控制台发 whitelist on 或 whitelist off。" +
			"结果里 on 是写进文件的值；sent 为 true 表示命令已发给服务器进程（开启时先发一条 whitelist reload；运行中的实例等它回话再返回，最多 2 秒；启动中的实例在启动完成时执行），为 false 表示实例没有运行，下次启动生效。" +
			"实例在运行而命令没有发出时，文件改回原值并报错。",
		Params: withInst(map[string]*ops.Schema{"on": ops.Boolean("true 开启，false 关闭")}, "on"),
		Preview: func(_ context.Context, caller ops.Caller, a ops.Args) (*ops.Plan, error) {
			p, err := bind[whitelistArgs](a)
			if err != nil {
				return nil, err
			}
			i, pre, err := c.statusPre(p.Inst)
			if err != nil {
				return nil, err
			}
			write := []serverprops.KV{{Key: "white-list", Value: onOffProp(p.On)}}
			if err := checkPropsUpdateGuard(c, caller, i, write); err != nil {
				return nil, err
			}
			props, err := serverprops.LoadProps(i.PropsPath())
			if err != nil {
				return nil, ops.Wrap(500, err)
			}
			summary := "关闭「%s」的白名单"
			if p.On {
				summary = "开启「%s」的白名单"
			}
			old, ok := props.Get("white-list")
			// 预览以后开关被别处改过的，旧提案作废：卡片上写的改前改后已经不对了
			pre["white-list"] = old
			plan := &ops.Plan{Summary: fmt.Sprintf(summary, p.Inst), Pre: pre}
			if !ok || old != onOffProp(p.On) {
				plan.Changes = []ops.Change{{What: "white-list", Before: old, After: onOffProp(p.On)}}
			}
			return plan, nil
		},
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[whitelistArgs](a)
			if err != nil {
				return nil, err
			}
			i, err := c.get(p.Inst)
			if err != nil {
				return nil, err
			}
			res, err := c.setWhitelist(ctx, caller, i, p.On)
			if err != nil {
				return nil, err
			}
			return res, nil
		},
	})
}

// onOffProp server.properties 里布尔项的写法。
func onOffProp(on bool) string {
	if on {
		return "true"
	}
	return "false"
}
