package catalog

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minedeck/internal/modpack"
	"minedeck/internal/ops"
	"minedeck/internal/serverpack"
)

// 端口核验读一份配置文件的上限，和产品代码里的 guardCfgLimit 同值。用例里另写一份：改上限时这里要跟着看一遍。
const portConfigLimit = 1 << 20

// portConfigTails 三份配置各自写端口的那一段，%d 处填端口。
var portConfigTails = map[string]string{
	"server.properties": "server-port=%d\n",
	"velocity.toml":     "bind = \":%d\"\n",
	"config.yml":        "listeners:\n- host: ':%d'\n",
}

// paddedPortConfig 返回一份正好 size 字节的配置：前面用注释行垫，端口写在最后。
func paddedPortConfig(t *testing.T, name string, size, port int) []byte {
	t.Helper()
	tail := fmt.Sprintf(portConfigTails[name], port)
	pad := size - len(tail)
	if pad < 0 {
		t.Fatalf("%s：%d 字节放不下端口那一段", name, size)
	}
	const line = "# 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abc\n"
	var b bytes.Buffer
	for pad >= len(line) {
		b.WriteString(line)
		pad -= len(line)
	}
	switch {
	case pad == 1:
		b.WriteString("\n")
	case pad > 1:
		b.WriteString("#" + strings.Repeat("x", pad-2) + "\n")
	}
	b.WriteString(tail)
	if b.Len() != size {
		t.Fatalf("%s：垫出来 %d 字节，应为 %d", name, b.Len(), size)
	}
	return b.Bytes()
}

// freeLoopbackPort 取一个当前没有监听的端口：核验会拒绝主机上已有服务占着的端口，写死一个数字在别人的机器上可能撞上。
func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

// checkWithFreePort 用一个空闲端口跑 check。取到端口和用它之间隔着一小段时间，别的进程正好占上时换一个重来，
// 免得用例在并行跑着别的包的机器上偶发失败。
func checkWithFreePort(t *testing.T, check func(port int) error) error {
	t.Helper()
	var err error
	for range 5 {
		err = check(freeLoopbackPort(t))
		if err == nil || !strings.Contains(err.Error(), "已被主机上的其他服务占用") {
			return err
		}
	}
	return err
}

// portConfigSource 把一份配置放到接管目录、交接包或整合包里，返回对它做端口核验的函数。
type portConfigSource struct {
	name  string
	check func(t *testing.T, caller ops.Caller, cfgName string, cfg []byte, extra map[string][]byte, reqPort int) error
}

