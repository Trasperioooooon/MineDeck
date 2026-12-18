// 全局设置 →「手机远程管理」（PR #43 全状态草图：支持安全状态横幅、当前密码二次验证、在线设备管理、登录记录与 Linux 无界面命令行管理展示）。
// 样式在 settings-remote.css。预览地址参数（配合顶栏切换条使用）：
//   桌面版：?sec=remote（未设密码）/ &lan=off / &lan=restart / &lan=live / &lan=noip / &lan=live&weak=1 / &local=0（远程登录态）
//   Linux 无界面版：?sec=remote&host=linux&mode=local / &mode=lan&https=0 / &mode=public&https=1 / &weak=1 / &localport=1 / &local=0
// 12-16 加（等作者定，方案 docs/计划/2026-12-16-文件管理.md 第三节、第八节第 2、3 条）：左栏访问密码下面「局域网设备的文件权限」两个开关，
//   「浏览和下载文件」「上传、修改和删除文件」，默认都关，管所有服务器（同「局域网可用 AI 助手」），点了即时生效、不用重启。
//   开第二个时第一个一起开，关第一个时第二个一起关。只在本机能拨（这一页本来就只在本机打开）。草图参数 &lf=read 只开了第一个，&lf=all 两个都开。
(() => {
  window.SETTINGS_SECS = window.SETTINGS_SECS || {};
  const E_IN = "cubic-bezier(.4, 0, 1, 1)", E_OUT = "cubic-bezier(.2, .7, .2, 1)", SLIDE = "cubic-bezier(.3, .7, .2, 1)";
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const $ = (s, r = document) => r.querySelector(s);
  const hy = el => { window.KIT.hydrate(el); return el; };
  const shake = el => el?.animate([{ transform: "none" }, { transform: "translateX(-6px)" }, { transform: "translateX(5px)" }, { transform: "translateX(-3px)" }, { transform: "none" }],
    { duration: 360, easing: SLIDE });
  const setTip = (el, text) => {
    if (!el || (el.getAttribute("title") ?? el.dataset.tip ?? "") === (text || "")) return;
    if (text) el.title = text; else el.removeAttribute("title"); delete el.dataset.tip;
  };
  let C = null;

  // ---- 二维码 ----
  let QR = null;
  const QR_READY = fetch("../../internal/web/ui/qrcode.js").then(r => r.text())
    .then(src => { const w = {}; new Function("window", src)(w); QR = w.QR || null; })
    .catch(e => console.warn("没取到 qrcode.js", e));
  const DUMMY = "MineDeck";
  function qrSVG(text) {
    if (!QR) return "";
    const q = QR.encode(text), n = q.size + 8;
    let d = "";
    q.modules.forEach((row, y) => {
      for (let x = 0; x < q.size; x++) {
        if (!row[x]) continue;
        let w = 1; while (x + w < q.size && row[x + w]) w++;
        d += `M${x + 4} ${y + 4}h${w}v1h-${w}z`; x += w - 1;
      }
    });
    return `<svg viewBox="0 0 ${n} ${n}" shape-rendering="crispEdges" aria-hidden="true"><path class="sr-qbg" d="M0 0h${n}v${n}H0z"/><path class="sr-qfg" d="${d}"/></svg>`;
  }

  // ================= 数据 =================
  const PORT = 27333;
  const LOCAL_PORT = 27334;
  const IPS = ["192.168.1.5", "172.24.160.1", "26.18.4.77"];
  const FW_WIN = `netsh advfirewall firewall add rule name="MineDeck" dir=in action=allow protocol=TCP localport=${PORT}`;
  const FW_LINUX_LAN = `Linux 可执行 sudo ufw allow ${PORT}/tcp（或通过 firewalld 放行该端口）。`;
  const FW_LINUX_PUB = `公网 HTTPS 模式请放行端口 ${PORT}/tcp，并确认反向代理或 TLS 证书路径有效。`;
  const CLI_CMD = "minedeck setup / minedeck config";
  const TIP_ON = "通过局域网内手机、平板或其他电脑的浏览器打开 MineDeck 管理页，需设置访问密码；开启后重启程序生效。\n"
    + "设备需与本机处于同一局域网（同一 Wi-Fi 或路由器）。\n供玩家加入游戏的联机地址在各服务器的页头和卡片上，不在此处。";
  const TIP_QR = "使用手机相机或浏览器扫码，输入访问密码即可管理；局域网模式需与本机处于同一局域网。";
  const TIP_IPS = "切换局域网地址：若当前二维码无法访问，可切换其他网卡地址（家用路由器常见为 192.168.x.x）";
  const TIP_RESTART = "手机远程管理已开启，重启 MineDeck 后生效；重启后此处将显示扫码地址与二维码。";
  const TIP_FW = "若局域网设备仍无法访问，请以管理员身份在 CMD 中运行此命令，放行防火墙端口。";
  const TIP_FW_LINUX = "Linux 环境可通过防火墙命令或路由器端口转发说明检查连通性。";
  const TIP_CLI = "Linux 无界面版中，监听模式、TLS 证书与可信反向代理通过服务器命令行（minedeck setup / minedeck config）管理；修改后重启服务生效。";
  const TIP_FREAD = "允许局域网登录的设备在服务器详情的「文件」中浏览、查看和下载服务器文件夹内的文件。转发密钥与 MineDeck 的内部文件仍不可查看。";
  const TIP_FWRITE = "允许局域网登录的设备上传、修改、重命名、移动和删除服务器文件夹内的文件。上传插件或模组即允许其在开服时运行，请仅在可信的网络中开启。MineDeck 的内部文件、运行中服务器的存档仍不可修改。";
  const NEED_PW = "请先设置访问密码；输入并点击保存后，将同时开启手机远程管理";

  const AUDIT_LABELS = {
    login_success: "登录成功",
    login_failed: "密码错误",
    ban_triggered: "触发封禁",
    ban_suppressed_summary: "高频拦截摘要",
    logout: "退出登录",
    password_reset: "重置密码",
    session_kicked: "踢出设备",
    session_revoked: "会话吊销",
  };

  function seedSessions() {
    return [
      { id: "cur-win-chrome", device: "桌面浏览器 · Chrome（Windows）", ip: "192.168.1.42", loginAt: "12-13 09:15", activeAt: "14:05", current: true },
      { id: "mob-ios-safari", device: "手机浏览器 · Safari（iOS）", ip: "192.168.1.18", loginAt: "12-12 21:40", activeAt: "13:52", current: false },
      { id: "tab-android-edge", device: "平板浏览器 · Edge（Android）", ip: "100.64.2.18", loginAt: "12-13 14:02", activeAt: "14:02", current: false },
    ];
  }
  function seedAudit() {
    return [
      { ev: "login_success", ts: "12-13 14:02", ip: "100.64.2.18", detail: "新网络正常登录（不计为异常警报）", warn: false, tip: "已登录设备切换网络后的正常登录不计入异常提醒" },
      { ev: "ban_triggered", ts: "12-13 13:49", ip: "203.0.113.45", detail: "连续多次密码错误，已临时封禁", warn: true },
      { ev: "login_failed", ts: "12-13 13:48", ip: "203.0.113.45", detail: "访问密码校验未通过", warn: true },
      { ev: "session_kicked", ts: "12-13 11:20", ip: "192.168.1.42", detail: "已下线旧手机会话", warn: false },
      { ev: "login_success", ts: "12-13 09:15", ip: "192.168.1.42", detail: "局域网密码登录", warn: false },
    ];
  }

  let S = null;
  function seed(ctx) {
    if (S) return;
    const host = ctx.QS.get("host") === "linux" ? "linux" : "win";
    const local = ctx.QS.get("local") !== "0";
    const weak = ctx.QS.get("weak") === "1";
    const localPort = ctx.QS.get("localport") === "1" ? LOCAL_PORT : 0;
    const lf = ctx.QS.get("lf"); // 局域网设备的文件权限（12-16）：&lf=read 只开第一个，&lf=all 两个都开
    const m = ctx.QS.get("lan");
    if (host === "linux") {
      const mode = ctx.QS.get("mode") || (m === "live" ? "lan" : "public");
      const https = ctx.QS.get("https") === "1" || (mode === "public" && ctx.QS.get("https") !== "0");
      const hasProxy = ctx.QS.get("proxy") === "1" || localPort > 0;
      const tlsSelfSigned = ctx.QS.get("cert") === "self";
      const keyFileError = ctx.QS.get("keyerr") === "1"
        ? "请检查数据文件夹下 secret.key 的文件属主与 0600 读写权限"
        : "";
      const active = mode !== "local";
      S = {
        host, local, mode, https, weak, localPort, hasProxy, tlsSelfSigned, keyFileError,
        on: active, live: active, set: true, want: false,
        ips: IPS.slice(), ip: 0, draft: "", curDraft: "",
        sessions: active ? seedSessions() : [],
        audit: seedAudit(),
        unseen: active ? 2 : 0,
        fread: lf === "read" || lf === "all", fwrite: lf === "all",
      };
      return;
    }
    S = {
      host: "win", local, mode: "", https: ctx.QS.get("https") === "1", weak, localPort,
      on: false, live: false, set: false, want: false,
      ips: IPS.slice(), ip: 0, draft: "", curDraft: "",
      sessions: [], audit: [], unseen: 0,
      fread: lf === "read" || lf === "all", fwrite: lf === "all",
    };
    if (m === "off") Object.assign(S, { set: true, audit: seedAudit().slice(0, 3) });
    if (m === "restart") Object.assign(S, { on: true, set: true, sessions: seedSessions().slice(0, 1), audit: seedAudit() });
    if (m === "live" || (!m && !local)) Object.assign(S, { on: true, live: true, set: true, mode: "lan", sessions: seedSessions(), audit: seedAudit(), unseen: 2 });
    if (m === "noip") Object.assign(S, { on: true, live: true, set: true, mode: "lan", ips: [], sessions: seedSessions(), audit: seedAudit(), unseen: 2 });
  }

  const showPanels = () => S && (S.set || S.on || S.live || !S.local || S.host === "linux");
  const isLinux = () => S && S.host === "linux";
  const isSwitchLocked = () => isLinux() && (S.mode === "public" || S.hasProxy);
  const TIP_RO_LOCKED = "已配置可信反向代理或公网模式，不能在网页中开关；请在服务器命令行执行 minedeck config --listen-mode 修改并重启服务";
  const curNeeded = () => isLinux() && !S.local && S.set;
  const scheme = () => (S.https ? "https" : "http");
  const url = () => (S.ips.length ? `${scheme()}://${S.ips[S.ip]}:${PORT}` : "");
  const state = () => !S.on ? "off" : !S.live ? "restart" : S.ips.length ? "live" : "noip";
  const pwTip = () => isLinux()
    ? (S.set ? "已设置访问密码（至少 12 个字符，最长 72 字节）；如需修改，输入新密码并保存即可" : "开启手机远程管理前必须先设置访问密码（至少 12 个字符，最长 72 字节）")
    : (S.set ? "已设置访问密码（最长 72 字节）；如需修改，输入新密码并保存即可" : "开启手机远程管理前必须先设置访问密码（最长 72 字节）");
  const pwPh = () => isLinux()
    ? (S.set ? "已设置（至少 12 个字符，最长 72 字节）" : "至少 12 个字符，最长 72 字节（必填）")
    : (S.set ? "已设置（最长 72 字节）" : "输入访问密码（最长 72 字节，必填）");
  const pwNeed = () => S.set ? "请输入新密码" : "请先输入访问密码";
  const tgOff = () => !S.on && !S.set && !S.draft;
  const utf8Len = v => new TextEncoder().encode(v).length;

  // ================= 画 =================
  function bannersHTML() {
    const items = [];
    const active = S.on || S.live;
    if (S.host === "linux" && (!active || S.mode === "local")) {
      items.push(`<div class="sr-sec-note"><i data-ic="shield"></i><span>当前仅监听本机回环地址，外部设备无法直连</span></div>`);
    } else if (active && S.https) {
      items.push(`<div class="sr-sec-note ok"><i data-ic="shield"></i><span>${S.mode === "public" ? "已启用公网 HTTPS 加密访问" : "已启用 HTTPS 加密访问"}</span></div>`);
    } else if (active) {
      items.push(`<div class="sr-sec-note warn"><i data-ic="info"></i><span>${isLinux() ? "当前为局域网明文访问（仅限私网 IP），请在可信局域网内使用" : "当前为局域网明文访问，请在可信网络中使用"}</span></div>`);
    }
    if (S.weak && S.set) {
      items.push(`<div class="sr-sec-note warn"><i data-ic="warn"></i><span>当前访问密码较弱，建议修改为 12 位以上强密码</span></div>`);
    }
    if (S.keyFileError) {
      items.push(`<div class="sr-sec-note warn" title="${esc(S.keyFileError)}"><i data-ic="warn"></i><span>主密钥文件（data/secret.key）权限或读取异常，已保存的 API Key 与穿透令牌暂无法读写；请检查数据文件夹下 secret.key 的属主与 0600 权限</span></div>`);
    }
    return items.length ? `<div class="sr-banners">${items.join("")}</div>` : "";
  }

  function roRowHTML() {
    const on = S.mode === "public" || S.mode === "lan" || S.on;
    const text = S.mode === "public"
      ? "远程访问已开启（公网模式）"
      : S.mode === "lan"
        ? "远程访问已开启（反代局域网模式）"
        : "远程访问由反向代理接管";
    return `<div class="sr-ro-row${on ? " on" : ""}" title="${esc(TIP_RO_LOCKED)}">`
      + `<i data-ic="lock"></i>`
      + `<span class="sr-ro-txt">${esc(text)}</span>`
      + `<span class="sr-ro-tag">由命令行管理</span></div>`;
  }

  function cliCardHTML() {
    if (S.host !== "linux") return "";
    const modeLabel = S.mode === "public" ? "公网 HTTPS" : S.mode === "lan" ? "局域网（仅私网 IP）" : "仅本机（127.0.0.1）";
    const modeTip = S.mode === "public"
      ? "监听公网或反代入口，仅通过 HTTPS 或受信任反向代理提供访问"
      : S.mode === "lan" ? "仅允许私网网段与合法 Host 访问，不暴露公网" : "仅监听 127.0.0.1，需在本机或通过 SSH 端口转发访问";
    const certText = S.https
      ? (S.localPort ? "由反向代理终止 TLS" : S.tlsSelfSigned ? "已启用自签证书" : "已配置自定义证书")
      : "未启用（明文 HTTP）";
    const certCls = S.mode === "local" ? "" : S.https ? " ok" : S.mode === "lan" ? " warn" : "";
    const proxyText = (S.hasProxy || S.localPort) ? "127.0.0.1/32" : "未配置";
    const keyRow = S.keyFileError
      ? `<div class="sr-cli-r" title="${esc(S.keyFileError)}"><span class="sr-cli-k">主密钥文件</span><span class="sr-cli-v warn">读取异常</span></div>`
      : "";
    return `<div class="sr-fld">`
      + `<span class="sr-lb"><span title="${esc(TIP_CLI)}">服务端接入配置</span><span class="sr-lb-tag" title="${esc(TIP_CLI)}">由命令行管理</span></span>`
      + `<div class="sr-cli">`
      + `<div class="sr-cli-r" title="${esc(modeTip)}"><span class="sr-cli-k">监听模式</span><span class="sr-cli-v">${esc(modeLabel)}</span></div>`
      + `<div class="sr-cli-r" title="通过 minedeck setup、minedeck tls-regen 或 minedeck config 配置"><span class="sr-cli-k">HTTPS 证书</span><span class="sr-cli-v${certCls}">${esc(certText)}</span></div>`
      + `<div class="sr-cli-r" title="拒绝 0.0.0.0/0 与 ::/0，仅填写可信反代地址或窄网段"><span class="sr-cli-k">可信反向代理</span><span class="sr-cli-v mono">${esc(proxyText)}</span></div>`
      + keyRow
      + `<div class="sr-cli-cmd"><code>${CLI_CMD}</code><button type="button" class="sr-ib" data-sr-act="cli" title="复制命令行入口"><i data-ic="copy"></i></button></div>`
      + `</div></div>`;
  }

  function fwBlockInnerHTML() {
    if (S.host === "linux") {
      const cmd = S.mode === "public" ? FW_LINUX_PUB : FW_LINUX_LAN;
      return `<span class="sr-lb"><span title="${esc(TIP_FW_LINUX)}">放行端口说明</span></span>`
        + `<div class="sr-cmd txt">${esc(cmd)}</div>`;
    }
    return `<span class="sr-lb"><span title="${esc(TIP_FW)}">放行防火墙</span></span>`
      + `<div class="sr-cmd has-copy">${esc(FW_WIN)}<button type="button" class="sr-ib" data-sr-act="fw" title="复制"><i data-ic="copy"></i></button></div>`;
  }

  function underHTML(st) {
    if (st === "live") return `<div class="sr-url"><span class="sr-u">${esc(url())}</span><button type="button" class="sr-ib" data-sr-act="copy" title="复制"><i data-ic="copy"></i></button>`
      + (S.ips.length > 1 ? `<button type="button" class="sr-ib" data-sr-act="ips" title="${esc(TIP_IPS)}" aria-label="切换局域网地址" aria-haspopup="menu" aria-expanded="false"><i data-ic="chevronDown" class="sr-chev"></i></button>` : "")
      + `</div>`;
    if (st === "restart") return `<div class="sr-note"><i data-ic="info"></i><span title="${esc(TIP_RESTART)}">重启 MineDeck 后生效</span></div>`;
    if (st === "noip") return `<div class="sr-note"><i data-ic="warn"></i><span>未检测到本机局域网 IP，请确认已连接网络。</span></div>`;
    return "";
  }

  function sessionsHTML() {
    if (!showPanels()) return "";
    const rows = !S.sessions.length
      ? `<div class="sr-empty">暂无在线登录设备</div>`
      : S.sessions.map(s => `<div class="sr-item" data-sid="${esc(s.id)}"><div class="sr-item-m">`
        + `<div class="sr-item-t"><span>${esc(s.device)}</span>${s.current ? `<span class="sr-tag">当前设备</span>` : ""}</div>`
        + `<div class="sr-item-s" title="${esc(`${s.ip} · 登录 ${s.loginAt} · 最近活跃 ${s.activeAt}`)}">${esc(s.ip)} · 登录 ${esc(s.loginAt)} · 活跃 ${esc(s.activeAt)}</div>`
        + `</div><button type="button" class="sr-sbtn" data-sr-act="${s.current ? "selfout" : "kick"}" data-sid="${esc(s.id)}">${s.current ? "退出" : "踢下线"}</button></div>`).join("");
    return `<div class="sr-sec" data-sr-sec="sessions"><div class="sr-sec-hd"><span class="sr-lb"><span title="通过访问密码登录的浏览器会话；7 天不活跃或 30 天后过期">在线设备</span></span>`
      + `<button type="button" class="sr-ib" data-sr-act="refresh" title="刷新"><i data-ic="refresh"></i></button></div><div class="sr-list">${rows}</div></div>`;
  }

  function auditHTML() {
    if (!showPanels()) return "";
    const rows = !S.audit.length
      ? `<div class="sr-empty">暂无登录记录</div>`
      : S.audit.slice(0, 5).map(ev => `<div class="sr-item"><div class="sr-item-m">`
        + `<div class="sr-item-t"><span class="sr-aud-ev${ev.warn ? " warn" : ""}"${ev.tip ? ` title="${esc(ev.tip)}"` : ""}>${esc(AUDIT_LABELS[ev.ev] || ev.ev)}</span></div>`
        + `<div class="sr-item-s">${esc([ev.ts, ev.ip, ev.detail].filter(Boolean).join(" · "))}</div>`
        + `</div></div>`).join("");
    return `<div class="sr-sec" data-sr-sec="audit"><div class="sr-sec-hd"><span class="sr-lb"><span title="按来源记录登录成功、密码错误与临时封禁；已登录设备切换网络后的正常登录不计入异常提醒">最近登录记录</span></span>`
      + (S.unseen > 0 ? `<button type="button" class="sr-sbtn" data-sr-act="seen">全部已读</button>` : "")
      + `<button type="button" class="sr-ib" data-sr-act="refresh" title="刷新"><i data-ic="refresh"></i></button></div><div class="sr-list">${rows}</div></div>`;
  }

  const qrLabel = st => st === "live" ? "访问地址二维码：" + url() : st === "restart" ? "访问地址二维码（重启后生效）" : st === "noip" ? "访问地址二维码（未检测到局域网 IP）" : "访问地址二维码（未开启）";
  function html(ctx) {
    seed(ctx); C = ctx;
    const st = state(), live = st === "live", qu = live ? url() : DUMMY, panels = showPanels();
    const curHtml = curNeeded()
      ? `<div class="sr-fld sr-cur"><span class="sr-lb"><span title="远程修改访问密码或关闭远程管理时需先验证当前密码">当前访问密码</span></span>`
        + `<label class="sr-cur-in"><input type="password" value="${esc(S.curDraft)}" placeholder="输入当前访问密码以确认身份" autocomplete="current-password" spellcheck="false" aria-label="当前访问密码">`
        + `<span class="sr-cur-msg"></span></label></div>`
      : "";
    const localPortHtml = S.localPort > 0
      ? `<div class="sr-subnote">已启用反向代理回环分口，本机维护端口：<span class="mono">127.0.0.1:${S.localPort}</span></div>`
      : "";
    const logoutHtml = !S.local
      ? `<button type="button" class="sr-out" data-sr-act="logout" title="结束当前会话并清除登录状态"><i data-ic="kick"></i>退出当前登录</button>`
      : "";
    const swRow = isSwitchLocked()
      ? roRowHTML()
      : `<button type="button" class="sr-tg${S.on ? " on" : ""}" role="switch" aria-checked="${S.on}" data-sr-act="toggle"${tgOff() ? ` aria-disabled="true" title="${esc(NEED_PW)}"` : ` title="${esc(TIP_ON)}"`}>`
        + `<span class="sr-sw"></span><span class="sr-tl">开启手机远程管理</span></button>`;
    const left = `<section class="sr-col sr-set" aria-label="手机远程管理"><div class="sr-lw"><div class="list">`
      + `<div data-sr-slot="banners">${bannersHTML()}</div>`
      + swRow
      + curHtml
      + `<div class="sr-fld"><span class="sr-lb"><span data-sr-k="pwtip" title="${esc(pwTip())}">访问密码</span></span>`
      + `<label class="sr-in${S.draft ? " dirty" : ""}"><input type="password" value="${esc(S.draft)}" placeholder="${esc(pwPh())}" autocomplete="new-password" spellcheck="false" aria-label="访问密码">`
      + `<span class="sr-msg"></span><button type="button" class="sr-ib sr-save" data-sr-act="save"${S.draft ? ` title="保存"` : ` aria-disabled="true" title="${esc(pwNeed())}"`}><i data-ic="save"></i></button></label></div>`
      + `<div data-sr-slot="cli">${cliCardHTML()}</div>`
      + localPortHtml
      + `<div class="sr-fld sr-files"><span class="sr-lb"><span>局域网设备的文件权限</span></span>`
      + `<button type="button" class="sr-tg${S.fread ? " on" : ""}" role="switch" aria-checked="${S.fread}" data-sr-act="fread" title="${esc(TIP_FREAD)}"><span class="sr-sw"></span><span class="sr-tl">浏览和下载文件</span></button>`
      + `<button type="button" class="sr-tg${S.fwrite ? " on" : ""}" role="switch" aria-checked="${S.fwrite}" data-sr-act="fwrite" title="${esc(TIP_FWRITE)}"><span class="sr-sw"></span><span class="sr-tl">上传、修改和删除文件</span></button></div>`
      + `<div class="sr-fld sr-fw" data-sr-slot="fw">${fwBlockInnerHTML()}</div>`
      + logoutHtml
      + `</div><span class="thumb"></span></div></section>`;
    const right = `<section class="sr-col sr-scan" aria-label="手机扫码访问"><div class="sr-lw"><div class="list"><span class="sr-lb"><span title="${esc(TIP_QR)}">手机扫码访问</span></span>`
      + `<div class="sr-qrw"><div class="sr-qr${live ? "" : " dim"}" role="img" aria-label="${esc(qrLabel(st))}" data-u="${esc(qu)}">${qrSVG(qu)}</div>`
      + `<div class="sr-under" data-st="${st}">${underHTML(st)}</div></div>`
      + `<div data-sr-slot="sessions">${sessionsHTML()}</div>`
      + `<div data-sr-slot="audit">${auditHTML()}</div>`
      + `</div><span class="thumb"></span></div></section>`;
    return `<div class="sr${panels ? " has-panels" : ""}">${left}${right}</div>`;
  }

  // ================= 挂上去 =================
  const root = () => document.querySelector(".cp > .sr:not(.fade-out)");
  function paintBars() {
    const r = root(); if (!r || !C?.thinBar) return;
    r.querySelectorAll(".sr-lw").forEach(w => C.thinBar(w));
  }
  function mount(ctx) {
    C = ctx;
    const r = root(); if (!r) return;
    paintBars();
    document.fonts?.ready?.then(() => { if (r.isConnected) paintBars(); });
    r.addEventListener("click", onClick);
    r.addEventListener("keydown", onKey);
    r.addEventListener("input", onInput);
    QR_READY.then(() => { const q = r.isConnected && $(".sr-qr", r); if (q && !q.firstElementChild) { q.innerHTML = qrSVG(q.dataset.u); paintBars(); } });
  }
  addEventListener("resize", paintBars);

  // ================= 只换变了的那一处 =================
  function swapIn(el, html, after) {
    if (!el) return;
    const tok = el._srTok = (el._srTok || 0) + 1, had = !!el.innerHTML.trim();
    el.getAnimations().forEach(a => a.cancel());
    const show = () => {
      if (el._srTok !== tok) return;
      el.innerHTML = html; hy(el); after?.();
      el.getAnimations().forEach(a => a.cancel());
      if (html) el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: E_OUT });
    };
    if (!had) { show(); return; }
    el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: E_IN, fill: "forwards" }).onfinish = show;
  }
  function swapQR(q, text) {
    if (q.dataset.u === text) return;
    q.dataset.u = text;
    const tok = q._srTok = (q._srTok || 0) + 1, svg = q.firstElementChild;
    if (!svg) { q.innerHTML = qrSVG(text); return; }
    svg.getAnimations().forEach(a => a.cancel());
    svg.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 90, easing: E_IN, fill: "forwards" }).onfinish = () => {
      if (q._srTok !== tok) return;
      q.innerHTML = qrSVG(text);
      q.firstElementChild?.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 220, easing: E_OUT });
    };
  }
  function paintBanners() {
    const r = root(), slot = $('[data-sr-slot="banners"]', r);
    if (!slot) return;
    slot.innerHTML = bannersHTML(); hy(slot);
  }
  function paintCLIAndFW() {
    const r = root(); if (!r) return;
    const cli = $('[data-sr-slot="cli"]', r);
    if (cli) { cli.innerHTML = cliCardHTML(); hy(cli); }
    const fw = $('[data-sr-slot="fw"]', r);
    if (fw) { fw.innerHTML = fwBlockInnerHTML(); hy(fw); }
  }
  function paintPanels() {
    const r = root(); if (!r) return;
    r.classList.toggle("has-panels", !!showPanels());
    const ss = $('[data-sr-slot="sessions"]', r), au = $('[data-sr-slot="audit"]', r);
    if (ss) { ss.innerHTML = sessionsHTML(); hy(ss); }
    if (au) { au.innerHTML = auditHTML(); hy(au); }
    paintBars();
  }
  function paintLeft() {
    const r = root(); if (!r) return;
    const tg = $(".sr-tg", r);
    if (tg) { tg.classList.toggle("on", S.on); tg.setAttribute("aria-checked", String(S.on)); }
    const box = $(".sr-in", r), inp = $("input", box);
    if (inp.placeholder !== pwPh()) inp.placeholder = pwPh();
    setTip($('[data-sr-k="pwtip"]', r), pwTip());
    box.classList.toggle("dirty", !!inp.value);
    paintBanners();
    paintCLIAndFW();
    paintHold(r);
    paintBars();
  }
  function paintHold(r) {
    const sv = $(".sr-save", r), tg = $(".sr-tg", r);
    if (S.draft) { sv.removeAttribute("aria-disabled"); setTip(sv, "保存"); } else { sv.setAttribute("aria-disabled", "true"); setTip(sv, pwNeed()); }
    if (tg) {
      if (tgOff()) { tg.setAttribute("aria-disabled", "true"); setTip(tg, NEED_PW); } else { tg.removeAttribute("aria-disabled"); setTip(tg, TIP_ON); }
    }
  }
  // 局域网设备的文件权限：两个开关跟着拨（点了即时生效，草图里只换样子）
  function paintFiles() {
    const r = root(); if (!r) return;
    [["fread", S.fread], ["fwrite", S.fwrite]].forEach(([k, on]) => { const b = $(`[data-sr-act="${k}"]`, r); b.classList.toggle("on", on); b.setAttribute("aria-checked", String(on)); });
  }
  function paintRight() {
    const r = root(); if (!r) return;
    const st = state(), live = st === "live", q = $(".sr-qr", r), under = $(".sr-under", r);
    if (live) {
      if (q.classList.contains("dim")) { q.dataset.u = url(); q.innerHTML = qrSVG(url()); } else swapQR(q, url());
    }
    q.classList.toggle("dim", !live); q.setAttribute("aria-label", qrLabel(st));
    if (!live) closeMenu();
    if (under.dataset.st !== st) { under.dataset.st = st; swapIn(under, underHTML(st)); }
    else if (live) { const u = $(".sr-u", under); if (u && u.textContent !== url()) swapIn(u, esc(url())); }
    paintPanels();
  }
  function tick(b) {
    if (!b) return; untick(b);
    b._srOld = b.innerHTML; b.classList.add("done"); b.innerHTML = window.KIT.icon("check");
    b._srT = setTimeout(() => untick(b), 1200);
  }
  function untick(b) {
    if (!b?._srT) return;
    clearTimeout(b._srT); b._srT = 0; b.classList.remove("done"); b.innerHTML = b._srOld;
  }
  function bad(box, short, full) {
    box.classList.add("bad");
    const m = $(".sr-msg", box); m.textContent = short; setTip(m, full || "");
    shake(box); $("input", box)?.focus();
  }
  function badCur(msg) {
    const c = $(".sr-cur-in", root()); if (!c) return false;
    c.classList.add("bad");
    $(".sr-cur-msg", c).textContent = msg;
    shake(c); $("input", c)?.focus();
    return false;
  }
  function clearCur() {
    const c = $(".sr-cur-in", root()); if (!c) return;
    c.classList.remove("bad"); $(".sr-cur-msg", c).textContent = "";
    S.curDraft = ""; const inp = $("input", c); if (inp) inp.value = "";
  }
  function checkCur(needCur) {
    if (!needCur || !curNeeded()) return true;
    const c = $(".sr-cur-in", root()), v = c ? $("input", c).value : "";
    if (!v) return badCur("请先输入当前密码");
    return true;
  }
  function validateNewPw(box, v) {
    const runes = [...v].length, bytes = utf8Len(v);
    if (isLinux() && runes < 12) { bad(box, "至少 12 位", "密码长度至少为 12 个字符"); return false; }
    if (bytes > 72) { bad(box, "最长 72 字节", "密码不可用（最长 72 字节）"); return false; }
    return true;
  }
  function takePw(box) {
    const inp = $("input", box);
    S.set = true; S.weak = false; S.draft = ""; inp.value = ""; box.classList.remove("bad", "dirty");
    S.audit.unshift({ ev: "password_reset", ts: "刚刚", ip: S.local ? "127.0.0.1" : "192.168.1.42", detail: "已更新远程访问密码", warn: false });
    clearCur();
    tick($(".sr-save", box));
  }
  function toggle() {
    const r = root(), box = $(".sr-in", r), v = $("input", box).value, turnOn = !S.on;
    if (turnOn && !S.set && !v) { S.want = true; bad(box, "请先设置访问密码", NEED_PW); return; }
    if (v && !validateNewPw(box, v)) return;
    if (!checkCur(true)) return;
    if (v) takePw(box); else if (!turnOn) clearCur();
    S.on = turnOn; S.want = false;
    if (!turnOn) {
      S.live = false;
      if (S.host === "linux") S.mode = "local";
    } else if (S.host === "linux" && S.mode !== "public") {
      S.mode = "lan";
    }
    paintLeft(); paintRight();
  }
  function savePw() {
    const r = root(), box = $(".sr-in", r), v = $("input", box).value;
    if (!v) { bad(box, pwNeed()); return false; }
    if (!validateNewPw(box, v)) return false;
    if (!checkCur(true)) return false;
    takePw(box);
    if (S.want) {
      S.on = true; S.want = false;
      if (S.host === "linux" && S.mode !== "public") S.mode = "lan";
    }
    paintLeft(); paintRight();
    return true;
  }
  function discardPw() {
    if (!S) return; S.draft = ""; S.want = false; S.curDraft = "";
    const box = root()?.querySelector(".sr-in");
    if (box) { $("input", box).value = ""; box.classList.remove("bad"); }
    clearCur();
    paintLeft();
  }
  function copy(b, text) {
    try { navigator.clipboard?.writeText(text).catch(() => {}); } catch { /* 草图里复制不了也照样打勾 */ }
    tick(b);
  }
  function pickIP(i) {
    if (i === S.ip) return;
    S.ip = i; paintRight();
  }
  function kickSession(sid, btn) {
    const idx = S.sessions.findIndex(x => x.id === sid);
    if (idx < 0) return;
    const item = btn?.closest?.(".sr-item"), removed = S.sessions[idx];
    S.sessions.splice(idx, 1);
    S.audit.unshift({ ev: "session_kicked", ts: "刚刚", ip: removed.ip, detail: `已下线 ${removed.device}`, warn: false });
    if (item && S.sessions.length) {
      const h = item.offsetHeight + "px";
      item.animate([
        { opacity: 1, transform: "none", height: h, marginBottom: "0px" },
        { opacity: 0, transform: "translateX(28px)", height: h, marginBottom: "0px", offset: .55 },
        { opacity: 0, transform: "translateX(28px)", height: "0px", marginBottom: "-6px", paddingTop: "0px", paddingBottom: "0px" },
      ], { duration: 280, easing: E_IN, fill: "forwards" }).onfinish = () => paintPanels();
    } else {
      paintPanels();
    }
  }
  async function askLogout(title, body, okLabel) {
    const k = await C.KIT.confirm({ ic: "kick", tone: "acc", title, body, btns: [{ k: "cancel", label: "取消" }, { k: "ok", label: okLabel, tone: "acc" }] });
    if (k === "ok") {
      S.audit.unshift({ ev: "logout", ts: "刚刚", ip: "192.168.1.42", detail: "当前设备已退出登录", warn: false });
      paintPanels();
    }
  }

  // ---- 换地址的菜单 ----
  let dm = null;
  function openMenu(btn) {
    if (dm && dm._btn === btn) { closeMenu(); return; }
    closeMenu(true);
    const m = dm = Object.assign(document.createElement("div"), { className: "sr-dm enter" });
    m.setAttribute("role", "menu");
    m.innerHTML = S.ips.map((ip, i) => `<div class="sr-it${i === S.ip ? " here" : ""}" role="menuitemradio" aria-checked="${i === S.ip}" data-i="${i}"><span>${esc(ip)}</span>`
      + (i === S.ip ? `<i data-ic="check"></i>` : "") + `</div>`).join("");
    document.body.appendChild(hy(m));
    const b = btn.getBoundingClientRect();
    m.style.left = Math.round(Math.max(8, b.right + 5 - m.offsetWidth)) + "px";
    m.style.top = Math.round(b.bottom + 6) + "px";
    m._btn = btn; btn.classList.add("open"); btn.setAttribute("aria-expanded", "true");
    m.addEventListener("click", e => {
      const it = e.target.closest(".sr-it"); if (!it || it.classList.contains("here")) return;
      closeMenu(); pickIP(+it.dataset.i);
    });
  }
  function closeMenu(now) {
    if (!dm) return; const m = dm; dm = null;
    m._btn?.classList.remove("open"); m._btn?.setAttribute("aria-expanded", "false");
    if (now) { m.remove(); return; }
    m.classList.remove("enter"); m.classList.add("leave"); setTimeout(() => m.remove(), 90);
  }
  document.addEventListener("pointerdown", e => { if (dm && !e.target.closest?.(".sr-dm") && !e.target.closest?.('[data-sr-act="ips"]')) closeMenu(); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Escape" && dm) closeMenu(); });
  document.addEventListener("scroll", () => closeMenu(true), true);

  // ================= 事件 =================
  function onClick(e) {
    const b = e.target.closest("[data-sr-act]"); if (!b) return;
    switch (b.dataset.srAct) {
      case "toggle": toggle(); break;
      case "fread": S.fread = !S.fread; if (!S.fread) S.fwrite = false; paintFiles(); break;
      case "fwrite": S.fwrite = !S.fwrite; if (S.fwrite) S.fread = true; paintFiles(); break;
      case "save": e.preventDefault(); savePw(); break;
      case "copy": copy(b, url()); break;
      case "fw": copy(b, FW_WIN); break;
      case "cli": copy(b, CLI_CMD); break;
      case "ips": openMenu(b); break;
      case "kick": kickSession(b.dataset.sid, b); break;
      case "selfout":
      case "logout": askLogout("退出当前登录？", "将结束当前浏览器会话，下次打开管理页需重新输入访问密码。", "退出登录"); break;
      case "seen": S.unseen = 0; paintPanels(); break;
      case "refresh":
        b.firstElementChild?.animate([{ transform: "none" }, { transform: "rotate(360deg)" }], { duration: 480, easing: SLIDE });
        paintPanels();
        break;
    }
  }
  function onKey(e) {
    if (e.key !== "Enter" || !e.target.closest?.(".sr-in")) return;
    e.preventDefault(); savePw();
  }
  function onInput(e) {
    const cur = e.target.closest?.(".sr-cur-in");
    if (cur) { S.curDraft = e.target.value; cur.classList.remove("bad"); $(".sr-cur-msg", cur).textContent = ""; return; }
    const box = e.target.closest?.(".sr-in"); if (!box) return;
    S.draft = e.target.value;
    box.classList.remove("bad"); box.classList.toggle("dirty", !!e.target.value);
    if (e.target.value) untick($(".sr-save", box));
    paintHold(root());
  }

  window.SETTINGS_SECS.remote = { html, mount, dirty: () => (S && S.draft ? 1 : 0), save: savePw, discard: discardPw };
})();
