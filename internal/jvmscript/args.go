package jvmscript

import (
	"bytes"
	"path"
	"strings"
)

// UserJVMArgsFile Forge / NeoForge 的启动脚本用 @user_jvm_args.txt 读的参数文件，里面的也算脚本里的 JVM 参数。
const UserJVMArgsFile = "user_jvm_args.txt"

// ExpandUserArgs 把参数里的 @user_jvm_args.txt 换成那份参数文件（userArgs，从压缩包里读的那份）里的 JVM 参数。
// 包里没有这份文件时换成空的（安装器在文件夹里另写的那份不算：那是 MineDeck 刚装核心时生成的，不是包作者的参数）。
// 参数文件只解析一次，引用几遍都用这一份；展开出来的加起来超过 MaxScriptExpand 回 ErrScriptTooLong（同脚本里的变量，A43）：
// 引用上一万遍、参数文件写满，几 KB 的压缩包就能展开出几十 GB。
func ExpandUserArgs(toks []string, userArgs []byte) ([]string, error) {
	var opts, user []string
	parsed, userLen, spent := false, 0, 0
	for _, o := range toks {
		if !isUserJVMArgsRef(o) {
			opts = append(opts, o)
			spent += len(o)
			continue
		}
		if !parsed {
			user, parsed = UserOptions(userArgs), true
			for _, a := range user {
				userLen += len(a)
			}
		}
		if spent += userLen; spent > MaxScriptExpand {
			return nil, ErrScriptTooLong
		}
		opts = append(opts, user...)
	}
	return opts, nil
}

// UserOptions user_jvm_args.txt（Java 参数文件的写法：一行可以写几个，# 起是注释）里的 JVM 参数。
func UserOptions(b []byte) []string {
	var args []string
	for _, line := range strings.Split(string(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))), "\n") {
		args = append(args, Tokens(line)...)
	}
	return jvmOptions(args)
}

func isUserJVMArgsRef(tok string) bool {
	rest, ok := strings.CutPrefix(tok, "@")
	return ok && strings.EqualFold(path.Base(strings.ReplaceAll(rest, `\`, "/")), UserJVMArgsFile)
}

// Tokens 按 Java 参数文件的写法拆一行：空白分隔；引号（单、双）里的空白不拆，引号本身去掉；
// 一个参数开头的 # 起到行尾是注释（参数中间的 # 不算）。
func Tokens(line string) []string {
	var out []string
	var cur strings.Builder
	inTok := false
	var quote rune
	flush := func() {
		if inTok {
			out = append(out, cur.String())
			cur.Reset()
			inTok = false
		}
	}
	rs := []rune(strings.TrimRight(line, "\r"))
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == '\\' && i+1 < len(rs) && (rs[i+1] == quote || rs[i+1] == '\\') {
				i++
				cur.WriteRune(rs[i])
			} else if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, inTok = r, true
		case r == ' ' || r == '\t':
			flush()
		case r == '#' && !inTok:
			return out
		default:
			inTok = true
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

// jvmPairOptions 后面跟着一个值的 Java 选项（`--add-opens 模块/包=目标`、`-cp 路径`）：选项和值算一项，列进「没带」；
// 不能把值当成主类，截掉后面的 JVM 参数。
var jvmPairOptions = map[string]bool{
	"-cp": true, "-classpath": true, "--class-path": true, "-p": true, "--module-path": true, "--upgrade-module-path": true,
	"--add-opens": true, "--add-exports": true, "--add-reads": true, "--add-modules": true, "--patch-module": true, "--limit-modules": true,
}

// JoinPairs 把后面跟着一个值的选项（jvmPairOptions）和它的值并成一项，别的原样。启动脚本、user_jvm_args.txt
// （经 jvmOptions）和 variables.txt 的 JAVA_ARGS 都这样并，同一个参数在哪儿都算一项。
func JoinPairs(toks []string) []string {
	out := make([]string, 0, len(toks))
	for k := 0; k < len(toks); k++ {
		if jvmPairOptions[strings.ToLower(toks[k])] && k+1 < len(toks) {
			out = append(out, toks[k]+" "+toks[k+1])
			k++
			continue
		}
		out = append(out, toks[k])
	}
	return out
}

// jvmOptions java 后面的参数里取出 JVM 参数：到 -jar、-m（后面是启动目标和给服务端的参数）或者第一个不是 - 开头的
// （主类、@参数文件）为止，成对的选项先并成一项（JoinPairs）。认不出的变量（%JAVA_OPTS%、$OPTS）多半是一串 JVM 参数，
// 接着往下看，由 inst.filterScriptJVM 说明为什么不带。
func jvmOptions(toks []string) []string {
	var opts []string
	for _, tok := range JoinPairs(toks) {
		low := strings.ToLower(tok)
		switch {
		case low == "-jar" || low == "-m" || low == "--module":
			return opts
		case strings.HasPrefix(tok, "-") || isUserJVMArgsRef(tok) || strings.ContainsAny(tok, "%$"):
			opts = append(opts, tok)
		default:
			return opts
		}
	}
	return opts
}
