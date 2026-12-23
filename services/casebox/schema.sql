-- 收到的报告（reports）和整理好的条目（entries）分开放：报告是用户的原文，只有维护者看；条目是整理以后的，发布了才公开。
-- 归类靠特征（print，如 missing-deps:create,flywheel）：一种特征只归一条条目（entry_prints），新报告的特征已经归过类的，
-- 收下时自动算到那一条上，不用再看一遍。
CREATE TABLE entries (
  id       INTEGER PRIMARY KEY,
  slug     TEXT NOT NULL UNIQUE,              -- 固定的短名，网址和更新都认它
  category TEXT NOT NULL,                     -- 见 classify.go
  title    TEXT NOT NULL,
  symptom  TEXT NOT NULL DEFAULT '',
  cause    TEXT NOT NULL DEFAULT '',
  fix      TEXT NOT NULL DEFAULT '',
  cores    TEXT NOT NULL DEFAULT '',          -- 适用的核心，空格隔开；空是都适用
  mc_min   TEXT NOT NULL DEFAULT '',
  mc_max   TEXT NOT NULL DEFAULT '',
  status   TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'retired')),
  created  INTEGER NOT NULL,
  updated  INTEGER NOT NULL
) STRICT;
CREATE INDEX entries_by_category ON entries (status, category);

CREATE TABLE entry_prints (
  print    TEXT PRIMARY KEY,
  entry_id INTEGER NOT NULL REFERENCES entries (id) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
CREATE INDEX entry_prints_by_entry ON entry_prints (entry_id);

CREATE TABLE entry_mods (
  mod      TEXT NOT NULL,
  entry_id INTEGER NOT NULL REFERENCES entries (id) ON DELETE CASCADE,
  PRIMARY KEY (mod, entry_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX entry_mods_by_entry ON entry_mods (entry_id);

CREATE TABLE reports (
  rowid    INTEGER PRIMARY KEY,
  id       TEXT NOT NULL UNIQUE,              -- 由凭证算出来的，见 casewire.ID
  digest   TEXT NOT NULL,                     -- 凭证的摘要，撤回时核对
  at       INTEGER NOT NULL,
  kind     TEXT NOT NULL CHECK (kind IN ('fault', 'app')), -- 服务器故障 / MineDeck 自己的问题
  category TEXT NOT NULL,
  print    TEXT NOT NULL,
  title    TEXT NOT NULL DEFAULT '',
  core     TEXT NOT NULL DEFAULT '',
  build    TEXT NOT NULL DEFAULT '',
  mc       TEXT NOT NULL DEFAULT '',
  mc_key   INTEGER NOT NULL DEFAULT 0,        -- 版本换成能比大小的数，按范围筛用
  java     INTEGER NOT NULL DEFAULT 0,
  app      TEXT NOT NULL DEFAULT '',
  cause    TEXT NOT NULL DEFAULT '',
  fix      TEXT NOT NULL DEFAULT '',
  change   TEXT NOT NULL DEFAULT '',
  mods     TEXT NOT NULL DEFAULT '',          -- 有关的模组，空格隔开，搜索用；完整的在 report_mods
  log      TEXT NOT NULL DEFAULT '',
  body     TEXT NOT NULL,                     -- 原文
  status   TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'merged', 'ignored')),
  entry_id INTEGER REFERENCES entries (id) ON DELETE SET NULL,
  issue    TEXT NOT NULL DEFAULT ''           -- 转成了哪条 GitHub issue
) STRICT;
CREATE INDEX reports_by_status ON reports (status, at);
CREATE INDEX reports_by_print ON reports (print);
CREATE INDEX reports_by_category ON reports (category, at);
CREATE INDEX reports_by_version ON reports (core, mc_key);
CREATE INDEX reports_by_entry ON reports (entry_id);
CREATE INDEX reports_by_time ON reports (at);

CREATE TABLE report_mods (
  report_id INTEGER NOT NULL REFERENCES reports (rowid) ON DELETE CASCADE,
  mod       TEXT NOT NULL,
  role      TEXT NOT NULL CHECK (role IN ('involved', 'added', 'removed', 'changed', 'installed')),
  version   TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (report_id, mod, role)
) STRICT, WITHOUT ROWID;
CREATE INDEX report_mods_by_mod ON report_mods (mod, role);

-- 全文搜索：trigram 分词，中文不用切词，类名、模组编号的一截也搜得到
CREATE VIRTUAL TABLE reports_fts USING fts5 (print, title, mods, cause, fix, change, log, content = 'reports', content_rowid = 'rowid', tokenize = 'trigram');
CREATE TRIGGER reports_ai AFTER INSERT ON reports BEGIN
  INSERT INTO reports_fts (rowid, print, title, mods, cause, fix, change, log) VALUES (new.rowid, new.print, new.title, new.mods, new.cause, new.fix, new.change, new.log);
END;
CREATE TRIGGER reports_ad AFTER DELETE ON reports BEGIN
  INSERT INTO reports_fts (reports_fts, rowid, print, title, mods, cause, fix, change, log) VALUES ('delete', old.rowid, old.print, old.title, old.mods, old.cause, old.fix, old.change, old.log);
END;
CREATE VIRTUAL TABLE entries_fts USING fts5 (title, symptom, cause, fix, content = 'entries', content_rowid = 'id', tokenize = 'trigram');
CREATE TRIGGER entries_ai AFTER INSERT ON entries BEGIN
  INSERT INTO entries_fts (rowid, title, symptom, cause, fix) VALUES (new.id, new.title, new.symptom, new.cause, new.fix);
END;
CREATE TRIGGER entries_ad AFTER DELETE ON entries BEGIN
  INSERT INTO entries_fts (entries_fts, rowid, title, symptom, cause, fix) VALUES ('delete', old.id, old.title, old.symptom, old.cause, old.fix);
END;
CREATE TRIGGER entries_au AFTER UPDATE OF title, symptom, cause, fix ON entries BEGIN
  INSERT INTO entries_fts (entries_fts, rowid, title, symptom, cause, fix) VALUES ('delete', old.id, old.title, old.symptom, old.cause, old.fix);
  INSERT INTO entries_fts (rowid, title, symptom, cause, fix) VALUES (new.id, new.title, new.symptom, new.cause, new.fix);
END;
