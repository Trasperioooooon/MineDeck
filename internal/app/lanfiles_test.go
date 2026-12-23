package app

import "testing"

// 局域网设备的文件权限两个开关（方案 docs/计划/2026-12-16-文件管理.md 第三节，第八节第 2、3 条）：默认都关；
// 打开「上传、修改和删除」时「浏览和下载」一起打开，关掉「浏览和下载」时「上传、修改和删除」一起关掉；只改传了的那个；
// 存进 config.json，重启以后还在；配置文件里只开了写（手改出来的）按两个都开算。
func TestLANFilesSwitches(t *testing.T) {
	tempBase(t)
	yes, no := true, false
	if r, w := LANFiles(); r || w {
		t.Fatalf("默认两个都关：%v %v", r, w)
	}
	step := func(what string, read, write *bool, wantR, wantW bool) {
		t.Helper()
		r, w, err := SetLANFiles(read, write)
		if err != nil {
			t.Fatal(err)
		}
		if r != wantR || w != wantW {
			t.Fatalf("%s：应当是 读=%v 写=%v，实际 %v %v", what, wantR, wantW, r, w)
		}
		if gr, gw := LANFiles(); gr != wantR || gw != wantW {
			t.Fatalf("%s：LANFiles 应当马上是 %v %v，实际 %v %v", what, wantR, wantW, gr, gw)
		}
	}
	step("只开读", &yes, nil, true, false)
	step("什么都不传不改", nil, nil, true, false)
	step("开写", nil, &yes, true, true)
	step("关写，读留着", nil, &no, true, false)
	step("关读", &no, nil, false, false)
	step("从全关直接开写", nil, &yes, true, true)
	step("关读时写一起关", &no, nil, false, false)
	step("同时传读开、写开", &yes, &yes, true, true)
	step("矛盾：读关、写开，以关为准", &no, &yes, false, false)
	step("同时传读开、写关", &yes, &no, true, false)

	step("再开写", nil, &yes, true, true)
	restart()
	if r, w := LANFiles(); !r || !w {
		t.Fatalf("重启以后应当还开着：%v %v", r, w)
	}

	// 手改配置文件只开了写：按两个都开算
	if _, err := UpdateConfig(func(c *Config) error { c.LANFilesRead, c.LANFilesWrite = false, true; return nil }); err != nil {
		t.Fatal(err)
	}
	if r, w := LANFiles(); !r || !w {
		t.Fatalf("只开了写也按能读算：%v %v", r, w)
	}
}
