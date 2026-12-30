// 外壳弹窗、关窗确认、局域网 401 登录框、标题栏关闭拦截、防拖放另开小窗与仿真后端补齐测试
"use strict";

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

// 仅在故意制造 HTTP 401/429/500 的用例里放过浏览器自带的 Failed to load resource 控制台记录，其余报错照常失败
function assertOnlyNetworkErrors(t) {
  const unexpected = t.errors.filter(e => !/^控制台：Failed to load resource:/.test(e));
  t.eq(unexpected, [], "不应出现未预期页面或脚本报错");
  t.allowErrors = true;
}

module.exports = {
  "离开前拦弹窗：文案、三键样式、默认聚焦保存与三种返回值": async t => {
    const page = await t.open("#/", { theme: "dark" });
    await ready(page);

    // 1. 多项修改：380 宽、标题、正文、三键样式、默认聚焦「保存」且带常显细框
    await page.evaluate(async () => {
      const { askLeave } = await import("./js/shell/guard.js");
      window.__askLeave = askLeave;
      window.__p1 = askLeave({ count: 3 });
    });
    await page.waitForSelector(".k-dlg");
    const info1 = await page.evaluate(() => {
      const dlg = document.querySelector(".k-dlg");
      const btns = [...dlg.querySelectorAll(".k-dlg-acts .k-btn")];
      return {
        w: Math.round(dlg.getBoundingClientRect().width),
        title: dlg.querySelector(".k-dlg-title")?.textContent,
        body: dlg.querySelector(".k-dlg-body")?.textContent,
        btns: btns.map(b => [b.dataset.key, b.textContent, b.className]),
        focusKey: document.activeElement?.dataset.key,
        hasFk: document.activeElement?.classList.contains("k-fk"),
      };
    });
    t.eq(info1.w, 380, "离开前拦弹窗宽 380");
    t.eq(info1.title, "有未保存的修改", "标题");
    t.eq(info1.body, "当前页面有 3 项修改尚未保存。", "多项正文");
    t.eq(info1.btns.map(x => [x[0], x[1]]), [
      ["cancel", "取消"],
      ["discard", "不保存"],
      ["save", "保存"],
    ], "三键键名与文案");
    t.ok(info1.btns[1][2].includes("k-btn-sdg"), "「不保存」应为浅危险按钮");
    t.ok(info1.btns[2][2].includes("k-btn-pri"), "「保存」应为主按钮");
    t.eq([info1.focusKey, info1.hasFk], ["save", true], "默认聚焦「保存」并常显细框");

    await page.click('[data-key="save"]');
    t.eq(await page.evaluate(() => window.__p1), "save", "点「保存」返回 save");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "弹窗收起");

    // 2. 单项修改 + 点「不保存」
    await page.evaluate(() => { window.__p2 = window.__askLeave({ count: 1 }); });
    await page.waitForSelector(".k-dlg");
    t.eq(await page.textContent(".k-dlg-body"), "当前页面有修改尚未保存。", "单项正文不带项数");
    await page.click('[data-key="discard"]');
    t.eq(await page.evaluate(() => window.__p2), "discard", "点「不保存」返回 discard");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "弹窗收起");

    // 3. 无参数 + Esc 取消
    await page.evaluate(() => { window.__p3 = window.__askLeave(); });
    await page.waitForSelector(".k-dlg");
    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => window.__p3), "cancel", "Esc 返回 cancel");
  },

  "关窗确认（tray: true）：框弹出来就回 hostCloseAck、不叠二层、记住开关同步 appInfo 与保存失败兜底": async t => {
    const page = await t.open("#/", { host: true, theme: "dark" });
    await ready(page);
    await t.until(() => page.evaluate(() => typeof window.__mdCloseAsk === "function"), "__mdCloseAsk 已挂载");
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady 来过了（画完两帧才发，机器忙时会晚于下面清空记录）");
    // 先把 minimizeToTray 置为 false，等 appInfo 读完
    await page.evaluate(async () => {
      const { api } = await import("./js/core/api.js");
      const { appInfo } = await import("./js/core/data.js");
      const cfg = await api.put("/api/config", { minimizeToTray: false });
      await appInfo.load();
      appInfo.set({ ...appInfo.value, config: { ...appInfo.value.config, ...cfg } });
      window.__appInfo = appInfo;
      window.__host.length = 0;
    });

    // 1. 触发 __mdCloseAsk({ tray: true, running: 2 })
    await page.evaluate(() => { window.__mdCloseAsk({ tray: true, running: 2 }); });
    await page.waitForSelector(".k-dlg");
    const snap = await page.evaluate(() => {
      const dlg = document.querySelector(".k-dlg");
      const swBtn = dlg.querySelector(".k-sw");
      const swLbl = dlg.querySelector(".k-sw-lbl");
      const btns = [...dlg.querySelectorAll(".k-dlg-acts .k-btn")];
      return {
        host: [...window.__host],
        w: Math.round(dlg.getBoundingClientRect().width),
        title: dlg.querySelector(".k-dlg-title")?.textContent,
        body: dlg.querySelector(".k-dlg-body")?.textContent,
        swLabel: swLbl?.textContent,
        swTip: swBtn?.dataset.tip,
        btns: btns.map(b => [b.dataset.key, b.textContent, b.dataset.tip || "", b.className]),
        focusKey: document.activeElement?.dataset.key,
        hasFk: document.activeElement?.classList.contains("k-fk"),
      };
    });
    t.eq(snap.host, ["hostCloseAck"], "关窗确认弹出来时已回 hostCloseAck");
    t.eq(snap.w, 460, "关窗确认框宽 460");
    t.eq(snap.title, "有 2 台服务器正在运行", "标题");
    t.eq(snap.body, "退出 MineDeck 会先停止它们并保存世界。", "多台正文");
    t.eq([snap.swLabel, snap.swTip], ["以后关窗都最小化到托盘", "可在「设置 → 关于与其他」修改"], "记住开关文案与悬停");
    t.eq(snap.btns.map(b => [b[0], b[1], b[2]]), [
      ["cancel", "取消", ""],
      ["quit", "停止服务器并退出", ""],
      ["tray", "最小化到托盘", "服务器继续运行，点托盘图标恢复窗口"],
    ], "三键文案与悬停");
    t.ok(snap.btns[1][3].includes("k-btn-sdg"), "停止退出为浅危险键");
    t.ok(snap.btns[2][3].includes("k-btn-pri"), "最小化到托盘为主键");
    t.eq([snap.focusKey, snap.hasFk], ["tray", true], "tray=true 默认聚焦「最小化到托盘」");

    // 2. 弹窗已开着时再次触发：仍回 hostCloseAck、不叠第二个、重新聚焦安全按钮「最小化到托盘」
    await page.focus('[data-key="quit"]');
    await page.evaluate(() => { window.__mdCloseAsk({ tray: true, running: 2 }); });
    const dup = await page.evaluate(() => ({
      dlgs: document.querySelectorAll(".k-dlg").length,
      acks: window.__host.filter(x => x === "hostCloseAck").length,
      focusKey: document.activeElement?.dataset.key,
    }));
    t.eq(dup, { dlgs: 1, acks: 2, focusKey: "tray" }, "重复触发不叠框且重新聚焦安全按钮");

    // 3. 点取消不隐藏不退出
    await page.click('[data-key="cancel"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "取消后收起");
    t.eq(await page.evaluate(() => window.__host.filter(x => x !== "hostCloseAck")), [], "取消后不调 winHide/winQuit");

    // 4. 单台运行 + 勾选「以后关窗都最小化到托盘」→ 保存配置、同步 appInfo 缓存并调 hostWinHide
    await page.evaluate(() => { window.__host.length = 0; window.__mdCloseAsk({ tray: true, running: 1 }); });
    await page.waitForSelector(".k-dlg");
    t.eq(await page.textContent(".k-dlg-title"), "有 1 台服务器正在运行", "单台标题");
    t.eq(await page.textContent(".k-dlg-body"), "退出 MineDeck 会先停止它并保存世界。", "单台正文用「它」");
    await page.click(".k-sw");
    await page.click('[data-key="tray"]');
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinHide")), "应调 hostWinHide");
    t.eq(t.mock.state.config.minimizeToTray, true, "后端配置 minimizeToTray 已置为 true");
    t.eq(await page.evaluate(() => window.__appInfo.value.config.minimizeToTray), true, "appInfo 缓存已同步");
    t.eq(await page.evaluate(() => window.__host), ["hostCloseAck", "hostWinHide"], "宿主调用顺序");

    // 5. 勾选记住但 PUT /api/config 失败时：弹「无法保存设置」提示，仍照常 hostWinHide
    await page.route("**/api/config", r => r.request().method() === "PUT"
      ? r.fulfill({ status: 500, contentType: "application/json; charset=utf-8", body: JSON.stringify({ ok: false, error: "磁盘已满" }) })
      : r.continue());
    await page.evaluate(() => { window.__host.length = 0; window.__mdCloseAsk({ tray: true, running: 1 }); });
    await page.waitForSelector(".k-dlg");
    await page.click(".k-sw");
    await page.click('[data-key="tray"]');
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinHide")), "保存失败后仍调 hostWinHide");
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.ok((await page.textContent("#toasts .k-toast.is-err")).includes("无法保存设置"), "保存失败应弹「无法保存设置」提示");
    assertOnlyNetworkErrors(t);
  },

  "关窗确认（tray: false 与 running=0）：换行提示、默认聚焦取消、停止退出与无运行服直接退出": async t => {
    const page = await t.open("#/", { host: true, theme: "light" });
    await ready(page);
    await t.until(() => page.evaluate(() => typeof window.__mdCloseAsk === "function"), "__mdCloseAsk 已挂载");
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady 来过了（画完两帧才发，机器忙时会晚于下面清空记录）");
    await page.evaluate(() => { window.__host.length = 0; });

    // 1. tray: false
    await page.evaluate(() => { window.__mdCloseAsk({ tray: false, running: 2 }); });
    await page.waitForSelector(".k-dlg");
    const info = await page.evaluate(() => {
      const dlg = document.querySelector(".k-dlg");
      const btns = [...dlg.querySelectorAll(".k-dlg-acts .k-btn")];
      return {
        host: [...window.__host],
        title: dlg.querySelector(".k-dlg-title")?.textContent,
        hasBr: !!dlg.querySelector(".k-dlg-body br"),
        body: dlg.querySelector(".k-dlg-body")?.textContent,
        switches: dlg.querySelectorAll(".k-sw").length,
        btns: btns.map(b => [b.dataset.key, b.textContent, b.className]),
        focusKey: document.activeElement?.dataset.key,
        hasFk: document.activeElement?.classList.contains("k-fk"),
      };
    });
    t.eq(info.host, ["hostCloseAck"], "先回 hostCloseAck");
    t.eq(info.title, "有 2 台服务器正在运行", "标题");
    t.ok(info.hasBr, "tray=false 正文应换行");
    t.eq(info.body, "退出 MineDeck 会先停止它们并保存世界。托盘图标不可用，这次只能停止服务器并退出。", "正文两句完整");
    t.eq(info.switches, 0, "tray=false 不显示托盘开关");
    t.eq(info.btns.map(b => [b[0], b[1]]), [["cancel", "取消"], ["quit", "停止服务器并退出"]], "仅保留取消与停止退出");
    t.ok(info.btns[1][2].includes("k-btn-sdg"), "停止退出为浅危险键");
    t.eq([info.focusKey, info.hasFk], ["cancel", true], "tray=false 默认聚焦「取消」");

    // 再次触发应聚焦安全按钮「取消」
    await page.focus('[data-key="quit"]');
    await page.evaluate(() => { window.__mdCloseAsk({ tray: false, running: 2 }); });
    t.eq(await page.evaluate(() => [document.querySelectorAll(".k-dlg").length, document.activeElement?.dataset.key]), [1, "cancel"], "重复触发不叠框且聚焦取消");

    // 点停止服务器并退出 → hostWinQuit
    await page.click('[data-key="quit"]');
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinQuit")), "应调 hostWinQuit");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "弹窗关闭");

    // 2. running <= 0：没有框要弹，直接 hostWinQuit（不回 hostCloseAck：回执只表示「框弹出来了」）
    await page.evaluate(() => { window.__host.length = 0; window.__mdCloseAsk({ tray: true, running: 0 }); });
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinQuit")), "无运行服直接 hostWinQuit");
    t.eq(await page.evaluate(() => [window.__host, document.querySelectorAll(".k-dlg").length]), [["hostWinQuit"], 0], "无运行服不弹关窗确认框");

    // 3. 页面上原来就开着别的框、又没有没存的修改：那个框不算这次弹出来的，照样不回执
    await page.evaluate(async () => {
      const { confirm } = await import("./js/kit/confirm.js");
      window.__other = confirm({ title: "别的框", okText: "好" });
      window.__host.length = 0;
      window.__mdCloseAsk({ tray: true, running: 0 });
    });
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinQuit")), "照样直接 hostWinQuit");
    t.eq(await page.evaluate(() => window.__host), ["hostWinQuit"], "原来开着的框不算这次的，不回 hostCloseAck");
    await page.keyboard.press("Escape");
  },

  "标题栏关闭键与 __mdCloseAsk 的未保存修改拦截（受 minimizeToTray 控制）": async t => {
    const dirtyHome = `export function mount(ctx) {
      const st = window.__dirty = { count: 2, saved: 0, discarded: 0, saveOK: true };
      ctx.el.textContent = "有未保存修改的测试页";
      ctx.guard({
        dirty: () => st.count,
        save: async () => { st.saved++; await st.hold; if (st.saveOK) st.count = 0; return st.saveOK; },
        discard: () => { st.discarded++; st.count = 0; },
      });
    }`;
    const page = await t.open("#/", {
      host: true,
      theme: "dark",
      setup: async ctx => {
        await ctx.route("**/js/pages/home/index.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: dirtyHome }));
      },
    });
    await page.waitForFunction(() => !!window.__dirty && typeof window.__mdCloseAsk === "function");
    await t.until(() => page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      return !!appInfo.value;
    }), "appInfo 已加载");
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady 来过了（画完两帧才发，可能比数据晚到）");

    // 1. minimizeToTray=false：点标题栏 × 先弹离开前拦
    await page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      appInfo.set({ ...appInfo.value, config: { ...appInfo.value.config, minimizeToTray: false } });
      window.__appInfo = appInfo;
      window.__host.length = 0;
    });
    await page.click("#titlebar .tb-close");
    await page.waitForSelector(".k-dlg");
    t.eq(await page.textContent(".k-dlg-title"), "有未保存的修改", "点标题栏 × 先问离开前拦");
    t.eq(await page.evaluate(() => window.__host), [], "用户未确认前不调 hostWinClose");

    // 选取消 → 不调 hostWinClose，脏状态保留
    await page.click('[data-key="cancel"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "取消收起");
    t.eq(await page.evaluate(() => [window.__host, window.__dirty.count]), [[], 2], "取消后不关窗、保留未保存修改");

    // 再点标题栏 × 选不保存 → discard 后调 hostWinClose
    await page.click("#titlebar .tb-close");
    await page.waitForSelector(".k-dlg");
    await page.click('[data-key="discard"]');
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinClose")), "选不保存后应调 hostWinClose");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "离开前拦弹窗收起");
    t.eq(await page.evaluate(() => [window.__dirty.discarded, window.__dirty.count]), [1, 0], "已丢弃草稿");

    // 2. minimizeToTray=true：点标题栏 × 不拦，直接 hostWinClose（窗口仅藏入托盘，页面仍在）
    await page.evaluate(() => {
      window.__dirty.count = 2;
      window.__appInfo.set({ ...window.__appInfo.value, config: { ...window.__appInfo.value.config, minimizeToTray: true } });
      window.__host.length = 0;
    });
    await page.click("#titlebar .tb-close");
    await t.until(() => page.evaluate(() => window.__host.includes("hostWinClose")), "开着最小化到托盘直接调 hostWinClose");
    t.eq(await page.evaluate(() => document.querySelectorAll(".k-dlg").length), 0, "开着最小化到托盘时不弹离开前拦");

    // 3. __mdCloseAsk 路径：先弹离开前拦（弹出来就回 hostCloseAck）→ 取消则止步；保存通过后再弹关窗确认
    await page.evaluate(() => { window.__host.length = 0; window.__mdCloseAsk({ tray: true, running: 2 }); });
    await page.waitForSelector(".k-dlg");
    t.eq(await page.evaluate(() => [window.__host, document.querySelector(".k-dlg-title")?.textContent]),
      [["hostCloseAck"], "有未保存的修改"], "__mdCloseAsk 先弹离开前拦，弹出来就应答宿主");
    await page.click('[data-key="cancel"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "取消后收起");
    t.eq(await page.evaluate(() => [window.__host, document.querySelectorAll(".k-dlg").length]), [["hostCloseAck"], 0], "取消未保存弹窗后不再弹关窗确认");

    await page.evaluate(() => { window.__host.length = 0; window.__mdCloseAsk({ tray: true, running: 2 }); });
    await page.waitForSelector(".k-dlg");
    t.eq(await page.textContent(".k-dlg-title"), "有未保存的修改", "再次关窗先弹离开前拦");
    // 选了保存、还没存完：这时没有框了，宿主又来问不回执（存不完时宿主等不到回音，下一次关窗直接退出）；存完接着往下问
    const again = () => page.evaluate(() => { window.__mdCloseAsk({ tray: true, running: 2 }); return window.__host; });
    await page.evaluate(() => {
      window.__dirty.hold = new Promise(r => { window.__saveGo = r; });
      window.__host.length = 0;
      document.querySelector('#dialogs [data-key="save"]').click();
      window.__mdCloseAsk({ tray: true, running: 2 }); // 框刚开始收
    });
    t.eq(await page.evaluate(() => window.__host), [], "框正在收：不回执");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "框收完");
    t.eq(await again(), [], "还在存：不回执");
    await page.evaluate(() => window.__saveGo());
    await t.until(() => page.evaluate(() => document.querySelector(".k-dlg-title")?.textContent === "有 2 台服务器正在运行"), "保存通过后继续弹出关窗确认");
    t.eq(await page.evaluate(() => [window.__dirty.saved, window.__dirty.count, window.__host]), [1, 0, ["hostCloseAck"]], "已先执行保存，关窗确认弹出来才回执");
    await page.click('[data-key="cancel"]');
  },

  "局域网 401 登录框：照草图的样子、并发去重、无取消键、点遮罩和 Esc 不关、空/错/429 就地报错不弹 toast、正确密码登录恢复": async t => {
    await t.state({ requireLogin: true, lanPassword: "secret" });
    // 首页启动即发起并发 GET /api/instances，与 main.js 的 GET /api/app 同时遇到 401
    const lanHome = `let mounts = 0;
    export function mount(ctx) {
      mounts++;
      window.__lanHome = window.__lanHome || { mounts: 0, list: null };
      window.__lanHome.mounts = mounts;
      ctx.run(async () => {
        try {
          window.__lanHome.list = await ctx.api.get("/api/instances");
        } catch (e) {
          if (!e.needLogin) throw e;
        }
      });
    }`;
    const page = await t.open("#/", {
      host: false,
      token: null,
      theme: "dark",
      setup: async ctx => {
        await ctx.route("**/js/pages/home/index.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: lanHome }));
      },
    });

    await page.waitForSelector(".k-dlg");
    await page.waitForTimeout(100); // 等并发的另一个 401 落定
    const init = await page.evaluate(() => {
      const dlgs = document.querySelectorAll(".k-dlg");
      const dlg = dlgs[0];
      const inp = dlg.querySelector("input");
      const btns = [...dlg.querySelectorAll(".k-dlg-acts .k-btn")];
      const logo = dlg.querySelector(".k-dlg-title .lg-brand-logo");
      return {
        dlgCount: dlgs.length,
        w: Math.round(dlg.getBoundingClientRect().width),
        title: dlg.querySelector(".k-dlg-title")?.textContent,
        logo: logo ? [Math.round(logo.getBoundingClientRect().width), logo.getAttribute("src").endsWith("img/logo-48.png")] : null,
        hasBody: !!dlg.querySelector(".k-dlg-body"),
        label: dlg.querySelector(".k-field-lb")?.textContent.trim() || "",
        note: dlg.querySelector(".k-field-note")?.textContent,
        inputType: inp?.type,
        placeholder: inp?.placeholder,
        autocomplete: inp?.getAttribute("autocomplete"),
        focused: document.activeElement === inp,
        btns: btns.map(b => [b.dataset.key, b.textContent]),
      };
    });
    t.eq(init.dlgCount, 1, "并发 401 只弹一个登录框");
    t.eq(init.w, 360, "登录框宽 360（草图 commons.html）");
    t.eq([init.title, init.logo, init.hasBody], ["MineDeck 手机远程管理", [48, true], false], "栏里第一行是 48 的应用图标加名字，没有别的标题和正文");
    t.eq([init.label, init.note], ["访问密码", "在主机的「设置 → 手机远程管理」里设置"], "「访问密码」和输入框下一行淡字照草图");
    t.eq([init.inputType, init.placeholder, init.autocomplete, init.focused], ["password", "", "current-password", true], "密码框类型、无占位字、current-password 与自动聚焦");
    t.eq(init.btns, [["ok", "登录"]], "隐藏取消键，仅有「登录」主键");

    // 点遮罩、按 Esc 都不关（没有取消键的框）
    await page.mouse.click(20, 120);
    t.eq(await page.evaluate(() => document.querySelectorAll(".k-dlg").length), 1, "点遮罩不关登录框");
    await page.keyboard.press("Escape");
    await page.waitForTimeout(200);
    t.eq(await page.evaluate(() => document.querySelectorAll(".k-dlg").length), 1, "按 Esc 不关登录框");

    // 空密码提交：就地报错，不弹 toast
    await page.click('[data-key="ok"]');
    const emptyErr = await page.evaluate(() => ({
      msg: document.querySelector(".k-field-lmsg")?.textContent,
      toasts: document.querySelectorAll("#toasts .k-toast").length,
      dlgs: document.querySelectorAll(".k-dlg").length,
    }));
    t.eq(emptyErr, { msg: "请输入访问密码", toasts: 0, dlgs: 1 }, "空密码就地报错不弹 toast");

    // 错密码提交（回车提交）：401 后密码框就地报「密码错误」、保持聚焦、不弹 toast
    await page.fill(".k-dlg input", "wrong-pass");
    await page.keyboard.press("Enter");
    await t.until(() => page.evaluate(() => document.querySelector(".k-field-lmsg")?.textContent === "密码错误"), "错密码就地报「密码错误」");
    const wrongState = await page.evaluate(() => ({
      focused: document.activeElement === document.querySelector(".k-dlg input"),
      toasts: document.querySelectorAll("#toasts .k-toast").length,
      dlgs: document.querySelectorAll(".k-dlg").length,
    }));
    t.eq(wrongState, { focused: true, toasts: 0, dlgs: 1 }, "错密码保留弹窗、光标回框且不弹 toast");

    // 429 限流响应：在栏底显示错误块，不弹 toast
    let hit429 = false;
    await page.route("**/api/login", r => {
      if (!hit429) {
        hit429 = true;
        return r.fulfill({ status: 429, contentType: "application/json; charset=utf-8", body: JSON.stringify({ ok: false, error: "请求太频繁，稍等几秒再试" }) });
      }
      return r.continue();
    });
    await page.fill(".k-dlg input", "secret");
    await page.click('[data-key="ok"]');
    await page.waitForSelector(".k-dlg-err");
    t.eq(await page.evaluate(() => [
      document.querySelector(".k-dlg-err")?.textContent,
      document.querySelectorAll("#toasts .k-toast").length,
    ]), ["请求太频繁，稍等几秒再试", 0], "429 在栏底报错且不弹 toast");

    // 正确密码登录：关窗、刷新 appInfo 并重装当前页取回服务器列表
    await page.click('[data-key="ok"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".k-mask").length === 0), "登录成功后关闭弹窗");
    await t.until(() => page.evaluate(() => Array.isArray(window.__lanHome?.list) && window.__lanHome.list.length === 4), "登录后重装当前页并成功拉取实例列表");
    const after = await page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      return { hasApp: !!appInfo.value?.version, mounts: window.__lanHome.mounts, count: window.__lanHome.list.length };
    });
    t.eq(after.hasApp, true, "登录后 appInfo 已刷新");
    t.ok(after.mounts >= 2, "登录后已经由路由重装当前页：" + after.mounts);
    t.eq(after.count, 4, "登录后拉取到全部 4 台实例");

    // 额外验证：若 /api/login 返回 token 字段，调用 setToken 写入 amh_token
    await page.route("**/api/login", r => r.fulfill({
      status: 200,
      contentType: "application/json; charset=utf-8",
      body: JSON.stringify({ ok: true, data: "ok", token: "tok-from-login" }),
    }));
    await page.evaluate(async () => {
      const { openLogin } = await import("./js/shell/login.js");
      window.__tokOk = 0;
      const p1 = openLogin({ onSuccess: () => { window.__tokOk++; } });
      const p2 = openLogin({ onSuccess: () => { window.__tokOk += 10; } });
      window.__samePromise = p1 === p2;
      window.__tokP = p1;
    });
    await page.waitForSelector(".k-dlg");
    t.eq(await page.evaluate(() => window.__samePromise), true, "openLogin 并发调用返回同一 Promise");
    await page.fill(".k-dlg input", "secret");
    await page.click('[data-key="ok"]');
    t.eq(await page.evaluate(() => window.__tokP), true, "openLogin 返回 true");
    t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), window.__tokOk]), ["tok-from-login", 1], "写入返回 token 且 onSuccess 调一次");
    assertOnlyNetworkErrors(t);
  },

  "guardDrops：窗口版拦截空白处与文本区文件拖入、放行非文件文本拖入与局部拖放区，浏览器版空操作": async t => {
    // 1. 窗口版
    const page = await t.open("#/", { host: true, theme: "dark" });
    await ready(page);
    const winRes = await page.evaluate(() => {
      const box = document.createElement("div");
      const inp = document.createElement("input");
      const ta = document.createElement("textarea");
      const ed = document.createElement("div"); ed.setAttribute("contenteditable", "true");
      const edSpan = document.createElement("span"); edSpan.textContent = "可编辑"; ed.append(edSpan);
      const nonEd = document.createElement("div"); nonEd.setAttribute("contenteditable", "false");
      const zone = document.createElement("div");
      zone.addEventListener("dragover", e => { e.preventDefault(); e.dataTransfer.dropEffect = "copy"; });
      box.append(inp, ta, ed, nonEd, zone);
      document.body.append(box);

      const fire = (target, type, types) => {
        const dt = { types, dropEffect: "move" };
        const ev = new Event(type, { bubbles: true, cancelable: true });
        Object.defineProperty(ev, "dataTransfer", { value: dt });
        target.dispatchEvent(ev);
        return { prevented: ev.defaultPrevented, effect: dt.dropEffect };
      };
      return {
        bodyTextOver: fire(document.body, "dragover", ["text/plain"]),
        bodyFileDrop: fire(document.body, "drop", ["Files"]),
        inpTextOver: fire(inp, "dragover", ["text/plain"]),
        inpTextDrop: fire(inp, "drop", ["text/plain"]),
        taTextOver: fire(ta, "dragover", ["text/plain"]),
        edTextOver: fire(edSpan.firstChild, "dragover", ["text/plain"]),
        nonEdTextOver: fire(nonEd, "dragover", ["text/plain"]),
        inpFileOver: fire(inp, "dragover", ["Files"]),
        inpFileDrop: fire(inp, "drop", ["Files"]),
        zoneOver: fire(zone, "dragover", ["Files"]),
      };
    });
    t.eq(winRes.bodyTextOver, { prevented: true, effect: "none" }, "空白处拖文字拦截");
    t.eq(winRes.bodyFileDrop, { prevented: true, effect: "none" }, "空白处放文件拦截");
    t.eq(winRes.inpTextOver.prevented, false, "非文件拖入 input 放行");
    t.eq(winRes.inpTextDrop.prevented, false, "非文件放入 input 放行");
    t.eq(winRes.taTextOver.prevented, false, "非文件拖入 textarea 放行");
    t.eq(winRes.edTextOver.prevented, false, "非文件拖入 contenteditable 内文本节点放行");
    t.eq(winRes.nonEdTextOver, { prevented: true, effect: "none" }, "contenteditable=false 仍拦截");
    t.eq(winRes.inpFileOver, { prevented: true, effect: "none" }, "文件拖入 input 拦截");
    t.eq(winRes.inpFileDrop, { prevented: true, effect: "none" }, "文件放入 input 拦截");
    t.eq(winRes.zoneOver, { prevented: true, effect: "copy" }, "局部已 preventDefault 的拖放区不被改写 dropEffect");

    // 2. 非窗口版（局域网浏览器）：空操作
    const page2 = await t.open("#/", { host: false, theme: "dark" });
    await ready(page2);
    const webRes = await page2.evaluate(() => {
      const dt = { types: ["Files"], dropEffect: "move" };
      const ev = new Event("dragover", { bubbles: true, cancelable: true });
      Object.defineProperty(ev, "dataTransfer", { value: dt });
      document.body.dispatchEvent(ev);
      return { prevented: ev.defaultPrevented, effect: dt.dropEffect };
    });
    t.eq(webRes, { prevented: false, effect: "move" }, "非窗口版 guardDrops 应为空操作");
  },

  "仿真后端补齐：.jpg MIME、实例运行统计与启动/切状态更新 lastStartedAt": async t => {
    await t.startMock();
    const list1 = (await (await fetch(t.url("/api/instances"))).json()).data;
    t.eq(list1.length, 4, "默认 4 台实例");
    t.eq(list1.map(i => i.totalUptimeSec), [460800, 129600, 10800, 7200], "默认累计运行时长");
    for (const i of list1) {
      t.ok(typeof i.lastStartedAt === "string" && !Number.isNaN(Date.parse(i.lastStartedAt)), `${i.name} 应有合法 ISO lastStartedAt：${i.lastStartedAt}`);
    }

    // 启动停着的实例应刷新 lastStartedAt
    const prevStart = list1[1].lastStartedAt;
    await fetch(t.url(`/api/instances/${encodeURIComponent(list1[1].name)}/start`), { method: "POST" });
    const list2 = (await (await fetch(t.url("/api/instances"))).json()).data;
    t.ok(Date.parse(list2[1].lastStartedAt) > Date.parse(prevStart), "POST .../start 后应更新 lastStartedAt");

    // /__mock/state 切状态为 running / starting 应更新 lastStartedAt
    const prevProxy = list2[3].lastStartedAt;
    await t.state({ status: { [list2[3].name]: "starting" } });
    const list3 = (await (await fetch(t.url("/api/instances"))).json()).data;
    t.ok(Date.parse(list3[3].lastStartedAt) > Date.parse(prevProxy), "/__mock/state 切为 starting 应更新 lastStartedAt");

    // 验证静态托管对 .jpg 返回 image/jpeg
    const jpg = await fetch(t.url("/img/donate/99.jpg"));
    t.eq([jpg.status, jpg.headers.get("content-type")], [200, "image/jpeg"], ".jpg 应返回 image/jpeg");
  },
};
