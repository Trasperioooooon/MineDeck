/* 更新日志列表：渠道筛选，写进 ?channel=（兼容旧的 ?type=）。无 JS 时显示全部。 */
(function () {
  var list = document.getElementById('releases');
  if (!list) return;
  var entries = [].slice.call(list.querySelectorAll('.entry'));
  var groups = [].slice.call(list.querySelectorAll('[data-group]'));
  var none = document.getElementById('no-releases');
  var buttons = [].slice.call(document.querySelectorAll('button[data-type]'));
  function current() {
    var m = /[?&](?:channel|type)=(stable|beta)/.exec(location.search);
    return m ? m[1] : 'all';
  }
  // fresh 为真时，给这一次新露出来的行标上 is-new，它们才有出现的动画（motion.css）；本来就在的行不动
  function apply(type, fresh) {
    entries.forEach(function (e) {
      var hide = !(type === 'all' || e.getAttribute('data-type') === type), was = e.classList.contains('is-hidden');
      e.classList.toggle('is-hidden', hide);
      e.classList.toggle('is-new', !!fresh && was && !hide);
    });
    var left = 0;
    groups.forEach(function (g) {
      var empty = !g.querySelector('.entry:not(.is-hidden)');
      if (!empty) left++;
      g.classList.toggle('is-hidden', empty);
      // 整个系列都被筛掉时，上面跳过去的链接也收起
      var a = document.querySelector('.series a[href="#' + g.id + '"]');
      if (a) a.classList.toggle('is-hidden', empty);
    });
    none.hidden = left > 0;
    buttons.forEach(function (b) { if (b.hasAttribute('aria-pressed')) b.setAttribute('aria-pressed', String(b.getAttribute('data-type') === type)); });
  }
  buttons.forEach(function (b) {
    b.addEventListener('click', function () {
      var t = b.getAttribute('data-type');
      try { history.replaceState(null, '', location.pathname + (t === 'all' ? '' : '?channel=' + t) + location.hash); } catch (e) {}
      apply(t, true);
    });
  });
  // 外来链接指到被筛掉的版本：先切回「全部」，不然点了没有反应
  function reveal() {
    var id; try { id = decodeURIComponent(location.hash.slice(1)); } catch (e) { return; }
    var target = id && document.getElementById(id);
    if (!target || !target.closest('.is-hidden')) return;
    try { history.replaceState(null, '', location.pathname + location.hash); } catch (e) {}
    apply('all');
    target.scrollIntoView();
  }
  apply(current());
  reveal();
  window.addEventListener('hashchange', reveal);
  // 点的就是当前锚点时不会有 hashchange
  document.addEventListener('click', function (e) {
    var a = e.target.closest && e.target.closest('a[href^="#"]');
    if (a && a.getAttribute('href') === location.hash) reveal();
  });
})();
