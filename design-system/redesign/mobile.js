KIT_READY.then(() => {
  // 三个预览各有独立的示例状态。操作只改草图，不访问设备、剪贴板或相机。
  const $ = s => document.querySelector(s);
  // 分享和回退使用手机常见的线形符号。其余图标从现有图标表读取。
  const icon = (name, cls) => {
    if (name !== "share") return KIT.icon(name === "arrowLeft" ? "chevronLeft" : name, cls);
    return '<svg class="ico" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5.4 4.1 8 1.5l2.6 2.6M8 1.5v8M5 6.5H3.6a.9.9 0 0 0-.9.9v6a.9.9 0 0 0 .9.9h8.8a.9.9 0 0 0 .9-.9v-6a.9.9 0 0 0-.9-.9H11"/></svg>';
  };
  const mark = `<div class="mark">${MDWordmark.svg({ cell: 3 })}</div>`;
  // 本机开服的独立评审页复用第二版草图的导航、服务器卡片、控制台和操作表。
  const study = window.MDLocalStudy;
  const modes = study?.modes ?? {
    manage: [["服务器", "home"], ["概览", "overview"], ["控制台", "console"]],
    connect: [["开服机", "hosts"], ["局域网", "lan"], ["云服务器", "cloud"]],
    local: [["开服设置", "local"], ["运行中", "overview"], ["备份", "backup"]],
  };
  const devices = [
    ["monitor", "家里的电脑", "局域网"],
    ["cloud", "云服务器", "HTTPS"],
    ["phone", "这台手机", study ? "Android" : "实验功能"],
  ];
  const sample = [
    ["松林生存服", "vanilla", "Vanilla", "1.21.11", 0, 3, "2:16:08"],
    ["红石试验场", "fabric", "Fabric", "1.21.8", 0, 0, ""],
    ["云上群岛", "paper", "Paper", "1.21.11", 1, 2, "5:38:21"],
    ["口袋小镇", "paper", "Paper", "1.21.11", 2, 1, "0:21:03"],
  ];
  const visitors = ["Spruce_7", "Mica_2", "StoneCat"];
  const esc = text => String(text).replaceAll("&", "&amp;").replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;").replaceAll('"', "&quot;");
  const btn = (action, body, cls = "btn", attrs = "") =>
    `<button type="button" class="${cls}" data-act="${action}" ${attrs}>${body}</button>`;
  const ib = (action, name, alt, cls = "") => btn(action, icon(name), cls, `aria-label="${alt}"`);
  const nav = (items, selected, cls = "segments") =>
    `<nav class="${cls}" style="--count:${items.length};--index:${items.findIndex(([id]) => id === selected)}">${items.map(([id, text, glyph]) =>
      btn(id, (glyph ? icon(glyph) : "") + text, "", `aria-pressed="${id === selected}"`)).join("")}</nav>`;
  const tap = (action, glyph, title, detail = "") =>
    btn(action, `${icon(glyph)}<span class="grow">${title}</span><small>${detail}</small>${icon("chevronRight")}`, "tap");
  const slot = (glyph, title, detail) =>
    `<div class="flex slot">${icon(glyph)}<span class="grow">${title}</span><small>${detail}</small></div>`;
  const label = (title, text) => `<div class="label"><span>${title}</span><span class="value">${text}</span></div>`;
  const group = (glyph, title, note = "") => `<div class="group">${icon(glyph)}<span class="grow">${title}</span><small>${note}</small></div>`;
  const pair = (a, b) => `<div class="actions">${a}${b}</div>`;
  const head = (title, back = "", right = "", sub = "") =>
    `<div class="top ${back ? "" : "left"}">${back ? ib(back, "arrowLeft", "返回") : ""}<h2>${title}${sub ? `<small>${sub}</small>` : ""}</h2>${right || '<span class="spacer"></span>'}</div>`;
  const scroll = body => `<div class="scroll">${body}</div>`;
  const status = (text, kind = "good") => `<span class="status ${kind}"><i></i>${text}</span>`;
  const panel = (body, cls = "") => `<section class="panel ${cls}">${body}</section>`;
  const dock = view => nav([["home", "服务器", "server"], ["hosts", "开服机", "monitor"], ["settings", "设置", "gear"]], view, "dock");

  function device(start, caption) {
    const phone = $("#device").content.firstElementChild.cloneNode(true);
    KIT.hydrate(phone);
    const screen = phone.querySelector(".screen");
    const servers = sample.map(([name, core, type, version, host, count, time]) =>
      ({ name, core, type, version, host, count, time, list: ["SnowSeed"], logs: [], backedUp: false }));
    const preset = study?.initial(start, servers);
    let view = preset?.view ?? start, id = study || scene === "local" ? 3 : 0, ssh = false, scanned = false;
    let hosts = preset?.empty ? [false, false] : [true, true], cloudMethod = "HTTPS";
    let offline = false, active = preset?.created ?? (scene === "local" && view !== "local"), memory = 2;
    let temporary = false, wait = false, trigger;
    const sections = ["home", "hosts", "settings"];
    const details = ["overview", "console", "players", "backup"];
    let tab = ["lan", "cloud", "local"].includes(view) ? "hosts" : "home";
    const stacks = { home: { view: "home" }, hosts: { view: "hosts" }, settings: { view: "settings" } };
    const commandDraft = new Map();
    const address = host => host === 1 ? "play.example:25565" : "192.168.x.x:25565";
    const selected = () => servers[id];
    const groupHost = i => i === 1 ? group("cloud", "云服务器", cloudMethod) : group(...devices[i]);
    const badge = s => s.time ? status("运行中") : status("已停止", "off");
    const cover = (s, action) => {
      const name = action ? s.name : s.type;
      const subtitle = action ? s.type + " " + s.version : s.version;
      const attrs = `style="--tone:var(--cover-${s.core})"`;
      const body = `<span class="avatar">${MDPixel16.svg(s.core)}</span>
        <span class="grow cut"><b class="cut">${name}</b><span class="version">${subtitle}</span></span>` +
        badge(s) + (action ? icon("chevronRight") : "");
      return action ? btn(action, body, "cover", attrs) : `<div class="cover" ${attrs}>${body}</div>`;
    };
    function card(n) {
      const s = servers[n];
      const info = s.time
        ? `<span class="key">${icon("player")}${s.count} / ${s.limit || 12}</span><span class="key mono">${icon("clock")}${s.time}</span>`
        : `<span class="key muted">${icon("clock")}上次启动 · ${s.last || "昨天"}</span>`;
      const key = s.time ? btn("log-" + n, icon("console") + "控制台", "ghost")
        : btn("start-" + n, icon("play") + "启动", "btn primary");
      return panel(cover(s, "open-" + n) + `<div class="summary">${info}${key}</div>`, "server-card");
    }
    const broken = () => panel(`<div class="notice">连接已断开，服务器状态未知</div>${btn("retry", icon("refresh") + "重新连接")}`);
    function home() {
      const none = !hosts.some(Boolean) && !active;
      const welcome = localUI?.welcome(mark) ?? `<div class="vbox center empty">${mark}<h2>添加开服机</h2>
        ${btn("lan", icon("wifi") + "连接局域网", "btn primary full")}
        ${btn("cloud", icon("cloud") + "连接云服务器", "ghost")}</div>`;
      return head("服务器", "", none ? "" : ib("add", "plus", "添加开服机")) + scroll(none ? welcome :
        (study && active ? groupHost(2) + card(3) : "") +
        (hosts[0] ? groupHost(0) + (offline ? broken() : study ? card(1) : card(0) + card(1)) : "") +
        (hosts[1] ? groupHost(1) + card(2) : "") + (!study && active ? groupHost(2) + card(3) : ""));
    }
    function computerList() {
      return head("家里的电脑", "back", ib("reload", "refresh", "刷新状态")) +
        scroll(offline ? broken() : group("wifi", "局域网") + (study ? "" : card(0)) + card(1));
    }
    function hostList() {
      const saved = (study && active ? tap("open-3", "phone", "这台手机", servers[3].name) : "") +
        (hosts[0] ? tap("computer", "monitor", "家里的电脑", offline ? "连接已断开" : "局域网") : "") +
        (hosts[1] ? tap("open-2", "cloud", "云服务器", cloudMethod) : "") +
        (!study && active ? tap("open-3", "phone", "这台手机", "实验功能") : "");
      return head("开服机", "", ib("add", "plus", "添加开服机")) +
        scroll((saved ? group("link", "已添加") + panel(saved) : "") +
          group("plus", study ? "添加开服机" : "添加连接") + panel(
            (study && !active ? localUI.entry() : "") + tap("lan", "wifi", "局域网", "扫码或填地址") +
            tap("cloud", "cloud", "云服务器", "HTTPS / SSH")) +
          (scene === "local" && !active ? panel(tap("local", "phone", "用手机开服", "实验功能")) : ""));
    }
    function toggle(action, glyph, title, on) {
      return `<div class="slot">${icon(glyph)}<span class="grow">${title}</span>${btn(action, "<i></i>", "switch",
        `aria-label="${title}" role="switch" aria-checked="${on}"`)}</div>`;
    }
    function settings() {
      return head("设置") + scroll(group("palette", "外观") + panel(
        toggle("theme", "moon", "深色模式", root.dataset.theme === "dark") +
        tap("scheme", "palette", "配色方案", schemes[root.dataset.scheme])) +
        group("textSize", "辅助功能") + panel(
        toggle("bigger", "textSize", "放大文字", root.hasAttribute("data-large")) +
        toggle("glass", "sun", "降低透明度", root.hasAttribute("data-solid"))) +
        group("play", "草图演示") + panel(tap("empty", "plus", "首次使用") +
        (hosts[0] ? tap("drop", "wifi", offline ? "恢复局域网" : "模拟断线") : "")) +
        `<p class="hint">交互草图使用独立的示例数据。重置后清除本次操作。</p>`);
    }
    function logLines(s, mini = false) {
      const startTime = ["07:25", "03:18", "09:20"][s.host];
      const lines = s.logsOnly ? s.logs : [
        startTime + ":00  Starting minecraft server version " + s.version,
        startTime + ":01  Loading properties",
        startTime + ":02  Default game type: SURVIVAL",
        startTime + ':03  Preparing level "world"',
        startTime + ":04  Preparing spawn area: 86%",
        startTime + ':06  Done (5.641s)! For help, type "help"',
        ...visitors.slice(0, s.count).map((p, i) => "09:39:2" + i + "  " + p + " joined the game"),
        ...(s.count ? ["09:40:35  <Spruce_7> 出发去雪山吧"] : []),
        "09:41:03  Saving the game…",
        "09:41:04  Saved the game",
        ...s.logs,
      ];
      return (mini ? lines.slice(-3) : lines).map(l => {
        const text = esc(l);
        if (l.startsWith(">")) return `<p><b>${text}</b></p>`;
        if (/^\d\d:/.test(l)) {
          const body = text.slice(10);
          return `<p><time>${l.slice(0, 8)}</time>  ${/Done|joined|Saved/.test(l) ? `<b>${body}</b>` : body}</p>`;
        }
        return `<p>${text}</p>`;
      }).join("");
    }
    function overview(s) {
      const size = s.host === 2 ? memory : 4;
      const data = [["在线玩家", s.time ? s.count + " / " + (s.limit || 12) : "—"], ["运行时长", s.time || "—"], ["内存上限", size + " GB"]];
      const metrics = `<div class="metrics">${data.map(([k, v]) => `<div><small>${k}</small><b>${v}</b></div>`).join("")}</div>`;
      const controls = s.time ? pair(btn("restart", icon("refresh") + "重启"), btn("stop", icon("stop") + "停止", "btn del"))
        : btn("start-" + id, icon("play") + "启动服务器", "btn primary");
      const addr = s.time ? panel(`<div class="flex address">
        <div class="grow"><small>${s.host === 1 ? "公网联机 · 未验证" : "局域网联机地址"}</small><code>${address(s.host)}</code></div>
        ${ib("copy", "copy", "复制联机地址")}${ib("share", "share", "分享联机地址", "round")}</div>`) : "";
      const summary = panel(cover(s) + (localUI && s.host === 2 && !s.time ? "" : metrics) + controls, "overview") + addr;
      if (localUI && s.host === 2) return localUI.overview(summary, logLines(s, true));
      return scroll(summary +
        panel(tap("console", "console", "控制台") + `<div class="log mini">${logLines(s, true)}</div>`, "snippet") +
        (s.host === 2 ? `<p class="hint">实验功能 · 退出运行环境会中断开服。</p>` : ""));
    }
    function terminal(s) {
      return `<section class="panel terminal"><div class="row summary"><b class="flex">${icon("console")}控制台</b>${badge(s)}</div>
        <div class="log" tabindex="0" aria-label="控制台日志">${logLines(s)}</div>
        <div class="prompt"><input class="field mono" value="${esc(commandDraft.get(id) || "")}" aria-label="控制台命令" placeholder="${s.time ? "输入命令" : "服务器已停止"}" autocomplete="off" maxlength="200" ${s.time ? "" : "disabled"}>
        ${btn("command", icon("arrowUp"), "round primary", 'aria-label="发送命令" disabled')}</div></section>`;
    }
    function players(s) {
      const online = visitors.slice(0, s.count).map(name => slot("player", name, "")).join("");
      return scroll(group("player", "在线玩家", s.count + " 人") + (online ? panel(online) : '<p class="hint">暂无在线玩家</p>') +
        group("list", "白名单") + panel(s.list.map(name => slot("shield", esc(name), "")).join("") +
        `<div class="prompt"><input class="field" aria-label="玩家名" maxlength="16" placeholder="玩家名" autocomplete="off">${ib("whitelist", "plus", "加入白名单", "round primary")}</div><div class="error" role="alert"></div>`));
    }
    function backup(s) {
      if (localUI && s.host === 2) return localUI.world();
      return scroll(group("archive", "世界与备份") + panel(
        (s.backedUp ? slot("archive", "今天 09:41", "手动") : "") + slot("archive", "今天 08:20", "定时") +
        slot("archive", "昨天 20:20", "定时") + slot("archive", "昨天 15:32", "手动") +
        btn("createBackup", icon("save") + (s.backedUp ? "已备份" : "立即备份"), "btn primary", s.backedUp ? "disabled" : "")) +
        (s.host === 2 ? panel(tap("export", "share", "导出存档")) : ""));
    }
    function detail() {
      const s = selected();
      const tabs = [["overview", "概览"], ["console", "控制台"], ["players", "玩家"], ["backup", study && s.host === 2 ? "存档" : "备份"]];
      return head(s.name, "back", ib("reload", "refresh", "刷新状态"), devices[s.host][1]) +
        (offline && s.host === 0 ? broken() :
          nav(tabs, view) + ({ overview, console: terminal, players, backup })[view](s));
    }

    function connect() {
      const lan = view === "lan";
      const method = lan ? btn("scan", icon("camera") + (scanned ? "重新扫码" : "扫描二维码"), "btn full scan")
        : nav([["https", "HTTPS"], ["ssh", "SSH 通道"]], ssh ? "ssh" : "https");
      const origin = lan ? "http://192.168.x.x:27333" : "https://panel.example";
      const fields = !lan && ssh ? label("SSH 主机", "cloud.example") + label("端口", "22") +
        label("SSH 用户", "示例用户") + label("身份验证", "SSH 密钥") :
        label(scanned && lan ? "扫码所得地址" : "管理地址", origin) + label("访问密码", "••••••••••••");
      const note = lan ? "HTTP 未加密。仅在可信局域网内连接。" : ssh
        ? "仅连接已安装 MineDeck 的 Linux 主机。" : "使用云服务器上的 MineDeck 管理网址。";
      return head(lan ? "局域网" : "云服务器", "back") + scroll(
        (lan ? `<p class="hint">电脑端「设置 → 手机远程管理」</p>` : "") + method +
        panel(fields, "form") + `<p class="${lan ? "notice" : "hint"}">${note}</p>` +
        btn("connect", "连接", "btn primary full") +
        '<p class="hint">示例表单 · 不采集凭据</p>');
    }
    function local() {
      return head("用手机开服", "back") + scroll(
        group("phone", "这台手机", "Android · 实验功能") +
        panel(`<div class="cover" style="--tone:var(--cover-paper)"><span class="avatar">${MDPixel16.svg("paper")}</span>
          <div class="grow"><b>口袋小镇</b><code>Paper · 1.21.11</code></div></div>` +
          slot("coffee", "运行环境", "Java 21") + slot("wifi", "联机范围", "局域网") +
          `<div class="col">内存上限${nav([1, 2, 3].map(n => ["mem-" + n, n + " GB"]), "mem-" + memory)}</div>`) +
        `<div class="notice">熄屏或过热可能中断开服。请定期备份存档。</div>` +
        panel(`<div class="flex eula"><span class="grow">同意 Minecraft EULA</span>${btn("eula", "<i></i>", "switch",
          'aria-label="模拟同意 Minecraft EULA" role="switch" aria-checked="' + temporary + '"')}</div>
          <div class="error" role="alert"></div>` +
          btn("create", icon("play") + "模拟开服", temporary ? "btn primary" : "btn")));
    }
    const get = sel => phone.querySelector(sel);
    const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
    function render(next = view, motion = "") {
      const previous = view;
      const old = get(".page");
      if (old && next !== previous && details.includes(next) && details.includes(previous)) motion ||= "segment";
      view = next;
      const page = ({ home, hosts: hostList, lan: connect, cloud: connect, local, settings, computer: computerList })[view] || detail;
      const custom = localUI?.page(view);
      screen.innerHTML = `<div class="page ${view}">${custom ?? page()}</div>${dock(tab)}`;
      const output = get(".terminal .log");
      if (output) {
        output.scrollTop = output.scrollHeight;
        get("[data-act=command]").disabled = !selected().time || !get("input").value.trim();
      }
      const area = get(".scroll");
      if (area) {
        area.onscroll = () => get(".page").classList.toggle("scrolled", area.scrollTop > 16);
        if (sections.includes(view)) area.scrollTop = stacks[tab].offset || 0;
      }
      roundMobile(phone);
      if (reduced() || !old) return;
      const slide = (node, dx) => node?.animate(
        [{ transform: `translateX(${dx}%)`, opacity: .3 }, { transform: "none", opacity: 1 }],
        { duration: 280, easing: "cubic-bezier(.22,.75,.2,1)" });
      if (motion === "segment") {
        const oldIndex = old.querySelector(".segments")?.style.getPropertyValue("--index");
        if (oldIndex) {
          const n = get(".segments");
          if (n) {
            const current = n.style.getPropertyValue("--index");
            n.style.setProperty("--index", oldIndex);
            n.getBoundingClientRect();
            n.style.setProperty("--index", current);
          }
        }
        get(".scroll, .terminal")?.animate([{ opacity: .3 }, { opacity: 1 }], { duration: 180 });
      }
      if (motion === "push" || motion === "back") slide(get(".page"), motion === "push" ? 65 : -25);
      if (motion === "tab") {
        const n = get(".dock");
        const next = n.style.getPropertyValue("--index");
        n.style.setProperty("--index", lastTab);
        n.getBoundingClientRect();
        n.style.setProperty("--index", next);
      }
    }
    let lastTab;
    function switchTab(next) {
      lastTab = sections.indexOf(tab);
      stacks[tab].view = view;
      stacks[tab].id = id;
      if (tab === next) {
        stacks[tab].offset = 0;
        return render(next, "back");
      }
      tab = next;
      const target = stacks[tab];
      id = target.id ?? id;
      render(target.view, "tab");
    }
    function loadPage(next, message) {
      wait = true;
      screen.innerHTML = `<div class="page" role="status">${head(message)}<div class="loading"></div><div class="loading"></div></div>`;
      setTimeout(() => { wait = false; render(next); }, 650);
    }
    function dialog(title, body, action = "", confirm = "", danger = false) {
      trigger = document.activeElement;
      screen.inert = true;
      const alert = action && !danger;
      const actionBtn = action ? btn(action, confirm, danger ? "danger" : "affirm") : "";
      const cancel = btn("close", action || title === "添加开服机" ? "取消" : "关闭", "dismiss");
      const words = `<h3>${title}</h3>${body}`;
      const content = alert ? `<div class="alert">${words}${pair(cancel, actionBtn)}</div>` :
        `<div class="sheet-body"><span class="grip"></span>${words}${actionBtn}</div>${cancel}`;
      phone.querySelector(".display").insertAdjacentHTML("beforeend",
        `<div class="scrim ${alert ? "middle" : ""}"><section class="sheet" role="dialog" aria-label="${title}">${content}</section></div>`);
      roundMobile(phone);
      get(".sheet [data-act=close]").focus({ preventScroll: true });
    }
    function close() {
      get(".scrim")?.remove();
      screen.inert = false;
      trigger?.focus({ preventScroll: true });
    }
    function act(action, target) {
      const s = selected(), field = get("input"), value = field?.value.trim();
      if (get(".scrim")) close();
      if (sections.includes(view)) stacks[tab].offset = get(".scroll")?.scrollTop || 0;
      if (localUI?.act(action, target)) return;
      if (sections.includes(action)) return switchTab(action);
      if (action.startsWith("open-") || action.startsWith("log-") || action.startsWith("start-")) {
        id = Number(action.split("-")[1]);
        if (action.startsWith("start-")) {
          selected().time = "0:00:01";
          selected().logsOnly = true;
          selected().logs = ["Starting server…", "Loading properties", "Done!"];
          return loadPage("overview", "启动中");
        }
        return render(action.startsWith("log-") ? "console" : "overview", "push");
      }
      if (action.startsWith("mem-")) {
        memory = Number(action.slice(4));
        target.parentElement.style.setProperty("--index", memory - 1);
        for (const b of screen.querySelectorAll(".segments button")) b.ariaPressed = String(b === target);
        return;
      }
      if (action.startsWith("choose-")) {
        root.dataset.scheme = action.slice(7);
        return appearance();
      }
      switch (action) {
        case "close": return;
        case "back": return render(tab === "hosts" && details.includes(view) && s.host === 0 ? "computer" : tab, "back");
        case "lan": case "cloud": case "local": return render(action, "push");
        case "bigger": $("#larger").click(); return;
        case "glass": root.toggleAttribute("data-solid"); return render();
        case "scheme":
          return dialog("配色方案", Object.entries(schemes).map(([key, name]) => btn("choose-" + key,
            `<span class="grow">${name}</span>${key === root.dataset.scheme ? icon("check") : ""}`, "tap")).join(""));
        case "theme": return toggleTheme();
        case "add": return dialog("添加开服机", (study && !active ? localUI.entry() : "") +
          tap("lan", "wifi", "局域网") + tap("cloud", "cloud", "云服务器"));
        case "computer": return render("computer", "push");
        case "empty": stacks.home.view = "home"; stacks.hosts.view = "hosts"; hosts = [false, false]; active = offline = false; return switchTab("home");
        case "drop": stacks.home.view = "home"; offline = !offline; return switchTab("home");
        case "retry": offline = false; return loadPage(view, "重新连接中");
        case "reload": return loadPage(view, "刷新中");
        case "https": case "ssh": ssh = action === "ssh"; return render(view, "segment");
        case "scan": scanned = true; return loadPage("lan", "模拟扫码");
        case "connect":
          if (view === "lan") return dialog("连接家里的电脑", "<p>密码和会话将通过明文 HTTP 传输。请确认网络可信。</p>", "join", "仅本次连接");
          if (ssh) return dialog("核对主机密钥", "<p>请与云服务器上的指纹核对。</p><code>SHA256:…（示例）</code>", "join", "指纹一致");
          return act("join");
        case "join":
          id = view === "lan" ? (study ? 1 : 0) : 2;
          hosts[selected().host] = true;
          if (selected().host === 0) offline = false;
          else cloudMethod = ssh ? "SSH" : "HTTPS";
          return loadPage("overview", "正在连接");
        case "eula":
          temporary = !temporary;
          target.setAttribute("aria-checked", String(temporary));
          get("[data-act=create]").classList.toggle("primary", temporary);
          get(".error").textContent = "";
          return;
        case "create":
          if (!temporary) {
            get(".error").textContent = "请先阅读并同意 Minecraft EULA";
            return get(".switch").focus();
          }
          id = 3;
          active = true;
          return loadPage("overview", "模拟启动中");
        case "stop": case "restart": {
          const verb = action === "stop" ? "停止" : "重启";
          return dialog(`${verb}「${s.name}」`, `<p>${devices[s.host][1]} · ${s.count ? s.count + " 名玩家将断开连接。" : "当前没有玩家在线"}</p>`, "yes-" + action, verb + "服务器", true);
        }
        case "yes-stop": case "yes-restart":
          s.count = 0;
          s.time = action === "yes-stop" ? "" : "0:00:01";
          s.logs.push("Stopping server", "Saved the game", s.time ? "Done!" : "Server stopped");
          return loadPage("overview", s.time ? "重启中" : "停止中");
        case "copy":
          target.innerHTML = icon("check");
          setTimeout(() => { target.innerHTML = icon("copy"); }, 1400);
          return;
        case "share":
          return dialog("分享联机地址", `<p>${s.name} · ${s.host === 1 ? "公网未验证" : "仅限同一局域网"}</p><code>${address(s.host)}</code><small>草图仅预览分享内容。</small>`);
        case "whitelist":
          if (!/^[A-Za-z_0-9]{1,16}$/.test(value) || s.list.includes(value)) {
            get(".error").textContent = s.list.includes(value) ? "已在白名单中" : "请输入 1 至 16 位字母、数字或下划线";
            return field.focus();
          }
          s.list.push(value);
          return render();
        case "command":
          if (!value || !s.time) return;
          return dialog(`发送到「${s.name}」`, `<p>${devices[s.host][1]}</p><code>${esc(value)}</code>`, "send", "模拟发送");
        case "send":
          commandDraft.delete(id);
          s.logs.push("> " + value);
          if (value === "list") s.logs.push("Online: " + (visitors.slice(0, s.count).join(", ") || "0"));
          return render();
        case "createBackup":
          s.backedUp = true;
          return loadPage("backup", "正在备份存档");
        case "export": return dialog("导出存档", `<p>${s.name} · 示例存档</p><small>正式实现将使用系统文件选择器。</small>`);
        default: render(action);
      }
    }
    // 触屏和鼠标都能预览边缘返回、下拉刷新和向下关闭操作表。
    let drag;
    phone.addEventListener("pointerdown", e => {
      drag = null;
      if (wait || !e.isPrimary || e.button !== 0 || e.target.closest("input,button")) return;
      const sheet = e.target.closest(".sheet-body");
      const area = e.target.closest(".scroll");
      const back = !get(".scrim") && !sections.includes(view) && e.clientX - phone.getBoundingClientRect().left < 34;
      if (sheet || back || (area && !area.scrollTop && view === "home")) {
        drag = { x: e.clientX, y: e.clientY, node: sheet?.parentElement || get(".page"), kind: sheet ? "close" : back ? "back" : "reload" };
      }
    });
    phone.addEventListener("touchmove", e => {
      if (drag && drag.kind === "reload" && e.touches[0].clientY > drag.y && e.cancelable) e.preventDefault();
    }, { passive: false });
    phone.addEventListener("pointermove", e => {
      if (!drag) return;
      const horizontal = drag.kind === "back";
      const dx = e.clientX - drag.x, dy = e.clientY - drag.y;
      const dist = horizontal ? dx : dy;
      if (dist < 0 || Math.abs(horizontal ? dy : dx) > dist + 10) { drag.node.style.transform = ""; drag = null; return; }
      if (!reduced()) drag.node.style.transform = horizontal ? `translateX(${dx}px)` : `translateY(${dy * (drag.kind === "reload" ? .35 : 1)}px)`;
    });
    for (const type of ["pointerup", "pointercancel", "pointerleave"]) phone.addEventListener(type, e => {
      if (!drag) return;
      const { node, kind, x, y } = drag;
      drag = null;
      node.style.transform = "";
      if (type === "pointerup" && (kind === "back" ? e.clientX - x : e.clientY - y) > 70) act(kind);
    });
    phone.addEventListener("click", e => {
      const target = e.target.closest("[data-act]");
      if (target && !wait) act(target.dataset.act, target);
      else if (e.target.matches(".scrim")) close();
    });
    // 取回未发的命令时可以直接点发送。只有曾聚焦输入框才给键盘让位，
    // 避免触摸在按下和 click 之间先聚焦发送键，导致按钮移出手指下方。
    phone.addEventListener("focusin", e => {
      if (e.target.matches(".prompt input")) e.target.closest(".prompt").classList.add("editing");
    });
    phone.addEventListener("focusout", e => {
      const prompt = e.target.closest(".prompt");
      if (prompt && !prompt.contains(e.relatedTarget)) prompt.classList.remove("editing");
    });
    phone.addEventListener("input", e => {
      if (view === "console") {
        commandDraft.set(id, e.target.value);
        get("[data-act=command]").disabled = !e.target.value.trim();
      }
    });
    phone.addEventListener("keydown", e => {
      if (e.key === "Escape") {
        if (get(".scrim")) close();
        else if (!sections.includes(view) && !wait) act("back");
      }
      if (e.key === "Tab" && get(".sheet")) {
        const keys = get(".sheet").querySelectorAll("button");
        if (e.shiftKey && e.target === keys[0] || !e.shiftKey && e.target === keys[keys.length - 1]) {
          e.preventDefault();
          keys[e.shiftKey ? keys.length - 1 : 0].focus();
        }
      }
      if (e.key === "Enter" && !e.isComposing && e.target.matches(".prompt input")) get(".prompt button").click();
    });
    phone.addEventListener("appearance", () => { if (view === "settings" && !get(".scrim")) render(); });
    phone.setAttribute("aria-label", caption);
    $("#board").append(phone);
    const localUI = study?.mount({
      preset, phone, get, game: servers[3], get view() { return view; }, get local() { return id === 3; },
      get memory() { return memory; }, get tab() { return tab; },
      setMemory(gb) { memory = gb; },
      choose() { id = 3; },
      create() {
        id = 3;
        active = true;
        // 两个标签都能进入首次设置。创建成功后，另一处不应再回到旧表单。
        for (const key of ["home", "hosts"]) {
          if (["setup", "power"].includes(stacks[key].view)) stacks[key] = { view: key };
        }
      },
      render, dialog, close, act, btn, ib, tap, slot, icon, group, nav, head, panel, scroll, esc,
    });
    render();
    localUI?.ready();
    return phone;
  }

  const root = document.documentElement;
  const query = new URLSearchParams(location.search);
  const schemes = { craft: "方块", fluent: "Fluent", github: "GitHub", graphite: "石墨", nord: "Nord", catppuccin: "Catppuccin", solarized: "Solarized" };
  root.dataset.scheme = Object.hasOwn(schemes, query.get("scheme")) ? query.get("scheme") : "craft";
  root.dataset.theme = query.get("theme") === "dark" ? "dark" : "light";
  function appearance() {
    for (const phone of phones) phone.dispatchEvent(new Event("appearance"));
  }
  $("#larger").onclick = () => {
    $("#larger").ariaPressed = String(root.toggleAttribute("data-large"));
    appearance();
  };
  function toggleTheme() {
    root.dataset.theme = root.dataset.theme === "dark" ? "light" : "dark";
    $("#mode").innerHTML = icon(root.dataset.theme === "dark" ? "sun" : "moon");
    appearance();
  }
  const narrow = matchMedia("(max-width: 1050px)");
  let scene, index, phones;
  function select(n) {
    index = n;
    phones.forEach((p, i) => { p.hidden = narrow.matches && i !== n; });
    [...$(".picker").children].forEach((b, i) => { b.ariaPressed = String(i === n); });
  }
  function show(key) {
    scene = key;
    $("#scenes").style.setProperty("--index", Object.keys(modes).indexOf(key));
    for (const b of $("#scenes").children) b.ariaPressed = String(b.dataset.scene === key);
    $("#board").replaceChildren();
    phones = modes[key].map(([caption, start]) => device(start, caption));
    $(".picker").innerHTML = modes[key].map(([title], n) => btn(n, title, "")).join("");
    select(0);
  }
  narrow.addEventListener("change", () => select(index));
  $(".picker").onclick = e => { if (e.target.matches("button")) select(Number(e.target.dataset.act)); };
  $("#scenes").onclick = e => {
    const button = e.target.closest("[data-scene]");
    if (button) show(button.dataset.scene);
  };
  $("#reset").onclick = () => show(scene);
  $("#mode").onclick = toggleTheme;
  $("#mode").innerHTML = icon(root.dataset.theme === "dark" ? "sun" : "moon");
  show(Object.hasOwn(modes, query.get("scene")) ? query.get("scene") : Object.keys(modes)[0]);
});
