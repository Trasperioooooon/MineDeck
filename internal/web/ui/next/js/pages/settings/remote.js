// 全局设置 -> 手机远程管理（MASTER 第 4.2、6、12 节；B5-14）。
// 左栏：总开关（未设密码时点击即就地拦下并记住想开）、访问密码（离开前未保存拦）、放行防火墙命令。
// 右栏：手机扫码访问二维码（离线 ES 模块 qrSvg 生成，四态切换 + 局域网 IP 排序与切换持久化）。
// 12-16 加：左栏访问密码下面「局域网设备的文件权限」两个开关（PUT /api/files/lan，点了即时生效）。打开「上传、修改和删除文件」时「浏览和下载文件」一起开，
// 关掉「浏览和下载文件」时另一个一起关，以返回值为准。只能在开服的电脑上拨：在局域网打开时两个开关灰着。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { curve, ms, reduced } from "../../core/motion.js";
import { copyText } from "../../kit/copy.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { shake } from "../../kit/shake.js";
import { swapEl } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { qrSvg } from "../../lib/qrcode.js";

const IP_STORE_KEY = "amh_lan_ip";
const DUMMY_QR = "MineDeck";
const CHECK_MS = 1200;

const TIP_ON = "通过局域网内手机、平板或其他电脑的浏览器打开 MineDeck 管理页，需设置访问密码；开启后重启程序生效。\n"
  + "设备需与本机处于同一局域网（同一 Wi-Fi 或路由器）。\n"
  + "供玩家加入游戏的联机地址在各服务器的页头和卡片上，不在此处。";
const TIP_QR = "使用手机相机或浏览器扫码，输入访问密码即可管理；手机需与本机处于同一局域网（同一 Wi-Fi 或路由器）。";
const TIP_IPS = "切换局域网地址：若当前二维码无法访问，可切换其他网卡地址（家用路由器常见为 192.168.x.x）";
const TIP_RESTART = "手机远程管理已开启，重启 MineDeck 后生效；重启后此处将显示扫码地址与二维码。";
const TIP_FW = "若局域网设备仍无法访问，请以管理员身份在 CMD 中运行此命令，放行防火墙端口。";
const NEED_PW = "请先设置访问密码；输入并点击保存后，将同时开启手机远程管理";
const TIP_FREAD = "允许局域网登录的设备在服务器详情的「文件」中浏览、查看和下载服务器文件夹内的文件。转发密钥与 MineDeck 的内部文件仍不可查看。";
const TIP_FWRITE = "允许局域网登录的设备上传、修改、重命名、移动和删除服务器文件夹内的文件。上传插件或模组即允许其在开服时运行，请仅在可信的网络中开启。MineDeck 的内部文件、运行中服务器的存档仍不可修改。";
const FILES_LOCAL_ONLY = "仅可在开服电脑上修改";

function makeIcon(name, cls = "") {
  const wrap = h("span", { html: icon(name, cls) });
  return wrap.firstElementChild;
}

// 局域网 IP 优先级：家用 192.168.* -> 10.* -> 172.16-31.*（多为虚拟网卡）-> 其他 -> 169.254.* 链路本地垫底
function lanIPRank(ip) {
  if (/^192\.168\./.test(ip)) return 0;
  if (/^10\./.test(ip)) return 1;
  if (/^172\.(1[6-9]|2\d|3[01])\./.test(ip)) return 2;
  if (/^169\.254\./.test(ip)) return 4;
  return 3;
}

function rankIPs(list) {
  const uniq = [...new Set((Array.isArray(list) ? list : []).filter(Boolean).map(String))];
  return uniq.sort((a, b) => (lanIPRank(a) - lanIPRank(b)) || a.localeCompare(b));
}

function readSavedIP() {
  try { return localStorage.getItem(IP_STORE_KEY) || ""; } catch { return ""; }
}

function saveIP(ip) {
  try {
    if (ip) localStorage.setItem(IP_STORE_KEY, ip);
    else localStorage.removeItem(IP_STORE_KEY);
  } catch { /* 忽略隐私模式异常 */ }
}

function utf8Bytes(s) {
  return new TextEncoder().encode(String(s || "")).length;
}

