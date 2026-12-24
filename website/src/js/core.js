/* MineDeck 官网全站脚本。全部是增强：关掉 JS 时阅读、下载、导航和系统深浅色都不受影响。 */
(function () {
  var doc = document.documentElement;
  doc.classList.add('js');
  var still = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
  var $$ = function (s, root) { return [].slice.call((root || document).querySelectorAll(s)); };

  // 语言：点切换时记住；之后打开另一种语言的页面时，按记住的语言跳一次（每个标签页一次）
  var KEY = 'md-lang', pageLang = doc.getAttribute('data-lang');
  var alt = document.querySelector('link[rel=alternate][data-local]');
  try {
    var saved = localStorage.getItem(KEY);
    if (saved && saved !== pageLang && alt && !sessionStorage.getItem('md-lang-jumped')) {
      sessionStorage.setItem('md-lang-jumped', '1');
      location.replace(alt.getAttribute('data-local') + location.search + location.hash);
      return;
    }
  } catch (e) {}
  $$('[data-set-lang]').forEach(function (a) {
    a.addEventListener('click', function () {
      try { localStorage.setItem(KEY, a.getAttribute('data-set-lang')); } catch (e) {}
      // 带上当前的参数和锚点，切过去还在同一处
      a.href = a.getAttribute('href').replace(/[?#].*$/, '') + location.search + location.hash;
    });
  });

  // 英文提示上的叉：以后不再提示。不能写进 md-lang，否则之后打开英文页会被带回中文
  $$('[data-hint-off]').forEach(function (b) {
    b.addEventListener('click', function () {
      try { localStorage.setItem('md-lang-hint', 'off'); } catch (e) {}
      doc.classList.remove('ask-en');
    });
  });

  // 外观深浅切换：默认跟随系统；点一次切到与当前相反的显式主题，再点切另一主题，第三次回到跟随系统
  var THEME_KEY = 'md-theme';
  var themeBtns = $$('[data-theme-toggle]');
  var sysDark = window.matchMedia ? matchMedia('(prefers-color-scheme: dark)') : null;
  function currentTheme() {
    var t = doc.getAttribute('data-theme');
    return t === 'light' || t === 'dark' ? t : 'auto';
  }
  function syncThemeUI(mode) {
    var sep = pageLang === 'zh' ? '：' : ': ';
    themeBtns.forEach(function (btn) {
      var label = btn.getAttribute('data-label') || (pageLang === 'zh' ? '外观' : 'Theme');
      var modeLabel = btn.getAttribute('data-' + mode) || mode;
      var full = label + sep + modeLabel;
      btn.setAttribute('data-mode', mode);
      btn.setAttribute('aria-label', full);
      btn.setAttribute('title', full);
      var txt = btn.querySelector('[data-theme-text]');
      if (txt) txt.textContent = modeLabel;
    });
  }
  var themeMetas = $$('meta[name=theme-color]'), themeVals = themeMetas.map(function (m) { return m.content; });
  function syncMeta(mode) {
    themeMetas.forEach(function (m, i) { m.content = mode === 'light' ? themeVals[0] : mode === 'dark' ? themeVals[1] : themeVals[i]; });
  }
  function applyTheme(mode) {
    if (mode === 'light' || mode === 'dark') {
      doc.setAttribute('data-theme', mode);
      try { localStorage.setItem(THEME_KEY, mode); } catch (e) {}
    } else {
      doc.removeAttribute('data-theme');
      try { localStorage.removeItem(THEME_KEY); } catch (e) {}
      mode = 'auto';
    }
    syncThemeUI(mode);
    syncMeta(mode);
  }
  syncMeta(currentTheme());
  if (themeBtns.length) {
    syncThemeUI(currentTheme());
    themeBtns.forEach(function (btn) {
      btn.addEventListener('click', function () {
        var cur = currentTheme();
        var isSysDark = sysDark && sysDark.matches;
        var next;
        if (cur === 'auto') next = isSysDark ? 'light' : 'dark';
        else if (cur === (isSysDark ? 'light' : 'dark')) next = isSysDark ? 'dark' : 'light';
        else next = 'auto';
        applyTheme(next);
      });
    });
  }

  // 吸顶顶栏滚动后轻投影与凝实底色
  var header = document.querySelector('.site-header');
  if (header) {
    var wasScrolled = null;
    function onScroll() {
      var scrolled = window.scrollY > 8;
      if (scrolled === wasScrolled) return;
      wasScrolled = scrolled;
      header.classList.toggle('is-scrolled', scrolled);
    }
    onScroll();
    window.addEventListener('scroll', onScroll, { passive: true });
  }

  // 404 中英文共用一份：/en/ 下的地址给英文，其余看记住的语言，再看浏览器语言
  var nf = $$('[data-nf]');
  if (nf.length) {
    var saved = null; try { saved = localStorage.getItem(KEY); } catch (e) {}
    var want = location.pathname.indexOf('/en/') === 0 ? 'en' : saved || (/^zh/i.test(navigator.language || 'zh') ? 'zh' : 'en');
    nf.forEach(function (s) { s.hidden = s.getAttribute('data-nf') !== want; });
  }

  // 「N 天前」
  $$('[data-ago]').forEach(function (el) {
    var t = Date.parse(el.getAttribute('data-ago'));
    if (!t) return;
    var day = function (ms) { return Math.floor((ms + 8 * 3600000) / 86400000); };
    var n = day(Date.now()) - day(t);
    el.textContent = n <= 0 ? el.getAttribute('data-today') : n === 1 ? el.getAttribute('data-one') : el.getAttribute('data-tpl').replace('{n}', n);
  });

  // 日历、热力图默认显示最近几周
  $$('.cal-scroll').forEach(function (c) { c.scrollLeft = c.scrollWidth; });

  // 复制（A8：按钮里的像素勾逐格画出）
  var live = document.getElementById('md-live');
  window.mdCopy = function (text, btn) {
    function done() { say('ok'); if (btn) { btn.classList.add('is-done'); setTimeout(function () { btn.classList.remove('is-done'); }, 1600); } }
    function say(k) {
      if (!live) return;
      live.textContent = '';
      setTimeout(function () { live.textContent = live.getAttribute('data-' + k); }, 30);
      if (k === 'fail') { live.classList.add('is-shown'); setTimeout(function () { live.classList.remove('is-shown'); }, 5000); }
    }
    if (navigator.clipboard && window.isSecureContext !== false) return navigator.clipboard.writeText(text).then(function () { done(); return true; }, function () { return fallback(); });
    return Promise.resolve(fallback());
    function fallback() {
      var ta = document.createElement('textarea'); ta.value = text; ta.setAttribute('readonly', ''); ta.style.position = 'fixed'; ta.style.opacity = '0';
      document.body.appendChild(ta); ta.select();
      var ok = false; try { ok = document.execCommand('copy'); } catch (e) {}
      document.body.removeChild(ta); if (ok) done(); else say('fail'); return ok;
    }
  };
  $$('[data-copy]').forEach(function (b) {
    b.addEventListener('click', function () { window.mdCopy(b.getAttribute('data-copy'), b); });
  });

  // 进入视口才播的动画（A4 方格依次放下、A5 数字计数）。减少动效时直接给最终状态。
  function count(el) {
    var target = parseInt(el.getAttribute('data-count'), 10);
    if (!(target > 0) || still) return;
    var t0 = null, dur = 600;
    function step(t) { t0 = t0 || t; var p = Math.min(1, (t - t0) / dur); el.textContent = String(Math.round(target * p)); if (p < 1) requestAnimationFrame(step); }
    el.textContent = '0'; requestAnimationFrame(step);
  }
  var targets = $$('[data-anim]').concat($$('[data-count]'));
  if (still || !('IntersectionObserver' in window)) targets.forEach(function (el) { el.classList.add('is-in'); });
  else {
    var io = new IntersectionObserver(function (es) {
      es.forEach(function (e) {
        if (!e.isIntersecting) return;
        io.unobserve(e.target); e.target.classList.add('is-in');
        if (e.target.hasAttribute('data-count')) count(e.target);
      });
    }, { threshold: 0.2 });
    targets.forEach(function (el) { el.classList.add('will-anim'); io.observe(el); });
  }

  // 点击播放的演示动画（A6）：重新加类以重启动画
  $$('[data-play]').forEach(function (b) {
    if (still) { b.hidden = true; return; }
    var el = document.querySelector(b.getAttribute('data-play'));
    if (!el) return;
    b.addEventListener('click', function () { el.classList.remove('is-playing'); void el.getBoundingClientRect(); el.classList.add('is-playing'); });
  });

  // 网址里的锚点落在没显示的面板或收起的折叠里：先切到那一边、展开，再滚过去
  function reveal() {
    var id; try { id = decodeURIComponent(location.hash.slice(1)); } catch (e) { return; }
    var el = id && document.getElementById(id);
    if (!el) return;
    var pane = el.closest('[data-os]');
    var pick = pane && document.querySelector('input[name=os][value="' + pane.getAttribute('data-os') + '"]');
    if (pick) pick.checked = true;
    for (var d = el.closest('details'); d; d = d.parentElement.closest('details')) d.open = true;
    if (pick || el.closest('details')) el.scrollIntoView();
  }
  reveal();
  window.addEventListener('hashchange', reveal);

  // 内容搬走以后，旧锚点带去新地方
  $$('[data-legacy]').forEach(function (el) {
    var to; try { to = JSON.parse(el.getAttribute('data-legacy'))[decodeURIComponent(location.hash.slice(1))]; } catch (e) {}
    if (to) location.replace(to);
  });

  // 首页换起点：加上类以后，四步依次出现（motion.css 的 A1）。第一次打开不加，内容直接在
  $$('input[name=start]').forEach(function (r) {
    r.addEventListener('change', function () { r.closest('.home-hero').classList.add('is-live'); });
  });

  // 点了下载以后页面不跳走：给出另一个来源，草皮下的第一步标成当前步。页面不知道下载有没有真的开始，不说「已开始」
  $$('[data-dl]').forEach(function (a) {
    a.addEventListener('click', function () {
      $$('[data-dl-note]').forEach(function (n) { n.hidden = false; });
      var step = document.querySelector('[data-os=windows] .path-steps li');
      if (step) step.setAttribute('aria-current', 'step');
    });
  });

  // 版本详情页：手机端选择版本即跳转
  $$('form[data-jump] select').forEach(function (s) {
    s.addEventListener('change', function () { location.href = s.value; });
  });

  // 首页亮点展示台：点标签换面板，不自动翻。无 JS 时所有面板依次排开；有 JS 时宽屏左纵栏、窄屏横胶囊切卡。
  // 面板里的演示在进入视口、被切换到时各播一遍；减少动效时不播，画面本来就是最终帧。
  $$('.showcase').forEach(function (box) {
    var tabs = $$('.sc-tab', box), panels = $$('.sc-panel', box);
    if (!tabs.length || !panels.length) return;
    function play(panel) {
      var d = panel.querySelector('.sc-demo');
      if (!d || still) return;
      d.classList.remove('is-playing'); void d.getBoundingClientRect(); d.classList.add('is-playing');
    }
    function show(id) {
      tabs.forEach(function (t) {
        var active = t.getAttribute('data-sc') === id;
        if (active) {
          t.setAttribute('aria-current', 'true');
          if (t.scrollIntoView) { try { t.scrollIntoView({ behavior: still ? 'auto' : 'smooth', inline: 'nearest', block: 'nearest' }); } catch (e) {} }
        } else {
          t.removeAttribute('aria-current');
        }
      });
      panels.forEach(function (p) { var on = p.id === 'sc-' + id; p.classList.toggle('is-on', on); if (on) play(p); });
    }
    box.classList.add('is-tabs');
    panels[0].classList.add('is-on');
    tabs.forEach(function (t) { t.addEventListener('click', function (e) { e.preventDefault(); show(t.getAttribute('data-sc')); }); });
    if ('IntersectionObserver' in window) {
      var seenIo = new IntersectionObserver(function (es) {
        es.forEach(function (e) { if (e.isIntersecting) { seenIo.unobserve(e.target); play(e.target); } });
      }, { threshold: 0.4 });
      panels.forEach(function (p) { if (p.querySelector('.sc-demo')) seenIo.observe(p); });
    }
  });

  // 页内目录：标出正在看的那一节。顶边避让 -76px（小于 scroll-padding-top: 84px），确保跳锚点即准确高亮目标节。
  $$('.toc').forEach(function (toc) {
    var links = $$('a[href^="#"]', toc), map = {}, seen = {}, pinnedId = null, pinTimer = 0;
    links.forEach(function (a) {
      var id = decodeURIComponent(a.getAttribute('href').slice(1));
      var el = document.getElementById(id);
      if (el) map[el.id] = a;
    });
    var ids = Object.keys(map);
    if (!ids.length) return;
    function setCurrent(cur) {
      links.forEach(function (a) {
        if (cur && a === map[cur]) a.setAttribute('aria-current', 'location');
        else a.removeAttribute('aria-current');
      });
    }
    links.forEach(function (a) {
      a.addEventListener('click', function () {
        var id = decodeURIComponent(a.getAttribute('href').slice(1));
        if (!map[id]) return;
        pinnedId = id;
        setCurrent(id);
        clearTimeout(pinTimer);
        pinTimer = setTimeout(function () { pinnedId = null; }, 450);
      });
    });
    if (!('IntersectionObserver' in window)) return;
    function mark() {
      if (pinnedId) { setCurrent(pinnedId); return; }
      var cur = null;
      ids.forEach(function (id) { if (seen[id]) cur = cur || id; });
      if (!cur) {
        var threshold = 92;
        for (var i = 0; i < ids.length; i++) {
          var el = document.getElementById(ids[i]);
          if (el && el.getBoundingClientRect().top <= threshold) cur = ids[i];
        }
      }
      setCurrent(cur);
    }
    var spy = new IntersectionObserver(function (es) {
      es.forEach(function (e) { seen[e.target.id] = e.isIntersecting; });
      mark();
    }, { rootMargin: '-76px 0px -65% 0px' });
    ids.forEach(function (id) { spy.observe(document.getElementById(id)); });
  });

  // 菜单：点菜单外或按 Esc 关闭
  var menu = document.querySelector('details.menu');
  if (menu) {
    document.addEventListener('click', function (e) { if (menu.open && !menu.contains(e.target)) menu.open = false; });
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && menu.open) menu.open = false; });
  }
})();
