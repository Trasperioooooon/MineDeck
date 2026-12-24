/* 反馈：表单交互。显示/隐藏条件字段、草稿（localStorage md.feedback.draft）、日志拖入、实时预览、校验、调用通道。 */
(function (NS) {
  var form = document.getElementById('fb');
  if (!form) return;
  var cfg = JSON.parse(document.getElementById('fb-config').textContent);
  var preview = document.getElementById('fb-preview');
  var redactNote = document.getElementById('fb-redact');
  var status = form.querySelector('.fb-status');
  var DRAFT = 'md.feedback.draft';
  var openedAt = Date.now();
  var fmt = function (s, v) { return String(s).replace(/\{(\w+)\}/g, function (m, k) { return k in v ? v[k] : m; }); };
  var hasEndpoint = cfg.channels.some(function (c) { return c.type === 'endpoint'; });

  function sync() {
    var f = NS.collect(form);
    form.querySelectorAll('[data-show]').forEach(function (el) {
      var k = el.getAttribute('data-show');
      el.hidden = k === 'endpoint' ? !hasEndpoint : k.split(' ').indexOf(f.kind) < 0;
    });
    form.querySelectorAll('[data-show-area]').forEach(function (el) { el.hidden = f.areas.indexOf(el.getAttribute('data-show-area')) < 0; });
    form.querySelectorAll('.need-bug .req').forEach(function (el) { el.hidden = f.kind !== 'bug'; });
    form.querySelectorAll('.need-ver .req').forEach(function (el) { el.hidden = f.kind === 'suggestion'; });
    var need = { caseId: f.kind === 'beta', version: f.kind !== 'suggestion', steps: f.kind === 'bug', expected: f.kind === 'bug', actual: f.kind === 'bug' };
    for (var k in need) form.elements[k].required = need[k];
    var r = NS.build(f, cfg, { siteBuild: cfg.siteBuild, openedAt: openedAt });
    preview.value = r.markdown;
    redactNote.textContent = r.redactions ? fmt(cfg.msg.redacted, { n: r.redactions }) : '';
    return { f: f, r: r };
  }
  function snapshot() {
    var o = {};
    [].forEach.call(form.elements, function (el) {
      if (!el.name || el.name === 'website' || el.type === 'button') return;
      if (el.type === 'checkbox') { if (el.name === 'areas') { (o.areas = o.areas || []); if (el.checked) o.areas.push(el.value); } else o[el.name] = el.checked; }
      else if (el.type === 'radio') { if (el.checked) o[el.name] = el.value; }
      else o[el.name] = el.value;
    });
    return JSON.stringify(o);
  }
  function save() { try { localStorage.setItem(DRAFT, snapshot()); } catch (e) {} }
  function fill(o) {
    if (o) [].forEach.call(form.elements, function (el) {
      if (!el.name || !(el.name in o)) return;
      if (el.type === 'checkbox') el.checked = el.name === 'areas' ? o.areas.indexOf(el.value) >= 0 : !!o[el.name];
      else if (el.type === 'radio') el.checked = o[el.name] === el.value;
      else el.value = o[el.name];
    });
  }
  function draft() { try { return localStorage.getItem(DRAFT); } catch (e) { return null; } }
  function load() {
    try { fill(JSON.parse(draft() || 'null')); } catch (e) {}
    // URL 参数优先：?version=v3.1.0-beta.3、?kind=beta、?doc=...&title=...
    var p = new URLSearchParams(location.search);
    if (p.get('version') && form.elements.version.querySelector('option[value="' + CSS.escape(p.get('version')) + '"]')) form.elements.version.value = p.get('version');
    var k = p.get('kind'); if (k) { var rb = form.querySelector('input[name=kind][value="' + CSS.escape(k) + '"]'); if (rb) rb.checked = true; }
    var docId = p.get('doc'), docTitle = p.get('title');
    if (docId) {
      var prefix = cfg.lang === 'en' ? '[Docs] ' : '文档反馈：';
      if (form.elements.title && !form.elements.title.value) form.elements.title.value = (prefix + (docTitle || docId)).slice(0, 80);
      var refLine = (cfg.lang === 'en' ? 'Doc page: ' : '相关文档：') + docId + (docTitle ? '（' + docTitle + '）' : '');
      if (form.elements.actual && form.elements.actual.value.indexOf(docId) < 0) {
        form.elements.actual.value = refLine + (form.elements.actual.value ? '\n' + form.elements.actual.value : '\n');
      }
    }
  }
  /** 没填的必填项，按页面顺序：[{ name, label }] */
  function missing(f) {
    var L = cfg.labels, m = [];
    var need = function (cond, name) { if (cond) m.push({ name: name, label: L[name] }); };
    if (f.kind === 'beta') need(!f.caseId, 'caseId');
    need(!f.title, 'title');
    need(f.kind !== 'suggestion' && !f.versionChosen, 'version');
    if (f.kind === 'bug') { need(!f.steps.replace(/^1\.\s*$/, ''), 'steps'); need(!f.expected, 'expected'); need(!f.actual, 'actual'); }
    need(!f.confirm, 'confirm');
    return m;
  }
  /** 就近报错：在那一格下面写明，标 aria-invalid，焦点跳到第一处 */
  function unmark(el) {
    if (el.getAttribute('aria-invalid') !== 'true') return;
    el.removeAttribute('aria-invalid');
    var err = document.getElementById(el.id + '-err');
    if (err) err.remove();
    var rest = (el.getAttribute('aria-describedby') || '').split(' ').filter(function (x) { return x && x !== el.id + '-err'; }).join(' ');
    if (rest) el.setAttribute('aria-describedby', rest); else el.removeAttribute('aria-describedby');
  }
  function mark(list) {
    [].forEach.call(form.elements, unmark);
    list.forEach(function (x, i) {
      var el = form.elements[x.name];
      var err = document.createElement('span');
      err.className = 'field-err'; err.id = el.id + '-err';
      err.textContent = x.name === 'confirm' ? cfg.msg.needConfirm : fmt(cfg.msg.need, { field: x.label });
      el.setAttribute('aria-invalid', 'true');
      el.setAttribute('aria-describedby', ((el.getAttribute('aria-describedby') || '') + ' ' + err.id).trim());
      el.closest('.field').appendChild(err);
      if (i === 0) el.focus();
    });
  }
  /** 换了类型以后，不再必填的几格不留着旧的报错 */
  function recheck() {
    var left = missing(NS.collect(form)).map(function (x) { return x.name; }), bad = 0;
    [].forEach.call(form.elements, function (el) { if (el.getAttribute('aria-invalid') !== 'true') return; if (left.indexOf(el.name) < 0) unmark(el); else bad++; });
    if (!bad) say('');
  }
  /** 手动改过类型或版本，网址里预填的参数跟着改；不然刷新、切换语言时又被旧参数盖回去 */
  function setUrl(change) {
    var p = new URLSearchParams(location.search); change(p);
    try { history.replaceState(null, '', location.pathname + (String(p) ? '?' + p : '') + location.hash); } catch (e) {}
  }
  function say(msg, ok) { status.textContent = msg || ''; status.classList.toggle('ok', !!ok); }

  load(); sync();
  // 折叠里已经有内容（草稿带回来的）就先打开，免得以为丢了
  form.querySelectorAll('[data-fold]').forEach(function (d) {
    d.open = [].some.call(d.querySelectorAll('input,select,textarea'), function (el) { return el.type === 'checkbox' ? el.checked : !!el.value; });
  });
  form.addEventListener('input', function (e) { unmark(e.target); undoOff(); sync(); save(); });
  form.addEventListener('change', function (e) {
    var el = e.target;
    unmark(el); sync(); save();
    if (el.name === 'kind') recheck();
    if (el.name === 'kind' || el.name === 'version') setUrl(function (p) { if (p.has(el.name)) p.set(el.name, el.value); });
  });
  form.addEventListener('submit', function (e) { e.preventDefault(); });

  // 日志文件拖入：只在浏览器本地读取
  var logs = form.elements.logs;
  logs.addEventListener('dragover', function (e) { e.preventDefault(); logs.classList.add('is-drag'); });
  logs.addEventListener('dragleave', function () { logs.classList.remove('is-drag'); });
  logs.addEventListener('drop', function (e) {
    e.preventDefault(); logs.classList.remove('is-drag');
    var file = e.dataTransfer.files && e.dataTransfer.files[0];
    if (!file || !/\.(log|txt)$/i.test(file.name)) return;
    file.text().then(function (t) { logs.value = NS.truncateLog(t).text; undoOff(); sync(); save(); });
  });

  form.querySelectorAll('[data-channel]').forEach(function (btn) {
    btn.addEventListener('click', function () {
      var s = sync();
      var m = missing(s.f);
      if (m.length) { mark(m); say(fmt(cfg.msg.required, { fields: m.map(function (x) { return x.name === 'confirm' ? cfg.msg.needConfirm : x.label; }).join(cfg.lang === 'en' ? ', ' : '、') })); return; }
      var type = btn.getAttribute('data-channel');
      var ch = cfg.channels.filter(function (c) { return c.type === type; })[0] || { type: type };
      var impl = NS.channels[type];
      if (!impl || !impl.available(ch)) return;
      if (type === 'endpoint') say(cfg.msg.sending);
      btn.disabled = true;
      impl.submit(s.r, cfg, { channel: ch, button: btn, preview: preview }).then(function (res) {
        btn.disabled = false;
        say(res.message, res.ok);
        if (res.sent) { try { localStorage.removeItem(DRAFT); } catch (e) {} }
      });
    });
  });
  // 清空以后同一个按钮变成「撤销清空」，直到又开始填写
  var clearBtn = form.querySelector('[data-clear]'), cleared = null, clearedUrl = '';
  function undoOff() { if (cleared) { cleared = null; clearBtn.textContent = cfg.msg.clear; say(''); } }
  clearBtn.addEventListener('click', function () {
    if (cleared) {
      fill(JSON.parse(cleared)); cleared = null; clearBtn.textContent = cfg.msg.clear;
      try { history.replaceState(null, '', clearedUrl); } catch (e) {}
      sync(); save(); say(cfg.msg.restored, true);
      return;
    }
    // 内容记在内存里：浏览器不让存草稿时也能撤销
    cleared = snapshot(); clearedUrl = location.href;
    setUrl(function (p) { p.delete('kind'); p.delete('version'); });
    try { localStorage.removeItem(DRAFT); } catch (e) {}
    form.reset(); [].forEach.call(form.elements, unmark); sync();
    clearBtn.textContent = cfg.msg.undo;
    say(cfg.msg.cleared, true);
  });
})(window.MDFB = window.MDFB || {});