export function mount(ctx) {
  let alive = true;
  const st = {
    on: false,
    live: false,
    set: false,
    want: false,
    port: 27333,
    ips: [],
    ipIdx: 0,
    draft: "",
    saving: false,
    lastUnderState: "",
    lastQrUrl: "",
  };

  let saveTickTimer = 0;

  const curUrl = () => (st.ips[st.ipIdx] ? `http://${st.ips[st.ipIdx]}:${st.port}` : "");
  const curState = () => (!st.on ? "off" : !st.live ? "restart" : st.ips.length ? "live" : "noip");
  const fwCmd = () => `netsh advfirewall firewall add rule name="MineDeck" dir=in action=allow protocol=TCP localport=${st.port}`;
  const pwTip = () => (st.set ? "已设置访问密码；如需修改，输入新密码并保存即可" : "开启手机远程管理前必须先设置访问密码");
  const pwPh = () => (st.set ? "已设置（输入新密码可修改）" : "设置访问密码（必填）");
  const pwNeed = () => (st.set ? "请输入新密码" : "请先输入访问密码");
  const tgNeedsPw = () => !st.on && !st.set && !st.draft;
  const qrAria = s => (
    s === "live" ? `访问地址二维码：${curUrl()}`
      : s === "restart" ? "访问地址二维码（重启后生效）"
        : s === "noip" ? "访问地址二维码（未检测到局域网 IP）"
          : "访问地址二维码（未开启）"
  );

  // ---- 左栏 ----
  const sw = createSwitch({
    label: "开启手机远程管理",
    checked: false,
    tip: TIP_ON,
    onChange: next => {
      ctx.run(() => handleToggle(next));
    },
  });
  const swWrap = h("div", { class: "sr-tg-row" }, sw.el);

  const pwLblSpan = h("span", { "data-sr-k": "pwtip", text: "访问密码" });
  const pwInput = h("input", {
    type: "password",
    autocomplete: "new-password",
    spellcheck: "false",
    "aria-label": "访问密码",
  });
  const pwMsg = h("span", { class: "sr-msg" });
  const pwSaveBtn = h("button", {
    type: "button",
    class: "k-btn-ico sr-save",
    "data-sr-act": "save",
    "aria-label": "保存访问密码",
    html: icon("save"),
  });
  const pwBox = h("label", { class: "sr-in" }, pwInput, pwMsg, pwSaveBtn);
  const pwField = h("div", { class: "sr-fld" },
    h("span", { class: "sr-lb" }, pwLblSpan),
    pwBox,
  );

  const fwTextNode = document.createTextNode(fwCmd());
  const fwCopyBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sr-act": "fw",
    "aria-label": "复制防火墙命令",
    "data-tip": "复制",
    html: icon("copy"),
    onclick: () => copyText(fwCmd(), { trigger: fwCopyBtn }),
  });
  const fwBox = h("div", { class: "sr-cmd" }, fwTextNode, fwCopyBtn);
  const fwField = h("div", { class: "sr-fld sr-fw" },
    h("span", { class: "sr-lb" }, h("span", { "data-tip": TIP_FW, text: "放行防火墙" })),
    fwBox,
  );

  // 局域网设备的文件权限：两个开关一行一个（12-16）
  const files = { read: false, write: false, local: true, saving: false };
  const swFRead = createSwitch({ label: "浏览和下载文件", tip: TIP_FREAD, onChange: v => ctx.run(() => setFiles({ read: v })) });
  const swFWrite = createSwitch({ label: "上传、修改和删除文件", tip: TIP_FWRITE, onChange: v => ctx.run(() => setFiles({ write: v })) });
  swFRead.el.dataset.srAct = "fread";
  swFWrite.el.dataset.srAct = "fwrite";
  const filesField = h("div", { class: "sr-fld sr-files" },
    h("span", { class: "sr-lb" }, h("span", { text: "局域网设备的文件权限" })),
    h("div", { class: "sr-ftg" }, swFRead.el),
    h("div", { class: "sr-ftg" }, swFWrite.el),
  );

  const leftCol = h("section", { class: "sr-col", "aria-label": "手机远程管理" }, swWrap, pwField, filesField, fwField);

  // ---- 右栏：扫码区 ----
  const qrBox = h("div", {
    class: "sr-qr is-dim",
    role: "img",
    "aria-label": qrAria("off"),
    html: qrSvg(DUMMY_QR),
  });
  st.lastQrUrl = DUMMY_QR;
  const underEl = h("div", { class: "sr-under", "data-st": "off" });
  const rightCol = h("section", { class: "sr-col", "aria-label": "手机扫码访问" },
    h("span", { class: "sr-lb" }, h("span", { "data-tip": TIP_QR, text: "手机扫码访问" })),
    h("div", { class: "sr-qrw" }, qrBox, underEl),
  );

  const root = h("div", { class: "sr" }, leftCol, rightCol);
  ctx.el.replaceChildren(root);

  // ---- 辅助反馈 ----
  function untickSave() {
    if (!saveTickTimer) return;
    clearTimeout(saveTickTimer);
    saveTickTimer = 0;
    pwSaveBtn.classList.remove("is-done");
    pwSaveBtn.innerHTML = icon("save");
  }

  function tickSave() {
    untickSave();
    pwSaveBtn.classList.add("is-done");
    pwSaveBtn.innerHTML = icon("check");
    saveTickTimer = setTimeout(() => {
      saveTickTimer = 0;
      if (!pwSaveBtn.isConnected) return;
      pwSaveBtn.classList.remove("is-done");
      pwSaveBtn.innerHTML = icon("save");
    }, CHECK_MS);
  }

  function showBad(shortText, fullText) {
    pwBox.classList.add("is-bad");
    pwMsg.textContent = shortText;
    setTip(pwMsg, fullText || shortText);
    shake(pwBox);
    pwInput.focus();
  }

  function clearBad() {
    pwBox.classList.remove("is-bad");
    pwMsg.textContent = "";
    setTip(pwMsg, "");
  }

  // ---- 绘左栏与灰态 ----
  function paintHoldState() {
    if (st.draft) {
      pwSaveBtn.removeAttribute("aria-disabled");
      setTip(pwSaveBtn, "保存");
    } else {
      pwSaveBtn.setAttribute("aria-disabled", "true");
      setTip(pwSaveBtn, pwNeed());
    }
    if (tgNeedsPw()) {
      sw.btn.setAttribute("aria-disabled", "true");
      setTip(sw.btn, NEED_PW);
    } else {
      sw.btn.removeAttribute("aria-disabled");
      setTip(sw.btn, TIP_ON);
    }
  }

  function paintLeft() {
    sw.setChecked(st.on, { silent: true });
    if (pwInput.placeholder !== pwPh()) pwInput.placeholder = pwPh();
    setTip(pwLblSpan, pwTip());
    pwBox.classList.toggle("is-dirty", !!st.draft);
    fwTextNode.nodeValue = fwCmd();
    paintHoldState();
  }

  // ---- 绘右栏（二维码 + 下方地址/状态） ----
  let qrSeq = 0;
  function paintQrContent(text, animate) {
    if (st.lastQrUrl === text && qrBox.firstElementChild) return;
    st.lastQrUrl = text;
    qrBox.dataset.u = text;
    const seq = ++qrSeq;
    const oldSvg = qrBox.firstElementChild;
    if (!animate || reduced() || !oldSvg || typeof oldSvg.animate !== "function") {
      qrBox.innerHTML = qrSvg(text);
      return;
    }
    const out = oldSvg.animate([{ opacity: 1 }, { opacity: 0 }], {
      duration: ms("--dur-out") || 90,
      easing: curve("--ease-in"),
      fill: "forwards",
    });
    out.finished.then(() => {
      if (seq !== qrSeq || !qrBox.isConnected) return;
      qrBox.innerHTML = qrSvg(text);
      const nextSvg = qrBox.firstElementChild;
      if (nextSvg && typeof nextSvg.animate === "function") {
        nextSvg.animate([{ opacity: 0 }, { opacity: 1 }], {
          duration: ms("--dur-in") || 220,
          easing: curve("--ease-out"),
        });
      }
    }, () => {});
  }

  function buildUnderNode(s) {
    if (s === "live") {
      const u = curUrl();
      const urlSpan = h("span", { class: "sr-u", text: u });
      const copyBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "data-sr-act": "copy",
        "aria-label": "复制访问地址",
        "data-tip": "复制",
        html: icon("copy"),
        onclick: () => copyText(curUrl(), { trigger: copyBtn }),
      });
      const ipBtn = st.ips.length > 1
        ? h("button", {
            type: "button",
            class: "k-btn-ico",
            "data-sr-act": "ips",
            "aria-label": "切换局域网地址",
            "aria-haspopup": "menu",
            "aria-expanded": "false",
            "data-tip": TIP_IPS,
            html: icon("chevronDown", "sr-chev"),
            onclick: () => {
              openMenu(ipBtn, st.ips.map((ip, idx) => ({
                label: ip,
                mono: true,
                checked: idx === st.ipIdx,
                onSelect: () => {
                  if (idx === st.ipIdx) return;
                  st.ipIdx = idx;
                  saveIP(ip);
                  paintRight(true);
                },
              })), { align: "right", minWidth: 180 });
            },
          })
        : null;
      return h("div", { class: "sr-url" }, urlSpan, copyBtn, ipBtn);
    }
    if (s === "restart") {
      return h("div", { class: "sr-note" },
        makeIcon("info"),
        h("span", { "data-tip": TIP_RESTART, text: "重启 MineDeck 后生效" }),
      );
    }
    if (s === "noip") {
      return h("div", { class: "sr-note" },
        makeIcon("warn"),
        h("span", { text: "未检测到本机局域网 IP，请确认已连接网络。" }),
      );
    }
    return null;
  }

  function paintRight(animate = false) {
    const s = curState();
    const live = s === "live";
    if (live) {
      const wasDim = qrBox.classList.contains("is-dim");
      paintQrContent(curUrl(), animate && !wasDim);
    } else {
      closeMenu({ instant: true });
    }
    qrBox.classList.toggle("is-dim", !live);
    qrBox.setAttribute("aria-label", qrAria(s));

    if (st.lastUnderState !== s) {
      st.lastUnderState = s;
      underEl.dataset.st = s;
      const node = buildUnderNode(s);
      if (animate) {
        swapEl(underEl, el => {
          if (node) el.replaceChildren(node);
          else el.replaceChildren();
        });
      } else {
        if (node) underEl.replaceChildren(node);
        else underEl.replaceChildren();
      }
    } else if (live) {
      const uEl = underEl.querySelector(".sr-u");
      const targetUrl = curUrl();
      if (uEl && uEl.textContent !== targetUrl) {
        if (animate) swapEl(uEl, targetUrl);
        else uEl.textContent = targetUrl;
      }
    }
  }

  // ---- 局域网设备的文件权限 ----
  function paintFiles() {
    swFRead.setChecked(files.read, { silent: true });
    swFWrite.setChecked(files.write, { silent: true });
    const why = files.local ? "" : FILES_LOCAL_ONLY;
    swFRead.setDisabled(!!why, why);
    swFWrite.setDisabled(!!why, why);
    if (!why) { swFRead.setTip(TIP_FREAD); swFWrite.setTip(TIP_FWRITE); }
  }
  // 拨一个：先照联动的规矩把两个开关拨好（看着即时），再存；存完以返回值为准，没存成拨回去
  async function setFiles(patch) {
    if (files.saving || !files.local) { paintFiles(); return; }
    const prev = { read: files.read, write: files.write };
    if ("read" in patch) { files.read = !!patch.read; if (!files.read) files.write = false; }
    if ("write" in patch) { files.write = !!patch.write; if (files.write) files.read = true; }
    paintFiles();
    files.saving = true;
    try {
      const r = await ctx.api.put("/api/files/lan", patch);
      if (!alive) return;
      if (r && typeof r === "object") { files.read = !!r.read; files.write = !!r.write; }
      paintFiles();
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!alive) return;
      Object.assign(files, prev);
      paintFiles();
      if (!isLeft(e)) toastErr("保存局域网设备的文件权限失败", e);
    } finally {
      files.saving = false;
    }
  }

  // ---- 交互：开关 / 保存密码 / 放弃 ----
  async function handleToggle(turnOn) {
    if (st.saving) {
      sw.setChecked(st.on, { silent: true });
      return;
    }
    const v = pwInput.value;
    if (turnOn && !st.set && !v) {
      sw.setChecked(false, { silent: true });
      st.want = true;
      showBad("请先设置访问密码", NEED_PW);
      return;
    }
    const body = { listenLan: turnOn };
    if (v) {
      if (utf8Bytes(v) > 72) {
        sw.setChecked(st.on, { silent: true });
        showBad("最长 72 字节", "密码不可用（最长 72 字节）");
        return;
      }
      body.lanPassword = v;
    }
    st.saving = true;
    try {
      await ctx.api.put("/api/config", body);
      if (!alive) return;
      if (body.lanPassword) {
        st.set = true;
        st.draft = "";
        pwInput.value = "";
        clearBad();
        tickSave();
      }
      st.on = turnOn;
      st.want = false;
      paintLeft();
      paintRight(true);
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!alive) return;
      sw.setChecked(st.on, { silent: true });
      if (!isLeft(e)) toastErr("保存手机远程管理设置失败", e);
    } finally {
      st.saving = false;
    }
  }

  async function savePw() {
    if (st.saving) return false;
    const v = pwInput.value;
    if (!v) {
      showBad(pwNeed());
      return false;
    }
    if (utf8Bytes(v) > 72) {
      showBad("最长 72 字节", "密码不可用（最长 72 字节）");
      return false;
    }
    const body = { lanPassword: v };
    if (st.want) body.listenLan = true;
    st.saving = true;
    try {
      await ctx.api.put("/api/config", body);
      if (!alive) return true;
      st.set = true;
      st.draft = "";
      pwInput.value = "";
      clearBad();
      tickSave();
      if (st.want) {
        st.on = true;
        st.want = false;
      }
      paintLeft();
      paintRight(true);
      await appInfo.refresh().catch(() => {});
      return true;
    } catch (e) {
      if (!alive) return false;
      if (!isLeft(e)) showBad("保存失败", (e && e.message) || "保存访问密码失败");
      return false;
    } finally {
      st.saving = false;
    }
  }

  function discardPw() {
    st.draft = "";
    st.want = false;
    pwInput.value = "";
    clearBad();
    paintLeft();
  }

  pwInput.addEventListener("input", () => {
    st.draft = pwInput.value;
    clearBad();
    pwBox.classList.toggle("is-dirty", !!st.draft);
    if (st.draft) untickSave();
    paintHoldState();
  });
  pwInput.addEventListener("keydown", e => {
    if (e.key === "Enter") {
      e.preventDefault();
      ctx.run(() => savePw());
    }
  });
  pwSaveBtn.addEventListener("click", e => {
    e.preventDefault();
    ctx.run(() => savePw());
  });

  // 离开前未保存拦（仅有未保存密码输入时拦截）
  ctx.guard({
    dirty: () => (st.draft ? 1 : 0),
    save: savePw,
    discard: discardPw,
  });

  // ---- 同步 appInfo ----
  const syncInfo = info => {
    if (!info || typeof info !== "object") return;
    const cfg = info.config || {};
    st.on = !!cfg.listenLan;
    st.live = info.lanActive !== undefined ? !!info.lanActive : st.on;
    st.set = !!info.lanSet;
    st.port = Number(info.port) || 27333;
    if (!files.saving) {
      files.read = !!cfg.lanFilesRead;
      files.write = !!cfg.lanFilesWrite;
    }
    files.local = info.local !== false;
    paintFiles();

    const prevIP = st.ips[st.ipIdx] || readSavedIP();
    st.ips = rankIPs(info.ips);
    const hitIdx = prevIP ? st.ips.indexOf(prevIP) : -1;
    st.ipIdx = hitIdx >= 0 ? hitIdx : 0;

    paintLeft();
    paintRight(false);
  };

  ctx.sub(appInfo, syncInfo);
  paintFiles();
  paintLeft();
  paintRight(false);
  ctx.run(() => appInfo.load().then(syncInfo));

  return {
    unmount() {
      alive = false;
      clearTimeout(saveTickTimer);
      closeMenu({ instant: true });
    },
  };
}
