package main

import (
	"testing"
)

func TestClassifyMainFrameNavigation(t *testing.T) {
	const base = "http://127.0.0.1:27333/?token=secret-token"
	for _, allow := range []string{
		"http://127.0.0.1:27333/",
		"http://127.0.0.1:27333/?token=secret-token#/settings",
		"http://127.0.0.1:27333/api/toolbox/skin-pack/download?id=1",
		"HTTP://127.0.0.1:27333/index.html",
		"http://127.0.0.1:027333/",
		// 同源判断只看协议、主机、端口：路径、查询、# 后面写成什么样都还是 MineDeck 自己的页面。
		// 下面这些是页面里 location.href = '/next?p=C:\x' 之类补全成绝对地址后、WebView2 原样交来的样子，
		// url.Parse 整串解析会拒收（反斜杠、零散的 %），以前因此被当成外部链接交给了默认浏览器（A89）。
		`http://127.0.0.1:27333/next?p=C:\x`,
		"http://127.0.0.1:27333/next/50%off",
		"http://127.0.0.1:27333/?token=secret-token#50%off",
		`http://127.0.0.1:27333/?token=secret-token#C:\x`,
		"http://127.0.0.1:27333/?q=<x>",
		"http://127.0.0.1:27333/?q=%3Cx%3E",
		`http://127.0.0.1:27333/a b"c`,
		"http://127.0.0.1:27333?x=1",
		"http://127.0.0.1:27333#top",
		// authority 在「\」处截断，和浏览器对 http/https 的读法一样（「\」当「/」）：这是本机地址加路径 /@evil.com/。
		`http://127.0.0.1:27333\@evil.com/`,
	} {
		if got := classifyMainFrameNavigation(allow, base); got != navAllow {
			t.Errorf("%q 应当同源放行，实际 %v", allow, got)
		}
	}

	for _, ext := range []string{
		"https://aka.ms/MinecraftEULA",
		"https://www.openfrp.net/",
		"https://user:pass@example.com/",
		"http://example.com/",
		"http://127.0.0.1:28080/",
		"http://localhost:27333/",
		"https://127.0.0.1:27333/",
		"https://example.com/50%off",
		"http://[::1]:27333/",
		// 长得像 MineDeck 的地址、其实是别的主机：照旧当外部地址
		"http://127.0.0.1:27333@evil.com/",
		"http://evil.com/?http://127.0.0.1:27333/",
	} {
		if got := classifyMainFrameNavigation(ext, base); got != navOpenExternal {
			t.Errorf("%q 应当拦截并交外部浏览器，实际 %v", ext, got)
		}
	}

	for _, cancel := range []string{
		"",
		"about:blank",
		"file:///C:/Windows/System32/calc.exe",
		"javascript:alert(1)",
		"javascript://127.0.0.1:27333/%0aalert(1)",
		"ms-settings:privacy",
		"data:text/html,<script>alert(1)</script>",
		"blob:http://127.0.0.1:27333/1234",
		"ftp://example.com/",
		"http://evil@127.0.0.1:27333/",
		`http://evil@127.0.0.1:27333/p\x`,
		"https://example.com/a b",
		`https://example.com/"x`,
		"https://example.com/\u202e",
		// 取不出「协议://主机:端口」的：不知道是不是自己，取消、不外交
		"http:127.0.0.1:27333/",
		"http:///127.0.0.1:27333/",
		"http://127.0.0.1:27333.evil.com/",
		"http://127.0.0.1:27333:1/",
		"http://[::1/",
		"http://%zz/",
		"http://exa mple.com/",
		"1http://127.0.0.1:27333/",
		`http://evil.com\@127.0.0.1:27333/`,
	} {
		if got := classifyMainFrameNavigation(cancel, base); got != navCancel {
			t.Errorf("%q 应当直接拦截且不外跳，实际 %v", cancel, got)
		}
	}
}
