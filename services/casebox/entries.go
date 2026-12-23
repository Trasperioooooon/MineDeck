package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// entry 整理好的一条。JSON 的样子就是命令行读写和对外发布的格式。
type entry struct {
	Slug     string   `json:"slug"`
	Category string   `json:"category"`
	Title    string   `json:"title"`
	Symptom  string   `json:"symptom"`
	Cause    string   `json:"cause"`
	Fix      string   `json:"fix"`
	Cores    []string `json:"cores"`
	MCMin    string   `json:"mcMin,omitempty"`
	MCMax    string   `json:"mcMax,omitempty"`
	Mods     []string `json:"mods"`
	Prints   []string `json:"prints"` // 归到这一条的特征
	Status   string   `json:"status,omitempty"`
	Reports  int      `json:"reports"` // 有几份报告支持它
	Updated  string   `json:"updated,omitempty"`
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func (e *entry) check() error {
	switch {
	case !slugRe.MatchString(e.Slug) || len(e.Slug) > 80:
		return errors.New("slug 只能用小写字母、数字和短横线")
	case categoryName(e.Category) == "":
		return fmt.Errorf("没有「%s」这个大类", e.Category)
	case strings.TrimSpace(e.Title) == "" || strings.TrimSpace(e.Fix) == "":
		return errors.New("标题和解决办法不能空")
	case e.MCMin != "" && mcKey(e.MCMin) == 0 || e.MCMax != "" && mcKey(e.MCMax) == 0:
		return errors.New("Minecraft 版本写法不对")
	}
	return nil
}

// putEntry 新建或整条更新。特征归过来以后，已经收到的同特征报告一起算进来；一种特征原来归在别的条目上的，挪过来。
// 新建的是草稿，发布另用 setEntry：写错了不会马上公开。
func (s *store) putEntry(ctx context.Context, e entry) error {
	if err := e.check(); err != nil {
		return err
	}
	now := s.now().Unix()
	return s.tx(ctx, func(tx *sql.Tx) error {
		var id int64
		err := tx.QueryRow(`INSERT INTO entries (slug, category, title, symptom, cause, fix, cores, mc_min, mc_max, created, updated) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (slug) DO UPDATE SET category = excluded.category, title = excluded.title, symptom = excluded.symptom, cause = excluded.cause, fix = excluded.fix,
			cores = excluded.cores, mc_min = excluded.mc_min, mc_max = excluded.mc_max, updated = excluded.updated RETURNING id`,
			e.Slug, e.Category, e.Title, e.Symptom, e.Cause, e.Fix, strings.ToLower(strings.Join(e.Cores, " ")), e.MCMin, e.MCMax, now, now).Scan(&id)
		if err != nil {
			return err
		}
		for _, q := range []string{"DELETE FROM entry_prints WHERE entry_id = ?", "DELETE FROM entry_mods WHERE entry_id = ?", "UPDATE reports SET status = CASE WHEN issue = '' THEN 'new' ELSE status END, entry_id = NULL WHERE entry_id = ?"} {
			if _, err := tx.Exec(q, id); err != nil {
				return err
			}
		}
		for _, p := range e.Prints {
			if _, err := tx.Exec("INSERT INTO entry_prints (print, entry_id) VALUES (?, ?) ON CONFLICT (print) DO UPDATE SET entry_id = excluded.entry_id", p, id); err != nil {
				return err
			}
			if _, err := tx.Exec("UPDATE reports SET status = 'merged', entry_id = ? WHERE print = ? AND kind = 'fault' AND status <> 'ignored'", id, p); err != nil {
				return err
			}
		}
		for _, m := range e.Mods {
			if _, err := tx.Exec("INSERT OR IGNORE INTO entry_mods (mod, entry_id) VALUES (?, ?)", strings.ToLower(m), id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *store) setEntry(ctx context.Context, slug, status string) error {
	return one(s.db.ExecContext(ctx, "UPDATE entries SET status = ?, updated = ? WHERE slug = ?", status, s.now().Unix(), slug))
}

// listEntries 按状态、大类、关键词找条目；都空着是全部。
func (s *store) listEntries(ctx context.Context, words []string, status, cat string) ([]entry, error) {
	from, where, args := "entries e", "1", []any{}
	match, short := splitWords(words)
	order := "e.category, e.slug"
	if match != "" {
		from, where, args = "entries_fts JOIN entries e ON e.id = entries_fts.rowid", "entries_fts MATCH ?", []any{match}
		order = "bm25(entries_fts, 10, 5, 5, 3), e.slug"
	}
	for _, w := range short {
		where += ` AND (e.title || ' ' || e.symptom || ' ' || e.cause || ' ' || e.fix) LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeEscape(w)+"%")
	}
	if status != "" {
		where, args = where+" AND e.status = ?", append(args, status)
	}
	if cat != "" {
		where, args = where+" AND e.category = ?", append(args, cat)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT e.slug, e.category, e.title, e.symptom, e.cause, e.fix, e.cores, e.mc_min, e.mc_max, e.status, e.updated,
		(SELECT count(*) FROM reports r WHERE r.entry_id = e.id),
		(SELECT json_group_array(mod) FROM (SELECT mod FROM entry_mods WHERE entry_id = e.id ORDER BY mod)),
		(SELECT json_group_array(print) FROM (SELECT print FROM entry_prints WHERE entry_id = e.id ORDER BY print))
		FROM `+from+` WHERE `+where+` ORDER BY `+order, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []entry{}
	for rows.Next() {
		var e entry
		var cores, mods, prints string
		var updated int64
		if err := rows.Scan(&e.Slug, &e.Category, &e.Title, &e.Symptom, &e.Cause, &e.Fix, &cores, &e.MCMin, &e.MCMax, &e.Status, &updated, &e.Reports, &mods, &prints); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal([]byte(mods), &e.Mods), json.Unmarshal([]byte(prints), &e.Prints)); err != nil {
			return nil, err
		}
		e.Cores, e.Updated = append([]string{}, strings.Fields(cores)...), time.Unix(updated, 0).UTC().Format(time.RFC3339)
		out = append(out, e)
	}
	return out, rows.Err()
}

// kb 对外公开的那一份：只有发布了的条目，没有任何一份报告的原文和编号。
type kb struct {
	Schema     string     `json:"schema"`
	Updated    string     `json:"updated"` // 最近改过的那一条的时间；没改动时整份一个字都不变，仓库里不会天天有提交
	Categories []category `json:"categories"`
	Entries    []entry    `json:"entries"`
}

func (s *store) export(ctx context.Context) (kb, error) {
	list, err := s.listEntries(ctx, nil, "published", "")
	if err != nil {
		return kb{}, err
	}
	k := kb{Schema: "minedeck.kb/v1", Categories: categories, Entries: list}
	for i := range list {
		k.Updated = max(k.Updated, list[i].Updated)
		list[i].Status = ""
		list[i].Reports = roughly(list[i].Reports)
	}
	slices.SortFunc(list, func(a, b entry) int { return strings.Compare(a.Slug, b.Slug) })
	return k, nil
}

// roughly 份数只给个大概：免得每多一份报告就改一次公开的内容。
func roughly(n int) int {
	for _, step := range []int{100, 50, 20, 10, 5, 3} {
		if n >= step {
			return step
		}
	}
	return min(n, 1)
}
