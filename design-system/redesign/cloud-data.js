// 「云服务器」草图的示例数据（12-15 第一稿），cloud.html（外壳和连接状态）和 settings-cloud.js（设置 → 云服务器）共用一份。
// 说明文档：docs/计划/2026-12-15-云服务器连接-草图说明.md。
//
// 全是假的：地址用文档专用的保留段（203.0.113.x、198.51.100.x 不会是谁的真服务器），家里那台用常见的局域网段；
// 证书指纹、SSH 主机密钥指纹是随手写的，只照真格式排：
//   · 证书指纹照 Linux 版 `minedeck setup` / `minedeck tls-regen` 打出来的样子：证书 DER 的 SHA-256，大写十六进制两位一组、冒号隔开（32 组）。
//   · SSH 主机密钥指纹照 OpenSSH 的样子：「SHA256:」加 43 个字符的 Base64（`ssh-keygen -lf` 打出来的那一串）。
// 草图里添加、编辑、删除的结果存在 sessionStorage（关掉标签页就回到这份示例），外壳和设置页在同一个标签页里看到的是同一份。
(() => {
  const SAMPLE = [
    { id: "tokyo", name: "东京 VPS", via: "url", url: "https://203.0.113.10:27333", remember: true, tls: "self" },
    { id: "hz", name: "杭州 VPS", via: "ssh", host: "198.51.100.24", sshPort: 22, user: "ubuntu", auth: "key", key: "C:\\Users\\steve\\.ssh\\id_ed25519", mdPort: "", remember: true },
    { id: "home", name: "家里的小主机", via: "url", url: "http://192.168.1.20:27333", remember: true, tls: "none" },
  ];
  const KEY = "md-cloud-sketch-servers";
  const load = () => { try { const v = JSON.parse(sessionStorage.getItem(KEY)); if (Array.isArray(v)) return v; } catch { /* 草图里坏了就用示例 */ } return SAMPLE.map(s => ({ ...s })); };
  // 每次都从 sessionStorage 重读：外壳和框里的设置页各有一份脚本，框里改了，外壳下一次读就是新的
  let list = load();
  const fresh = () => (list = load());
  const save = () => { try { sessionStorage.setItem(KEY, JSON.stringify(list)); } catch { /* 存不下照样能看 */ } };
  // 地址怎么写：网址连法写网址本身；SSH 写「用户@主机」，端口不是 22 时带上
  const addr = s => s.via === "url" ? s.url : `${s.user}@${s.host}${+s.sshPort && +s.sshPort !== 22 ? ":" + s.sshPort : ""}`;
  // 管理端口（连不上时那句话里要说放行哪个端口）：网址里写了就用写的，https 没写是 443、http 没写是 80；SSH 连法放行的是 SSH 端口
  const mgmtPort = s => {
    if (s.via === "ssh") return +s.sshPort || 22;
    try { const u = new URL(s.url); return +u.port || (u.protocol === "https:" ? 443 : 80); } catch { return 27333; }
  };
  window.CLOUD_DATA = {
    get list() { return fresh(); },
    find: id => fresh().find(s => s.id === id) || null,
    addr, mgmtPort,
    put(s) { fresh(); const i = list.findIndex(x => x.id === s.id); if (i >= 0) list[i] = s; else list.push(s); save(); },
    remove(id) { list = fresh().filter(s => s.id !== id); save(); },
    clear() { list = []; save(); },
    reset() { list = SAMPLE.map(s => ({ ...s })); try { sessionStorage.removeItem(KEY); } catch { /* 同上 */ } },
    newId: () => "s" + Date.now().toString(36),
    // 指纹（示例）。cert 是这一次连上去看到的证书，certOld 是上一次记下的（指纹变了那一屏左右对照）
    cert: "3F:9A:C2:51:7E:08:B4:D6:1C:93:A7:5E:F2:40:8B:6D:E1:27:5C:BA:94:0F:D3:68:A2:1B:7F:C5:39:E8:06:4D",
    certOld: "A4:17:6B:E0:3C:92:5F:D8:21:7A:C6:0E:B3:48:9D:F5:62:1C:8E:37:D0:A9:4B:F6:15:C2:7E:03:98:5A:E4:B1",
    hostKey: { type: "ED25519", fp: "SHA256:k3Vq9mX2bR7tL0pW8yZc4nF6hJ1sD5gA2eQ7uT9oIwE" },
    hostKeyOld: { type: "ED25519", fp: "SHA256:Zt4Hc8Lw1Qp6Rb0Vy3Kn9Xs2Fd7Gm5Ja4Ue8Ti1Oo6Y" },
  };
})();
