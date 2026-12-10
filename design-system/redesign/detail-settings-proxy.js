// 服务器详情页 →「设置 → 代理配置」草图（2026-12-09，等作者看过再改 internal/web/ui/next/ 里的程序）。
// 外壳：detail.html 里代理端的设置子页多了「代理配置」。地址 ?kind=proxy&tab=settings&sub=proxy
// 几种样子用 &px= ：
//   （不写）本机打开 velocity.toml，编辑区是深色底、浅色字
//   remote  远程管理：forwarding.secret 不出原文，只有「换成新的」
//   missing 还没有这份文件
//   error   这一份读不出来，文件列表还在
// 说明性的话放在悬停里，不铺在页上。保存条的字是「保存」。恢复上一份先确认。
(() => {
  window.DETAIL_TABS = window.DETAIL_TABS || {};
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const FILES = [
    ["velocity.toml", "监听地址、后端列表、转发方式。多数项保存后要重启才读。"],
    ["forwarding.secret", "整份都是转发密钥，要和每台子服对上。"],
    ["ViaVersion/config.yml", "插件文件夹里直接放着的文本配置。再深一层这里不列。"],
  ];
  const SAMPLE = `bind = "0.0.0.0:25577"\nmotd = "大厅"\nplayer-info-forwarding-mode = "modern"\n\n[servers]\nlobby = "127.0.0.1:25566"\n`;

  function html() {
    return `<div class="px" id="px"></div>`;
  }

  function mount(ctx) {
    const mode = ctx.QS.get("px") || "edit";
    const remote = mode === "remote";
    const root = ctx.$("#px");
    const cur = remote ? "forwarding.secret" : "velocity.toml";
    const chips = FILES.map(([name, tip]) =>
      `<button type="button" class="px-chip${name === cur ? " on" : ""}" title="${esc(tip)}">${esc(name)}</button>`).join("");
    let body;
    if (mode === "missing") {
      body = `<div class="px-empty"><b>还没有 velocity.toml</b><span>第一次启动以后才会生成。</span></div>`;
    } else if (mode === "error") {
      body = `<div class="px-empty"><b>这份配置读不出来</b><span>文件太大，或路径指到了服务器文件夹外面。可以换左边另一份。</span></div>`;
    } else if (remote) {
      body = `<p class="px-hint">看不到现在的密钥，只能整份换成新的。</p>`
        + `<input class="px-new" placeholder="输入新的转发密钥" aria-label="新的转发密钥" spellcheck="false" autocomplete="off">`;
    } else {
      body = `<textarea class="px-ed" spellcheck="false" wrap="off" aria-label="velocity.toml">${esc(SAMPLE)}</textarea>`;
    }
    root.innerHTML = `<div class="px-files" title="只列主配置，和插件文件夹里直接放着的文本。不能上传、删除，也不能浏览整个文件夹。">${chips}</div>`
      + `<div class="px-box">${body}`
      + `<div class="px-acts"><button type="button" class="px-undo" title="会用上次保存前的备份盖掉现在的内容。现在这份会另存，但不会变成下一次恢复的目标。">恢复上一份</button></div></div>`
      + `<div class="px-bar"><span></span><span class="px-sp"></span><button type="button" class="px-save" disabled>保存</button></div>`;
    root.querySelector(".px-undo").onclick = () => {
      const ok = window.confirm("恢复上一份？现在磁盘上的内容会被盖掉。当前这份会另存，但不能靠再点一次找回来。");
      if (ok) root.querySelector(".px-bar span").textContent = "已另存当前内容，并恢复上一份";
    };
  }

  window.DETAIL_TABS["settings/proxy"] = { html, mount };
})();
