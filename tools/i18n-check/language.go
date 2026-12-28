package main

import (
	"fmt"
	"strings"
	"unicode"
)

// 覆盖首期原文及常见界面词中的简体专用字。日语也使用的「国」「体」「当」等不能按汉字一律判错。
const simplifiedOnly = "专业东丝丢严临为举么义乐乡书买产仅仓们优传伪侧偿储兰关净击则刚创删别办务动势协单卖历压发变启员围图圆场块坛墙处" +
	"备复够头夹实审宽对导尔尝层屉带帧帮库应废开张弹强归录彻忆态总悬戏战户执扩扫抢护报拟拥拦择挡损换摄攒时显晓晕暂术" +
	"杀杂权标栈栏样档桥检樱欢气汉测浏渐溃滚满滤烁热爱环现电监盘码础种积稳竖竞筛签简类紧纠红约级纯纵纸纹线练组细终绍" +
	"经绑结绕绘给络绝统继绪续维绿缀缓编缝缩网联肤胁脑节获营蓝补见观规视览觉计订认讨让议讯记讲许论设访证评识诊词译试" +
	"话询该详语误说请诺读课谁调谢谱负贡责败账贴费资赋赏赔赖赞车轨转轮软轴载较辅辑输边过还这进远违连选递逻遗邻释钉钟" +
	"钥钮铺链销锁错键镜长门闪闭问间阅阈队阴阶际陆陈险隐难韩页顶项顺须顾顿预频颗题颜额风飘飞饰饱馈马驱驻验骑骤鱼鸟齐" +
	"齿龙"

// 文件名禁用字符是需要逐字保留的数据，其中的标点不按自然语言排版。
const forbiddenChars = `\ / : * ? " < > |`

func checkLanguage(key, lang, text string) error {
	if key == "create.path.forbidden" {
		if strings.Count(text, forbiddenChars) != 1 {
			return fmt.Errorf("须原样列出文件名禁用字符 %s", forbiddenChars)
		}
		text = strings.Replace(text, forbiddenChars, "", 1)
	}
	for _, r := range text {
		if lang == "ja" {
			if strings.ContainsRune(simplifiedOnly, r) {
				return fmt.Errorf("疑似简体专用字 %q", r)
			}
		} else if unicode.Is(unicode.Han, r) {
			return fmt.Errorf("残留汉字 %q", r)
		} else if strings.ContainsRune("。；，？！：", r) {
			return fmt.Errorf("残留中文标点 %q", r)
		}
	}
	if lang != "de" && lang != "fr" {
		return nil
	}
	return checkTypography(lang, []rune(text))
}

func quoteSpace(c rune) bool { return c == ' ' || c == '\u00a0' || c == '\u202f' }

func checkTypography(lang string, chars []rune) error {
	open, close := '„', '“'
	if lang == "fr" {
		open, close = '«', '»'
	}
	start := -1
	for i, c := range chars {
		switch c {
		case open:
			if start >= 0 {
				return fmt.Errorf("引号重复打开")
			}
			start = i
		case close:
			if start < 0 || strings.TrimSpace(string(chars[start+1:i])) == "" {
				return fmt.Errorf("引号不配对或内容为空")
			}
			if lang == "fr" && (!quoteSpace(chars[start+1]) || !quoteSpace(chars[i-1])) {
				return fmt.Errorf("法文引号内侧缺少空格")
			}
			start = -1
		default:
			if strings.ContainsRune("\"„“”«»「」『』", c) {
				return fmt.Errorf("请使用 %c…%c 引号", open, close)
			}
		}
		if lang == "fr" && strings.ContainsRune(":;?!", c) && !literalPunctuation(chars, i) {
			if i == 0 || chars[i-1] != '\u202f' {
				return fmt.Errorf("%q 前缺少窄不换行空格 U+202F", c)
			}
		}
	}
	if start >= 0 {
		return fmt.Errorf("引号未闭合")
	}
	return nil
}

// 协议、地址、端口和时长中的冒号属于需原样保留的数据。
func literalPunctuation(chars []rune, i int) bool {
	if chars[i] != ':' || i == 0 || i+1 >= len(chars) {
		return false
	}
	prev, next := chars[i-1], chars[i+1]
	if next == '/' || next == '\\' {
		return true
	}
	return (unicode.IsDigit(prev) || prev == '}' || prev == ']') && (unicode.IsDigit(next) || next == '{' || next == ':')
}
