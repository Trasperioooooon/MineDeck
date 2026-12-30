// 「端口配置」：输入框、右边的记号、下面一行说明。新建和导入的四条路共用。
//   没填对：标红，写出范围。
//   后端说占着、没建成（409）：标红，优先显示后端消息。
//   撞了：自己的哪台服务器也用它（停着的也算）、正被哪个程序占着。只提醒，不标红也不拦——两台不同时开、
//   那个程序关掉以后，这个端口都能用。

import { isLeft } from "../../core/api.js";
import { servers } from "../../core/data.js";
import { h, tr } from "../../core/dom.js";
import { icon } from "../../lib/icons.js";
import { shake } from "../../kit/shake.js";
import { setTip } from "../../kit/tip.js";

export function validPortNum(raw) {
  const s = String(raw ?? "").trim();
  if (!/^\d+$/.test(s)) return 0;
  const n = Number(s);
  return n >= 1 && n <= 65535 ? n : 0;
}

/**
 * opts：
 *   ctx        这一步的 ctx（查占用、跟着服务器列表变）
 *   id         输入框的 id
 *   value      现在填的
 *   busy       后端说占着的那句话（409 退回这一步时给），改一个字就不算了
 *   original   接管时原来配置里的端口：改过了右边画一支笔
 *   hint(n)    没撞时说明里写的话（可选）
 *   onInput(raw)
 * 返回 { el, setValue(raw), reject() }：reject 是没填对、被后端退回时晃一下并落光标。
 */
export function createPortField({ ctx, id, value = "", busy = "", original = 0, hint = null, onInput }) {
  let raw = String(value ?? "");
  let taken = ""; // 查到占着这个端口的程序那句话
  let seq = 0;

  const input = h("input", {
    type: "text",
    id,
    class: "s3-inp",
    inputmode: "numeric",
    value: raw,
    "aria-label": tr("create.port.aria", "端口配置"),
    oninput: () => {
      raw = input.value.trim();
      busy = "";
      taken = "";
      seq++;
      paint();
      onInput(raw);
    },
    onblur: () => check(),
  });
  const mark = h("label", { class: "s3-ist", for: id });
  const note = h("div", { class: "s3-fld-note" });
  const el = h("div", { class: "s3-fld s3-g-port" },
    h("label", { class: "s3-fld-lb", for: id, text: tr("create.port.label", "端口配置") }),
    h("div", { class: "s3-iwrap" }, input, mark),
    note,
  );

  // 自己的服务器：列表里就有，停着的也查得到（端口查询只看得到正开着的）
  const ownerOf = n => (Array.isArray(servers.value) ? servers.value : []).find(s => s && Number(s.connectPort ?? s.port) === n);

  function paint() {
    const n = validPortNum(raw);
    const own = n ? ownerOf(n) : null;
    const clash = own ? tr("create.port.shared", "与「{name}」端口相同，不能同时运行", { name: own.name }) : taken;
    const bad = !n || !!busy;
    input.classList.toggle("is-bad", bad);
    mark.className = "s3-ist" + (bad ? " is-bad" : clash || (original > 0 && n !== original) ? " is-chg" : "");
    if (!n) {
      mark.textContent = tr("create.port.range", "1～65535");
      setTip(mark, tr("create.port.invalid", "请输入 1～65535 的整数"));
    } else if (busy || clash) {
      mark.innerHTML = icon("warn");
      setTip(mark, "");
    } else if (original > 0 && n !== original) {
      mark.innerHTML = icon("pencil");
      setTip(mark, `端口已从原配置 ${original} 改为 ${n}`);
    } else {
      mark.innerHTML = icon("check");
      setTip(mark, tr("create.port.available", "端口可用"));
    }
    note.textContent = !n ? "" : busy || clash || (hint && hint(n)) || "";
    setTip(note, note.textContent); // 框窄、服务器名又长时只显示三行，全文在悬停里
    note.className = "s3-fld-note" + (busy ? " is-bad" : clash ? " is-warn" : "");
  }

  function check() {
    const n = validPortNum(raw);
    if (!n) return;
    const my = ++seq;
    ctx.api.get(`/api/ports/${n}?proto=tcp`).then(res => {
      if (my !== seq) return;
      const tcp = res && res.tcp;
      const who = tcp && tcp.free === false ? (tcp.owners || [])[0] || {} : null;
      const port = String(n);
      if (!who) taken = "";
      else if (who.instance) taken = tr("create.port.server", "端口 {port} 已被「{owner}」占用", { port, owner: who.instance });
      else if (who.process) taken = tr("create.port.process", "端口 {port} 已被 {process} 占用", { port, process: who.process });
      else taken = tr("create.port.occupied", "端口 {port} 已被占用", { port });
      paint();
    }).catch(e => { if (!isLeft(e)) { /* 查不到就不提醒 */ } });
  }

  paint();
  check();
  ctx.sub(servers, paint);

  return {
    el,
    setValue(v) {
      raw = String(v ?? "");
      input.value = raw;
      taken = "";
      paint();
      check();
    },
    reject() {
      paint();
      shake(input);
      input.focus();
    },
  };
}
