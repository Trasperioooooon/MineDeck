package frpacct

import (
	"context"

	"minedeck/internal/msg"
	"minedeck/internal/tunnel"
)

// hasPlatformTunnel 删除前单独向当前账户查询，不能使用先前的缓存或在途请求。
func (s *Service) hasPlatformTunnel(ctx context.Context, c cred, id int) (bool, error) {
	ts, err := s.tunnels(ctx, c, 0)
	if err != nil {
		return false, err
	}
	for _, t := range ts {
		if n, ok := tunnel.ParseProxyID(t.ProxyID); ok && n == id {
			return true, nil
		}
	}
	return false, nil
}

// removePlatformTunnel 写请求一旦发出就等平台回话。结果不明时平台也可能已经删除，必须作废缓存。
func (s *Service) removePlatformTunnel(ctx context.Context, c cred, id int) error {
	defer s.dropCache(c.provider)
	wctx := context.WithoutCancel(ctx)
	if c.provider == OpenFrp {
		return s.ofRemove(wctx, c, int64(id))
	}
	return s.nfDelete(wctx, c, int64(id))
}

func proxyDeleteError(err error) error {
	if tunnelErrCode(err) == 503 {
		return newErr(503, err.Error(), err)
	}
	return newErr(409, err.Error(), err)
}

// DeleteOnPlatform 只删除本机没有使用的平台隧道。account 非空时须与列出这条隧道时的连接一致。
func (s *Service) DeleteOnPlatform(ctx context.Context, p, proxyID, account string) (DeleteResult, error) {
	if !knownProvider(p) {
		return DeleteResult{}, errUnknownProvider(p)
	}
	id, ok := tunnel.ParseProxyID(proxyID)
	if !ok {
		return DeleteResult{}, messageError(400, msg.New("network.tunnel.invalid", nil, "隧道 ID 须为正整数，不能带正负号"), nil)
	}
	if err := s.localReady(); err != nil {
		return DeleteResult{}, err
	}
	c, done, err := s.beginWrite(p, account)
	if err != nil {
		return DeleteResult{}, err
	}
	defer done()
	if err := s.tun.CheckProxyDelete(p, id); err != nil {
		return DeleteResult{}, proxyDeleteError(err)
	}
	what := &msg.Message{Text: "已取消，什么都没有删"}
	found, err := s.hasPlatformTunnel(ctx, c, id)
	if err != nil {
		return DeleteResult{}, orCanceled(ctx, err, what)
	}
	if found {
		// 查平台期间本机仍可编辑。复查和占用必须由管理器一起完成，避免两步之间新增引用。
		release, err := s.tun.ReserveProxyDelete(p, id)
		if err != nil {
			return DeleteResult{}, proxyDeleteError(err)
		}
		defer release()
	}
	if err := s.settle(c); err != nil {
		return DeleteResult{}, err
	}
	if err := orCanceled(ctx, nil, what); err != nil {
		return DeleteResult{}, err
	}
	if !found {
		return DeleteResult{Platform: "missing"}, nil
	}
	err = s.removePlatformTunnel(ctx, c, id)
	if uncertainErr(err) {
		name := platformName(p)
		if p == OpenFrp {
			name = " " + name + " "
		}
		return DeleteResult{}, newErrHint(504, "没能确认"+name+"上的这条隧道删掉没有（删除的请求发出去了，没有等到确定的回音）：请刷新后查看",
			"平台上那条可能已经删了；刷新后仍在列表中的，再删除一次", err)
	}
	if err != nil {
		return DeleteResult{}, err
	}
	return DeleteResult{Platform: "deleted"}, nil
}
