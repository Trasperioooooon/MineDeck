package toolbox

import "minedeck/internal/serverpack"

// 本文件只放给跨包测试（internal/ops/catalog、internal/web）换掉要联网、要读真实磁盘余量的地方用的钩子，以 ForTest 结尾，正式运行不调。

// SetServerPackHooksForTest 换掉整合包转服务端包的下载（不联网）和磁盘余量查询。
func (s *Service) SetServerPackHooksForTest(fetch serverpack.FetchFunc, diskFree func(path string) (int64, error)) {
	s.hooks.fetch = fetch
	s.hooks.diskFree = diskFree
}
