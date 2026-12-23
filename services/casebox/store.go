package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"

	"minedeck/internal/casewire"
)

const mark = casewire.Mark

//go:embed schema.sql
var schema string

// migrations 按先后执行，PRAGMA user_version 记着做到第几条。已经上线的不改，只往后加。
var migrations = []string{schema}

var (
	errFull  = errors.New("暂时不能接收")
	errToken = errors.New("凭证不对")
	errNone  = errors.New("没有这一条")
)

type store struct {
	db       *sql.DB
	now      func() time.Time
	maxTotal int // 最多存几份原文，满了就不收：磁盘和官网共用
	maxDaily int
}

func openStore(path string) (*store, error) {
	q := url.Values{"_pragma": {"busy_timeout(5000)", "foreign_keys(1)", "journal_mode(wal)", "synchronous(normal)"}, "_txlock": {"immediate"}}
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	s := &store{db: db, now: time.Now, maxTotal: 20000, maxDaily: 300}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *store) migrate() error {
	return s.tx(context.Background(), func(tx *sql.Tx) error {
		var v int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		if v > len(migrations) {
			return fmt.Errorf("数据库是新版本的程序建的（%d），这个程序只认得到 %d", v, len(migrations))
		}
		for ; v < len(migrations); v++ {
			if _, err := tx.Exec(migrations[v]); err != nil {
				return fmt.Errorf("第 %d 次升级：%w", v+1, err)
			}
			if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, ignoreDone(tx.Rollback()))
	}
	return tx.Commit()
}

func ignoreDone(err error) error {
	if errors.Is(err, sql.ErrTxDone) {
		return nil
	}
	return err
}

// put 收下一份。同一个凭证再发一次是改内容，不算新的一份。
func (s *store) put(ctx context.Context, sub casewire.Submission) error {
	p := parse(sub.Text)
	id, now := casewire.ID(sub.Token), s.now()
	return s.tx(ctx, func(tx *sql.Tx) error {
		at := now.Unix()
		switch err := tx.QueryRow("SELECT at FROM reports WHERE id = ?", id).Scan(&at); {
		case errors.Is(err, sql.ErrNoRows):
			var total, today int
			day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
			if err := tx.QueryRow("SELECT (SELECT count(*) FROM reports), (SELECT count(*) FROM reports WHERE at >= ?)", day).Scan(&total, &today); err != nil {
				return err
			}
			if total >= s.maxTotal || today >= s.maxDaily {
				return errFull
			}
		case err != nil:
			return err
		default:
			if _, err := tx.Exec("DELETE FROM reports WHERE id = ?", id); err != nil {
				return err
			}
		}
		// 这种特征整理过了：直接算到那一条上
		var entry sql.NullInt64
		status := "new"
		if p.Kind == "fault" && p.Print != "" {
			if err := tx.QueryRow("SELECT entry_id FROM entry_prints WHERE print = ?", p.Print).Scan(&entry); err == nil {
				status = "merged"
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		res, err := tx.Exec(`INSERT INTO reports (id, digest, at, kind, category, print, title, core, build, mc, mc_key, java, app, cause, fix, change, mods, log, body, status, entry_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, casewire.Digest(sub.Token), at, p.Kind, categoryOf(p.Kind, p.Print), p.Print, p.Title, p.Core, p.Build, p.MC, mcKey(p.MC), p.Java, p.App,
			p.Cause, p.Fix, p.Change, p.about(), p.Log, sub.Text, status, entry)
		if err != nil {
			return err
		}
		row, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, m := range p.Mods {
			if _, err := tx.Exec("INSERT OR IGNORE INTO report_mods (report_id, mod, role, version) VALUES (?, ?, ?, ?)", row, m.ID, m.Role, m.Version); err != nil {
				return err
			}
		}
		return nil
	})
}

// withdraw 凭凭证撤回。没有这一份也算成功：重复撤回，或者当初没存进来，对用户都是「已经不在了」。
func (s *store) withdraw(ctx context.Context, token string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var digest string
		err := tx.QueryRow("SELECT digest FROM reports WHERE id = ?", casewire.ID(token)).Scan(&digest)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(digest), []byte(casewire.Digest(token))) != 1 {
			return errToken
		}
		_, err = tx.Exec("DELETE FROM reports WHERE id = ?", casewire.ID(token))
		return err
	})
}

// prune 处理过的原文只留 days 天：整理成条目以后，原文就没有用了。
func (s *store) prune(ctx context.Context, days int) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM reports WHERE status <> 'new' AND at < ?", s.now().AddDate(0, 0, -days).Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// filter 筛选条件，空的不管。
type filter struct {
	Kind, Status, Category, Core, Mod, Print string
	MCMin, MCMax                             string
	Limit                                    int
}

func (f filter) where() (string, []any) {
	var cond []string
	var args []any
	add := func(sql string, v ...any) { cond, args = append(cond, sql), append(args, v...) }
	for col, v := range map[string]string{"kind": f.Kind, "status": f.Status, "category": f.Category, "core": strings.ToLower(f.Core), "print": f.Print} {
		if v != "" {
			add("r."+col+" = ?", v)
		}
	}
	if k := mcKey(f.MCMin); k > 0 {
		add("r.mc_key >= ?", k)
	}
	if k := mcKey(f.MCMax); k > 0 {
		add("r.mc_key BETWEEN 1 AND ?", k)
	}
	if f.Mod != "" { // 只是装着的不算：几百个模组的包里谁都在
		add("EXISTS (SELECT 1 FROM report_mods m WHERE m.report_id = r.rowid AND m.mod = ? AND m.role <> 'installed')", strings.ToLower(f.Mod))
	}
	if len(cond) == 0 {
		return "1", nil
	}
	return strings.Join(cond, " AND "), args
}

func (f filter) limit() int {
	if f.Limit <= 0 || f.Limit > 500 {
		return 50
	}
	return f.Limit
}

// hit 列表和搜索结果的一行。
type hit struct {
	ID       string `json:"id"`
	At       string `json:"at"`
	Category string `json:"category"`
	Print    string `json:"print"`
	Title    string `json:"title"`
	Core     string `json:"core,omitempty"`
	MC       string `json:"mc,omitempty"`
	Mods     string `json:"mods,omitempty"`
	Cause    string `json:"cause,omitempty"`
	Fix      string `json:"fix,omitempty"`
	Change   string `json:"change,omitempty"`
	Status   string `json:"status"`
	Entry    string `json:"entry,omitempty"`
	Issue    string `json:"issue,omitempty"`
}

// search 按关键词和条件找报告；没有关键词时按时间，新的在前。
// 三个字以上的词走全文索引；两个字的中文词 trigram 搜不到，退回逐列匹配，量不大，够快。
func (s *store) search(ctx context.Context, words []string, f filter) ([]hit, error) {
	where, args := f.where()
	from, order := "reports r", "r.at DESC"
	match, short := splitWords(words)
	if match != "" {
		from = "reports_fts JOIN reports r ON r.rowid = reports_fts.rowid"
		where += " AND reports_fts MATCH ?"
		args = append(args, match)
		order = "bm25(reports_fts, 10, 8, 8, 5, 5, 3, 1), r.at DESC" // 特征、标题、模组里的比日志里的要紧
	}
	for _, w := range short {
		where += ` AND (r.print || ' ' || r.title || ' ' || r.mods || ' ' || r.cause || ' ' || r.fix || ' ' || r.change || ' ' || r.log) LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscape(w)+"%")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, r.at, r.category, r.print, r.title, r.core, r.mc, r.mods, r.cause, r.fix, r.change, r.status, coalesce(e.slug, ''), r.issue
		FROM `+from+` LEFT JOIN entries e ON e.id = r.entry_id WHERE `+where+` ORDER BY `+order+` LIMIT ?`, append(args, f.limit())...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []hit{}
	for rows.Next() {
		var h hit
		var at int64
		if err := rows.Scan(&h.ID, &at, &h.Category, &h.Print, &h.Title, &h.Core, &h.MC, &h.Mods, &h.Cause, &h.Fix, &h.Change, &h.Status, &h.Entry, &h.Issue); err != nil {
			return nil, err
		}
		h.At = time.Unix(at, 0).Format("2006-01-02 15:04")
		out = append(out, h)
	}
	return out, rows.Err()
}

// splitWords 分成全文索引认得的（拼成 MATCH 的写法）和太短的。
func splitWords(words []string) (match string, short []string) {
	var long []string
	for _, w := range words {
		w = strings.TrimSpace(w)
		switch n := utf8.RuneCountInString(w); {
		case n == 0:
		case n < 3:
			short = append(short, w)
		default:
			long = append(long, `"`+strings.ReplaceAll(w, `"`, `""`)+`"`)
		}
	}
	return strings.Join(long, " AND "), short
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// group 同一种特征的报告归在一起，整理时一组一组看。
type group struct {
	Print    string   `json:"print"`
	Category string   `json:"category"`
	Title    string   `json:"title"`
	Count    int      `json:"count"`
	Last     string   `json:"last"`
	Cores    string   `json:"cores"`
	MC       string   `json:"mc"`
	Fixes    []string `json:"fixes"` // 用户写的解决办法和改动，各不相同的几种
	IDs      []string `json:"ids"`
}

func (s *store) groups(ctx context.Context, f filter) ([]group, error) {
	where, args := f.where()
	rows, err := s.db.QueryContext(ctx, `SELECT r.print, r.category, max(r.title), count(*), max(r.at), coalesce(group_concat(DISTINCT nullif(r.core, '')), ''),
		coalesce(group_concat(DISTINCT nullif(r.mc, '')), '') FROM reports r WHERE `+where+` GROUP BY r.print, r.category ORDER BY count(*) DESC, max(r.at) DESC LIMIT ?`, append(args, f.limit())...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []group{}
	for rows.Next() {
		var g group
		var at int64
		if err := rows.Scan(&g.Print, &g.Category, &g.Title, &g.Count, &at, &g.Cores, &g.MC); err != nil {
			return nil, err
		}
		g.Last = time.Unix(at, 0).Format("2006-01-02")
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		g := &out[i]
		one := f
		one.Print, one.Category, one.Limit = g.Print, g.Category, 20
		hits, err := s.search(ctx, nil, one)
		if err != nil {
			return nil, err
		}
		g.Fixes, g.IDs = []string{}, []string{}
		for _, h := range hits {
			if h.Print != g.Print {
				continue
			}
			g.IDs = append(g.IDs, h.ID)
			for _, x := range []string{h.Fix, h.Change} {
				if x != "" && !slices.Contains(g.Fixes, x) && len(g.Fixes) < 6 {
					g.Fixes = append(g.Fixes, x)
				}
			}
		}
	}
	return out, nil
}

// body 一份报告的原文。
func (s *store) body(ctx context.Context, id string) (string, error) {
	var b string
	err := s.db.QueryRowContext(ctx, "SELECT body FROM reports WHERE id = ?", id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNone
	}
	return b, err
}

// setReport 改一份报告的处理状态；issue 不为空时记下转成了哪条 issue。不处理的不再算在条目上。
func (s *store) setReport(ctx context.Context, id, status, issue string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE reports SET status = ?, issue = CASE WHEN ? = '' THEN issue ELSE ? END, entry_id = CASE WHEN ? = 'ignored' THEN NULL ELSE entry_id END WHERE id = ?", status, issue, issue, status, id)
	return one(res, err)
}

func one(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, errNone)
	}
	return nil
}

// counts 总数，看有没有要整理的。
type counts struct {
	New        int            `json:"new"`
	Merged     int            `json:"merged"`
	Ignored    int            `json:"ignored"`
	Entries    int            `json:"entries"`
	Published  int            `json:"published"`
	Categories map[string]int `json:"categories"` // 还没整理的，按大类
}

func (s *store) stats(ctx context.Context) (counts, error) {
	c := counts{Categories: map[string]int{}}
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status = 'new'), count(*) FILTER (WHERE status = 'merged'), count(*) FILTER (WHERE status = 'ignored'),
		(SELECT count(*) FROM entries), (SELECT count(*) FROM entries WHERE status = 'published') FROM reports`).Scan(&c.New, &c.Merged, &c.Ignored, &c.Entries, &c.Published)
	if err != nil {
		return c, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT category, count(*) FROM reports WHERE status = 'new' GROUP BY category")
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return c, err
		}
		c.Categories[k] = n
	}
	return c, rows.Err()
}
