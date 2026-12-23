// casebox 官网上接收和整理故障报告的程序。
//
//	casebox serve                      接收报告。只监听回环地址，由 Nginx 转发过来
//	casebox groups [-status new] …     同一种特征的归在一起，按份数排：从这里开始整理
//	casebox search [条件] 词 …          按关键词和条件找报告
//	casebox show <编号>                 一份报告的原文
//	casebox ignore <编号>               不用处理的
//	casebox issue <编号> <网址>          记下转成了哪条 GitHub issue
//	casebox entries [条件] [词 …]        找整理好的条目
//	casebox put < 条目.json             新建或更新一条，新建的是草稿
//	casebox publish|retire|draft <短名>  发布、下架、退回草稿
//	casebox export                     对外公开的那一份
//	casebox categories|stats           大类、总数
//	casebox backup <文件>               备份数据库，开着也能备
//
// 除 show 外都输出 JSON，给人和 AI 都能用。没有网页后台：查看和整理都要登录服务器。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "casebox:", err)
		os.Exit(1)
	}
}

func encodeJSON(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	_ = enc.Encode(v)
	return b.Bytes()
}

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("要写做什么，用法见 main.go 开头")
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	db := fs.String("db", envOr("CASEBOX_DB", "casebox.db"), "数据库文件")
	addr := fs.String("addr", "127.0.0.1:8377", "监听地址，只能是回环地址")
	keep := fs.Int("keep", 365, "处理过的原文留几天")
	var f filter
	fs.StringVar(&f.Kind, "kind", "", "fault 服务器故障，app MineDeck 自身的问题")
	fs.StringVar(&f.Status, "status", "", "报告：new、merged、ignored；条目：draft、published、retired")
	fs.StringVar(&f.Category, "category", "", "大类编号，见 categories")
	fs.StringVar(&f.Core, "core", "", "核心，如 forge")
	fs.StringVar(&f.Mod, "mod", "", "有关的模组")
	fs.StringVar(&f.Print, "print", "", "特征")
	fs.StringVar(&f.MCMin, "mc-min", "", "Minecraft 版本不低于")
	fs.StringVar(&f.MCMax, "mc-max", "", "Minecraft 版本不高于")
	fs.IntVar(&f.Limit, "limit", 50, "最多几条")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	rest := fs.Args()
	need := func(n int) error {
		if len(rest) != n {
			return fmt.Errorf("%s 要 %d 个参数，给了 %d 个", cmd, n, len(rest))
		}
		return nil
	}
	if cmd == "categories" {
		_, err := out.Write(encodeJSON(categories))
		return err
	}
	s, err := openStore(*db)
	if err != nil {
		return err
	}
	defer s.db.Close()
	ctx := context.Background()
	show := func(v any, err error) error {
		if err != nil {
			return err
		}
		_, err = out.Write(encodeJSON(v))
		return err
	}
	switch cmd {
	case "serve":
		return serve(s, *addr, *keep)
	case "groups":
		return show(s.groups(ctx, f))
	case "search":
		return show(s.search(ctx, rest, f))
	case "entries":
		return show(s.listEntries(ctx, rest, f.Status, f.Category))
	case "export":
		return show(s.export(ctx))
	case "stats":
		return show(s.stats(ctx))
	case "show":
		if err := need(1); err != nil {
			return err
		}
		b, err := s.body(ctx, rest[0])
		if err == nil {
			_, err = io.WriteString(out, b)
		}
		return err
	case "ignore":
		if err := need(1); err != nil {
			return err
		}
		return s.setReport(ctx, rest[0], "ignored", "")
	case "issue":
		if err := need(2); err != nil {
			return err
		}
		return s.setReport(ctx, rest[0], "merged", rest[1])
	case "put":
		var e entry
		dec := json.NewDecoder(in)
		dec.DisallowUnknownFields() // 键名写错了要说，不能悄悄丢掉
		if err := dec.Decode(&e); err != nil {
			return err
		}
		return s.putEntry(ctx, e)
	case "publish", "retire", "draft":
		if err := need(1); err != nil {
			return err
		}
		return s.setEntry(ctx, rest[0], map[string]string{"publish": "published", "retire": "retired", "draft": "draft"}[cmd])
	case "backup":
		if err := need(1); err != nil {
			return err
		}
		_, err := s.db.ExecContext(ctx, "VACUUM INTO ?", rest[0])
		return err
	}
	return fmt.Errorf("没有「%s」这个用法", cmd)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func serve(s *store, addr string, keep int) error {
	if !strings.HasPrefix(addr, "127.0.0.1:") && !strings.HasPrefix(addr, "[::1]:") {
		return errors.New("只能监听回环地址，对外由 Nginx 转发")
	}
	srv := &http.Server{Addr: addr, Handler: (&server{s: s}).routes(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		for {
			if n, err := s.prune(ctx, keep); err != nil {
				log.Println("清理旧报告失败:", err)
			} else if n > 0 {
				log.Printf("清理了 %d 份处理过的旧报告", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(24 * time.Hour):
			}
		}
	}()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Println("接收故障报告:", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