func portConfigSources() []portConfigSource {
	return []portConfigSource{
		{"接管目录", func(t *testing.T, caller ops.Caller, cfgName string, cfg []byte, extra map[string][]byte, _ int) error {
			dir := t.TempDir()
			files := map[string][]byte{cfgName: cfg}
			for k, v := range extra {
				files[k] = v
			}
			for rel, data := range files {
				p := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return checkServerDirPortsNonLocal(&cat{}, caller, dir, true)
		}},
		{"交接包", func(t *testing.T, caller ops.Caller, cfgName string, cfg []byte, extra map[string][]byte, reqPort int) error {
			files := map[string][]byte{"instance/" + cfgName: cfg}
			for k, v := range extra {
				files["instance/"+k] = v
			}
			return checkTransferPackPortsNonLocal(&cat{}, caller, makeStage3Zip(t, t.TempDir(), files), nil, reqPort)
		}},
		{"整合包", func(t *testing.T, caller ops.Caller, cfgName string, cfg []byte, extra map[string][]byte, reqPort int) error {
			// server.properties 放在整合包的覆盖目录里，两份代理端配置放在现成服务端包的根层：两种包各走一遍
			files := map[string][]byte{}
			prefix := ""
			if cfgName == "server.properties" {
				files["modrinth.index.json"] = []byte(`{"formatVersion":1,"dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},"files":[]}`)
				prefix = "overrides/"
			} else {
				files["variables.txt"] = serverpack.RenderVariables("forge", "1.20.1", "47.4.29", "")
				files["mods/a.jar"] = []byte("jar")
			}
			files[prefix+cfgName] = cfg
			for k, v := range extra {
				files[prefix+k] = v
			}
			p, err := modpack.Parse(makeStage3Zip(t, t.TempDir(), files))
			if err != nil || (p.Format == modpack.FormatServer) == (prefix != "") {
				t.Fatalf("整合包识别错误：%+v %v", p, err)
			}
			return checkModpackPortsNonLocal(&cat{}, caller, p, reqPort)
		}},
	}
}

func wantPortConfigRejected(t *testing.T, err error, reason string) {
	t.Helper()
	if ops.CodeOf(err) != 403 || err == nil || !strings.Contains(err.Error(), reason) {
		t.Errorf("应以 403 拒绝并说明「%s」，实际为 %v", reason, err)
	}
}

// 配置文件超过上限时拒绝，不能跳过或只看前一段：受限端口写在上限之后，文件照样会落盘生效。
func TestPortConfigOverLimitRejected(t *testing.T) {
	forceLinuxPlatform(t)
	caller := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	for _, src := range portConfigSources() {
		for cfgName := range portConfigTails {
			t.Run(src.name+"/"+cfgName, func(t *testing.T) {
				// 前 1 MiB 全是注释，受限端口整段落在上限之后。请求里的端口填 0（沿用包内的端口），拒绝只能来自这份配置
				cfg := paddedPortConfig(t, cfgName, portConfigLimit+len(fmt.Sprintf(portConfigTails[cfgName], 80)), 80)
				wantPortConfigRejected(t, src.check(t, caller, cfgName, cfg, nil, 0), cfgName+" 超过 1 MiB")
				// 本机调用不受这条限制
				if err := src.check(t, ops.Caller{Local: true}, cfgName, cfg, nil, 0); err != nil {
					t.Errorf("本机调用不应被拦：%v", err)
				}
			})
		}
	}
}

// 上限的边界：正好 1 MiB 的照常核验，多一个字节就拒绝。
func TestPortConfigLimitBoundary(t *testing.T) {
	forceLinuxPlatform(t)
	caller := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	for _, src := range portConfigSources() {
		for cfgName := range portConfigTails {
			t.Run(src.name+"/"+cfgName, func(t *testing.T) {
				if err := checkWithFreePort(t, func(port int) error {
					return src.check(t, caller, cfgName, paddedPortConfig(t, cfgName, portConfigLimit, port), nil, port)
				}); err != nil {
					t.Errorf("正好 1 MiB、端口合规的配置应通过：%v", err)
				}
				// 正好 1 MiB 时写在最后的受限端口读得到，按端口的规则拒绝。请求里的端口填 0（沿用包内的端口）：
				// 交接包在请求另给了端口时会改写 server-port，包内的那一项本来就不核对
				err := src.check(t, caller, cfgName, paddedPortConfig(t, cfgName, portConfigLimit, 80), nil, 0)
				wantPortConfigRejected(t, err, "端口设为 80")
				wantPortConfigRejected(t, src.check(t, caller, cfgName, paddedPortConfig(t, cfgName, portConfigLimit+1, 25565), nil, 0), cfgName+" 超过 1 MiB")
			})
		}
	}
}

// 只有核验要看的那三份配置受上限约束：别的大文件、不在根层的同名文件不受影响，没有代理端配置也照常通过。
func TestPortConfigLimitLeavesOtherFilesAlone(t *testing.T) {
	forceLinuxPlatform(t)
	caller := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}
	big := bytes.Repeat([]byte("x"), 2*portConfigLimit)
	extra := map[string][]byte{
		"world/level.dat":          big,
		"config/config.yml":        paddedPortConfig(t, "config.yml", 2*portConfigLimit, 80),
		"config/server.properties": paddedPortConfig(t, "server.properties", 2*portConfigLimit, 80),
	}
	for _, src := range portConfigSources() {
		t.Run(src.name, func(t *testing.T) {
			if err := checkWithFreePort(t, func(port int) error {
				cfg := []byte(fmt.Sprintf(portConfigTails["server.properties"], port))
				return src.check(t, caller, "server.properties", cfg, extra, port)
			}); err != nil {
				t.Errorf("只有 server.properties、别处有大文件时应通过：%v", err)
			}
		})
	}
	if err := checkServerDirPortsNonLocal(&cat{}, caller, t.TempDir(), true); err != nil {
		t.Errorf("空文件夹应通过：%v", err)
	}
}

// 读不出来的配置同样拒绝：压缩包里用了不认识的压缩方式、接管目录里同名的是个文件夹。
func TestPortConfigUnreadableRejected(t *testing.T) {
	forceLinuxPlatform(t)
	caller := ops.Caller{Source: ops.SrcLAN, RemoteAdmin: true}

	// rawZip 写一个压缩包，其中 badName 这一条的压缩方式是标准库不认识的。
	rawZip := func(t *testing.T, badName string, others map[string][]byte) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "pack.zip")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		for name, data := range others {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		body := []byte("server-port=80\n")
		w, err := zw.CreateRaw(&zip.FileHeader{Name: badName, Method: 99, CompressedSize64: uint64(len(body)), UncompressedSize64: uint64(len(body))})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("交接包", func(t *testing.T) {
		err := checkTransferPackPortsNonLocal(&cat{}, caller, rawZip(t, "instance/server.properties", nil), nil, 0)
		wantPortConfigRejected(t, err, "server.properties 读取失败")
	})
	t.Run("整合包", func(t *testing.T) {
		p, err := modpack.Parse(rawZip(t, "overrides/server.properties", map[string][]byte{
			"modrinth.index.json": []byte(`{"formatVersion":1,"dependencies":{"minecraft":"1.20.1","forge":"47.4.29"},"files":[]}`),
		}))
		if err != nil {
			t.Fatalf("整合包识别错误：%v", err)
		}
		wantPortConfigRejected(t, checkModpackPortsNonLocal(&cat{}, caller, p, 0), "server.properties 读取失败")
	})
	t.Run("接管目录", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "server.properties"), 0o755); err != nil {
			t.Fatal(err)
		}
		wantPortConfigRejected(t, checkServerDirPortsNonLocal(&cat{}, caller, dir, true), "server.properties 读取失败")
	})
	t.Run("压缩包打不开", func(t *testing.T) {
		bad := filepath.Join(t.TempDir(), "pack.zip")
		if err := os.WriteFile(bad, []byte("not a zip"), 0o644); err != nil {
			t.Fatal(err)
		}
		wantPortConfigRejected(t, checkTransferPackPortsNonLocal(&cat{}, caller, bad, nil, 0), "交接包读取失败")
		wantPortConfigRejected(t, checkModpackPortsNonLocal(&cat{}, caller, &modpack.Pack{ZipPath: bad, Format: modpack.FormatServer}, 0), "压缩包读取失败")
	})
}
