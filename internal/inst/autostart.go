package inst

// 随 MineDeck 启动（#47，作者 2026-12-09 定）：服务器策略里开了 AutoStart 的，MineDeck 每次启动都依次开一遍。
// 这个文件里是「两台开着这一项、端口又相同」的判断；执行见 AutoStartAll（同一文件后半）。

// autoStartClash 别的服务器里也开着「随 MineDeck 启动」、联机端口又和 i 相同的那一台（名字和端口）；没有时 other 为空。
// 端口认不出来的（代理端还没生成配置）不算。调用时不能拿着任何一台服务器的 procMu（要取别的服务器的策略）。
func (m *Manager) autoStartClash(i *Instance) (other string, port int) {
	port = i.ConnectPort()
	if port <= 0 {
		return "", 0
	}
	for _, o := range m.List() {
		if o == i || !o.PoliciesSnapshot().AutoStart {
			continue
		}
		if o.ConnectPort() == port {
			return o.Name, port
		}
	}
	return "", 0
}
