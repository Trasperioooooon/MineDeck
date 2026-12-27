/* MineDeck 官网全站脚本。全部是增强：关掉 JS 时阅读、下载、导航和系统深浅色都不受影响。 */
(function () {
  var doc = document.documentElement;
  // head 里的内联脚本已经加过 js。它没跑成时在这里补上，另记 js-late：这时首页的开场已经在播，日志不能再多等（motion.css）
  if (!doc.classList.contains('js')) doc.classList.add('js', 'js-late');
  var still = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
  var $$ = function (s, root) { return [].slice.call((root || document).querySelectorAll(s)); };

  // 语言：点切换时记住；之后打开另一种语言的页面时，按记住的语言跳一次（每个标签页一次）
  var KEY = 'md-lang', pageLang = doc.getAttribute('data-lang');
  // 404 共用一个文件。先选整页语言，再给实际显示的菜单、主题按钮等绑定事件。
  var nfEn = document.querySelector('template[data-nf-en]');
  if (nfEn) {
    var pref;
    try { pref = localStorage.getItem(KEY); } catch (e) {}
    if (pref !== 'en' && pref !== 'zh') pref = /^zh/i.test(navigator.language || 'zh') ? 'zh' : 'en';
    pageLang = /^\/en(?:\/|$)/.test(location.pathname) ? 'en' : pref;
    $$('[data-nf]').forEach(function (s) { s.hidden = s.getAttribute('data-nf') !== pageLang; });
    if (pageLang === 'en') {
      doc.lang = 'en';
      doc.dataset.lang = 'en';
      document.title = nfEn.dataset.title;
      document.querySelector('meta[name=description]').content = nfEn.dataset.desc;
      document.querySelector('meta[property="og:title"]').content = document.title;
      document.querySelector('meta[property="og:description"]').content = nfEn.dataset.desc;
      document.querySelector('meta[property="og:locale"]').content = 'en_US';
      document.querySelector('.skip').textContent = nfEn.dataset.skip;
      document.querySelector('.nf-art').setAttribute('aria-label', nfEn.dataset.art);
      var nfLive = document.getElementById('md-live');
      nfLive.dataset.ok = nfEn.dataset.ok;
      nfLive.dataset.fail = nfEn.dataset.fail;
      ['.site-header', 'footer'].forEach(function (sel) {
        document.querySelector(sel).replaceWith(nfEn.content.querySelector(sel));
      });
    }
    nfEn.remove();
  }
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
        btn.classList.add('is-live'); // 点过以后，换上来的图标才弹一下（motion.css）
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

  // 热力图默认显示最近几周
  $$('.cal-scroll').forEach(function (c) { c.scrollLeft = c.scrollWidth; });

  // 复制。按钮里的像素勾逐格画出（motion.css）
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
    // 复制不了：把截短的文字换成全文并选中，剩下按 Ctrl+C
    function expose() {
      var code = btn && btn.previousElementSibling;
      if (!code || code.tagName !== 'CODE') return;
      code.classList.add('is-open');
      getSelection().selectAllChildren(code.querySelector('.cp-full') || code);
    }
    function fallback() {
      var ta = document.createElement('textarea'); ta.value = text; ta.setAttribute('readonly', ''); ta.style.position = 'fixed'; ta.style.opacity = '0';
      document.body.appendChild(ta); ta.select();
      var ok = false; try { ok = document.execCommand('copy'); } catch (e) {}
      document.body.removeChild(ta); if (ok) done(); else { say('fail'); expose(); } return ok;
    }
  };
  $$('[data-copy]').forEach(function (b) {
    b.addEventListener('click', function () { window.mdCopy(b.getAttribute('data-copy'), b); });
  });

  // 首页首屏的开场是纯 CSS 的，打开页面就播。标签页在后台打开时先按住，等看到了再从头播
  var hero = document.querySelector('.home-hero');
  if (hero && document.hidden && !still) {
    hero.classList.add('is-held');
    document.addEventListener('visibilitychange', function show() {
      if (document.hidden) return;
      document.removeEventListener('visibilitychange', show);
      hero.classList.remove('is-held');
      catchUp(); // 动画是新建的，图早就到了，不用再等一遍
    });
  }

  // 首屏的日志是一张图，图还没到时播了也看不见。motion.css 让日志和上沿的两个小人多等一会儿（--motion-wait）再播；
  // 图到了，就在这里把这三条动画一起往前拨：图一到就播，但不早于原来排在四步后面的时刻。
  // 到点了图还没来，动画已经自己播了：这里什么都不做，图后来到了也不重播
  var logImg = hero && !still && hero.querySelector('.log img'), caught;
  function catchUp() {
    if (!logImg || !logImg.complete || !logImg.getAnimations) return;
    var own = function (el, name) { return el.getAnimations().filter(function (a) { return a.animationName === name; })[0]; };
    var log = own(logImg, 'md-log');
    if (!log || log === caught || !log.effect) return;
    // delay 里多等的那一段 = delay 减去日志原来的时刻（--log-base，按秒写，只在电脑的宽度下有）。最多拨掉这一段，也不拨过日志的起点
    var delay = log.effect.getComputedTiming().delay, base = parseFloat(getComputedStyle(hero).getPropertyValue('--log-base')) * 1000;
    var by = Math.min(delay - base, delay - (log.currentTime || 0));
    if (!(by > 1)) return; // 没有多等（窄屏、换过起点）或者已经开始了
    caught = log;
    [log].concat($$('.pal', logImg.closest('.log')).map(function (p) { return own(p, 'md-peek'); })).forEach(function (a) {
      if (a) a.currentTime = (a.currentTime || 0) + by;
    });
  }
  if (logImg) {
    logImg.addEventListener('load', catchUp); logImg.addEventListener('error', catchUp);
    // 窗口从窄拉宽、平板从竖屏转到横屏时，电脑宽度下的这几条动画是新建的，图早就到了，同样不用再等
    window.addEventListener('resize', catchUp);
    catchUp();
  }

  // 进入视口才播一次的动画（进服清单、报错横幅、卡片、热力图，窄屏上还有控制台日志）。减少动效时直接给最终状态
  var targets = $$('[data-anim]');
  if (still || !('IntersectionObserver' in window)) targets.forEach(function (el) { el.classList.add('is-in'); });
  else {
    // 触发条件是「上沿进到视口下边往上一小段的地方」，不按露出的比例算：
    // 页面放大到 400% 时，四张卡片这样的块比视口高好几倍，永远露不到两成，按比例触发就会一直藏着。
    // 这一小段写成像素（最多 72，视口很矮时取一成二）：百分比在规范里是按宽度算的，又宽又矮的窗口里会把观察范围挤没
    var edge = Math.round(Math.min(72, window.innerHeight * 0.12));
    var io = new IntersectionObserver(function (es) {
      es.forEach(function (e) {
        if (!e.isIntersecting) return;
        io.unobserve(e.target); e.target.classList.add('is-in');
      });
    }, { rootMargin: '0px 0px -' + edge + 'px 0px', threshold: 0 });
    targets.forEach(function (el) { el.classList.add('will-anim'); io.observe(el); });
  }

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
  function legacy() {
    $$('[data-legacy]').forEach(function (el) {
      var to; try { to = JSON.parse(el.getAttribute('data-legacy'))[decodeURIComponent(location.hash.slice(1))]; } catch (e) {}
      if (to) location.replace(to);
    });
  }
  legacy();
  window.addEventListener('hashchange', legacy);

  // 下载页换系统：网址跟着换，复制网址、切换语言时还在同一边
  $$('input[name=os]').forEach(function (r) {
    r.addEventListener('change', function () {
      try { history.replaceState(null, '', location.pathname + location.search + (r.value === 'linux' ? '#linux' : '')); } catch (e) {}
    });
  });

  // 换起点、换网络、换系统、换架构：给所在的块加上 is-live，之后换上来的内容才有过渡（motion.css）。第一次打开不加，免得一进页面就动
  // 首页另外记下是从哪个起点换过来的（data-from）：第一步只在换到、换离云服务器时才不一样
  var lastStart = (document.querySelector('input[name=start]:checked') || {}).value || '';
  [['start', '.home-hero'], ['net', '.friends'], ['os', '.dl-page'], ['arch', '.dl-main']].forEach(function (p) {
    $$('input[name=' + p[0] + ']').forEach(function (r) {
      r.addEventListener('change', function () {
        var box = r.closest(p[1]);
        if (!box) return;
        if (p[0] === 'start') { box.setAttribute('data-from', lastStart); lastStart = r.value; }
        // 进服清单滚到以后再换网络，联机地址那一行才重新打勾；滚到以前换的，留给清单出现时按顺序打
        if (p[0] === 'net') { var ck = box.querySelector('.checklist'); box.classList.toggle('is-reticking', !!ck && ck.classList.contains('is-in')); }
        box.classList.add('is-live');
      });
    });
  });

  // 功能页的示意图：所在的折叠展开时先停在第一帧（is-cued，动画暂停），等图大半进了视口、折叠的内容也到位了再放开；
  // 展开时它常常还有一截在屏幕下面，不等的话就在看不见的地方播完了。点「重播」再播一遍。
  // 减少动效时不播也不停在第一帧，画面本来就是最终帧
  $$('.art-fig').forEach(function (fig) {
    var art = fig.querySelector('.art'), btn = fig.querySelector('[data-replay]'), fold = fig.closest('details'), seen = null, wait = 0;
    if (!art) return;
    // 每次都现查系统设置：打开页面以后才开关「减少动态效果」也算数。按钮在那种设置下由样式藏起来
    function calm() { return !!(window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches); }
    function restart(cued) { art.classList.remove('is-playing', 'is-cued'); void art.getBoundingClientRect(); art.classList.add('is-playing'); if (cued) art.classList.add('is-cued'); }
    function play() { if (!calm()) restart(false); }
    function disarm() { if (seen) { seen.disconnect(); seen = null; } clearTimeout(wait); }
    function arm() {
      disarm();
      if (calm()) return;
      if (!('IntersectionObserver' in window)) { play(); return; }
      restart(true);
      // 每 2% 报一次：图比视口高时，能露出的最多只比要求高四分之一，档位太稀会正好落在两档之间，再也等不到回调
      var steps = []; for (var i = 0; i <= 50; i++) steps.push(i / 50);
      seen = new IntersectionObserver(function (es) {
        // 要露出六成才算；视口比图还矮时（页面放大很多倍，或者等的时候窗口被拖矮了）六成够不着，
        // 按视口现在能装下的比例降低要求。每次回调现算，所以观察的是一串比例而不是一个
        var need = Math.min(0.6, 0.8 * window.innerHeight / Math.max(1, art.getBoundingClientRect().height));
        var on = es[es.length - 1].intersectionRatio >= need;
        clearTimeout(wait); wait = 0;
        // 等 0.2 秒让折叠的内容先到位；这期间又滚走了就不播，接着等
        if (on) wait = setTimeout(function () { disarm(); art.classList.remove('is-cued'); }, 200);
      }, { threshold: steps });
      seen.observe(art);
    }
    if (btn) btn.addEventListener('click', function () { disarm(); play(); });
    if (fold) fold.addEventListener('toggle', function () {
      if (fold.open) arm();
      else { disarm(); art.classList.remove('is-playing', 'is-cued'); }
    });
  });

  // 点了下载以后页面不跳走：给出另一个来源，草皮下的第一步标成当前步。页面不知道下载有没有真的开始，不说「已开始」
  $$('[data-dl]').forEach(function (a) {
    a.addEventListener('click', function () {
      $$('[data-dl-note]').forEach(function (n) { n.hidden = n.getAttribute('data-dl-note') !== a.getAttribute('data-dl'); });
      var step = document.querySelector('[data-os=windows] .path-steps li');
      if (step) step.setAttribute('aria-current', 'step');
    });
  });

  // 版本详情页：手机端选择版本即跳转
  $$('form[data-jump] select').forEach(function (s) {
    s.addEventListener('change', function () { location.href = s.value; });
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
      // 分层目录（功能页）的各组一行挨一行，上一行总还露着一点，改用最后一个越过顶栏的，标到具体的组
      var tree = toc.classList.contains('is-tree');
      if (!tree) ids.forEach(function (id) { if (seen[id]) cur = cur || id; });
      if (!cur) {
        var threshold = 92;
        for (var i = 0; i < ids.length; i++) {
          var el = document.getElementById(ids[i]);
          if (el && el.getBoundingClientRect().top <= threshold) cur = ids[i];
        }
      }
      if (!cur && tree && seen[ids[0]]) cur = ids[0];
      setCurrent(cur);
    }
    var spy = new IntersectionObserver(function (es) {
      es.forEach(function (e) { seen[e.target.id] = e.isIntersecting; });
      mark();
    }, { rootMargin: '-76px 0px -65% 0px' });
    ids.forEach(function (id) { spy.observe(document.getElementById(id)); });
    // 分层目录看的是标题越过顶栏的位置，长的一组展开以后不会有进出视口的事件，滚动时再判断一次
    if (toc.classList.contains('is-tree')) {
      var queued = false;
      window.addEventListener('scroll', function () {
        if (queued) return;
        queued = true;
        requestAnimationFrame(function () { queued = false; mark(); });
      }, { passive: true });
    }
  });

  // 菜单：点菜单外或按 Esc 关闭
  var menu = document.querySelector('details.menu');
  if (menu) {
    document.addEventListener('click', function (e) { if (menu.open && !menu.contains(e.target)) menu.open = false; });
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && menu.open) menu.open = false; });
  }
})();
