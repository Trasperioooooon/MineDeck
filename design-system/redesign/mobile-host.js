// Android 版评审草图。包括系统页在内的所有状态仅在当前预览中模拟。
(() => {
  const modes = {
    home: [["服务器", "list"], ["运行中", "live"], ["世界存档", "world"]],
    first: [["首次使用", "welcome"], ["开服设置", "setup"], ["耗电指引", "before"]],
    power: [["操作指引", "guide"], ["系统示意", "osBattery"], ["返回确认", "returned"]],
    export: [["停服确认", "confirm"], ["选择位置", "osFiles"], ["导出完成", "saved"]],
    issues: [["未连 Wi-Fi", "wifi"], ["异常停止", "frozen"], ["空间不足", "space"]],
  };

  function initial(start, servers) {
    const pages = {
      list: "home", live: "overview", world: "backup",
      welcome: "home", setup: "setup", before: "power",
      guide: "power", osBattery: "policy", returned: "power",
      confirm: "backup", osFiles: "osFiles", saved: "saved",
      wifi: "setup", frozen: "overview", space: "backup",
    };
    const created = !["welcome", "setup", "before", "wifi"].includes(start);
    const running = created && !["frozen", "osFiles", "saved", "space"].includes(start);
    const local = servers[3];
    Object.assign(local, { core: "vanilla", type: "Vanilla", limit: 4, last: "今天 09:20" });
    if (!running) {
      local.time = "";
      local.count = 0;
      local.logsOnly = true;
      local.logs = start === "frozen" ? ["Server Watchdog", "Server stopped unexpectedly"] :
        created ? ["Saving worlds", "Saved the game", "Server stopped"] : [];
    }
    return { start, view: pages[start], created, empty: start === "welcome" };
  }

  // 阶段图形只表达设备、文件类型或动作结果。状态同时用文字给出。
  const art = {
    power: `<g fill="none" stroke="currentColor" stroke-width="3.3" stroke-linecap="round">
      <rect x="8" y="19" width="53" height="34" rx="10"/><path d="M66 31q4 5 0 10"/></g>
      <rect x="13" y="24" width="43" height="24" rx="6" fill="currentColor" opacity=".19"/>
      <path d="M40 10c1-1 3 0 2.6 1.4L38 31h9a1.4 1.4 0 0 1 1 2.3L29 61c-1.2 1.5-3 .5-2.7-1.3L31 40h-9a1.5 1.5 0 0 1-1.2-2.3Z"
        fill="currentColor" stroke="var(--surface)" stroke-width="2.5" stroke-linejoin="round"/>`,
    archive: `<path d="M5 23q0-7 7-7h14q3 0 5 3l4 4h23q8 0 8 8v24q0 7-7 7H12q-7 0-7-7Z" fill="currentColor" opacity=".32"/>
      <g transform="rotate(7 41 35)"><path d="M22 13q0-6 6-6h19l11 11v31H22Z" fill="var(--surface)" stroke="currentColor" stroke-width="2.5" stroke-linejoin="round"/>
      <path d="M47 8v10h10" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linejoin="round"/>
      <path d="M34 8h4v4h-4zm4 4h4v4h-4zm-4 4h4v4h-4zm4 4h4v4h-4zm-4 4h4v4h-4z" fill="currentColor"/></g>
      <rect x="5" y="29" width="62" height="34" rx="7" fill="currentColor"/>
      <path d="M36 36v18m-7-7 7 7 7-7" fill="none" stroke="var(--surface)" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round"/>`,
    check: `<circle cx="36" cy="36" r="31" fill="currentColor" opacity=".12"/>
      <circle cx="36" cy="36" r="24" fill="currentColor"/>
      <path d="m24 36 8 8 16-17" stroke="var(--surface)" stroke-width="4" stroke-linecap="round" stroke-linejoin="round" fill="none"/>`,
  };
  const image = key => `<svg class="symbol" viewBox="0 0 72 72" aria-hidden="true">${art[key]}</svg>`;

  function mount(ui) {
    const { phone, get, game, preset, render, dialog, btn, ib, tap, slot, icon, group, nav, head, panel, scroll, esc } = ui;
    const is = name => preset.start === name;
    let consent = false, wifi = !is("wifi"), interrupted = is("frozen");
    let powerOrigin = preset.created ? "overview" : "setup";
    let vendor = true, visited = is("returned"), marked = false, choice = visited ? "allow" : "auto";
    let problem = is("space") ? "空间不足，存档未导出。" : "";
    let saved = is("saved"), packed = is("space") || is("osFiles");
    let folder = "下载";
    const archiveName = "口袋小镇-20261228-0941.zip";
    let job = null;
    const say = body => `<p class="hint">${body}</p>`;
    const main = (act, glyph, label) => btn(act, (glyph ? icon(glyph) : "") + label, "btn primary full");
    const guideEntry = () => tap("guide", "powerCell", "后台运行", marked ? "已手动确认" : "设置指引");
    function welcome(mark) {
      return `<div class="vbox center empty">
        <img width="72" height="72" alt="" src="../../internal/web/ui/img/logo-72.png">${mark}
        ${main("new-local", "phone", "用这台手机开服")}
        ${btn("lan", icon("wifi") + "连接局域网", "btn full")}
        ${btn("cloud", icon("cloud") + "连接云服务器", "btn full")}</div>`;
    }
    const entry = () => tap("new-local", "phone", "用这台手机开服", "Java 版");
    const memory = () => `<div class="col"><span>内存上限</span>${nav([1,2,3].map(n =>
      ["mem-" + n, n + " GB"]), "mem-" + ui.memory)}</div>`;
    function setup() {
      const core = `<div class="cover" style="--tone:var(--cover-vanilla)">
        <span class="avatar">${MDPixel16.svg("vanilla")}</span>
        <div class="grow"><b>${game.name}</b><span class="version">原版 1.21.11 · Java 版</span></div></div>`;
      const terms = btn("terms", "Minecraft EULA" + icon("external"), "terms", 'aria-label="查看 Minecraft EULA"');
      const agree = btn("agree", "<i></i>", "switch", `role="switch" aria-label="模拟同意 Minecraft EULA" aria-checked="${consent}"`);
      const network = wifi ? slot("wifi", "联机范围", "同一局域网") : tap("fix-wifi", "wifi", "请连接 Wi-Fi", "重新检查");
      return head("本机开服", "back") + scroll(
        panel(core + `<div class="options">${slot("coffee", "运行环境", "内置 Java 21")}${network}</div>` + memory(), "setup-card") +
        panel(guideEntry(), "compact") +
        panel(`<div class="flex eula"><span class="grow">同意 ${terms}</span>${agree}</div>
          <div class="error" role="alert"></div>`, "agreement") +
        say("首次开服通过 Wi-Fi 下载约 54 MiB 的服务端。") + main("begin", "play", "一键开服"));
    }

    function overview(summary, lines) {
      const warning = interrupted ? panel(
        `<div class="callout"><b>${icon("warn")}上次开服意外中断</b><p>切到后台后服务器停止响应。请检查耗电设置。</p></div>` +
        btn("guide", "查看后台运行指引", "ghost"), "recovery") : "";
      const options = (interrupted ? "" : guideEntry()) +
        (!game.time ? tap("adjust", "gear", "内存上限", ui.memory + " GB") : "") +
        tap("backup", "archive", "导出存档", "ZIP");
      return scroll(warning + summary + panel(options, "compact") +
        panel(tap("console", "console", "控制台") + `<div class="log mini">${lines}</div>`, "snippet"));
    }
    function power() {
      const route = vendor
        ? ["打开 MineDeck 的应用信息", "进入「电量」→「后台耗电管理」", "选择「允许后台耗电」"]
        : ["长按 MineDeck 图标，打开应用信息", "查找「电池」或「电量」", "允许后台运行，或选择「不受限制」"];
      const steps = `<ol class="steps">${route.map(line => `<li>${line}</li>`).join("")}</ol>`;
      const help = btn("vendor", vendor ? "找不到这些选项" : "查看 vivo 设置步骤", "link-text");
      const first = main("system", "external", "前往系统设置") + btn("skip", "暂不设置", "link-text");
      const back = main("mark", "check", "我已设置") + btn("system", "重新打开系统设置", "link-text");
      return head("后台运行", "back") + scroll(
        panel(`<div class="hero">${image("power")}<h3>允许后台耗电</h3>
          <p>切到后台时，系统可能会暂停服务器。</p></div>`, "illustrated") +
        group("phone", vendor ? "vivo 设置步骤" : "其他 Android 手机") +
        panel(steps + help, "guide-list") +
        say(visited ? "请手动确认。MineDeck 无法读取这项设置。" : "耗电量可能增加。熄屏后仍可能中断。") +
        `<div class="vbox guide-actions">${visited ? back : first}</div>`);
    }

    // 用单独的预览页表示 Android 接手的部分，禁止从草图链接到真实设置。
    const systemTitle = title => head(title, "back", "", "Android 系统示意");
    const appIdentity = `<div class="identity"><img src="../../internal/web/ui/img/logo-48.png" width="46" height="46" alt=""><b>MineDeck</b></div>`;
    const systemReturn = () => btn("return-app", "返回 MineDeck", "btn full");
    function systemPage(view) {
      const names = vendor ? ["允许后台耗电", "智能控制后台耗电", "禁止后台耗电"] : ["不受限制", "优化", "受限制"];
      const labels = { allow: names[0], auto: names[1], deny: names[2] };
      let body;
      if (view === "appinfo") body = panel(tap("osBattery", "powerCell", vendor ? "电量" : "电池"));
      if (view === "osBattery") body = panel(tap("policy", "powerCell", vendor ? "后台耗电管理" : "应用电池用量", labels[choice]));
      if (view === "policy") {
        const radios = Object.entries(labels).map(([id, label]) =>
          btn("set-" + id, `<span class="radio"></span><span class="grow">${label}</span>`, "tap",
            `aria-pressed="${choice === id}"`)).join("");
        body = panel(radios, "radios");
      }
      return systemTitle(view === "appinfo" ? "应用信息" : view === "osBattery" ? (vendor ? "电量" : "电池") :
        (vendor ? "后台耗电管理" : "应用电池用量")) + scroll(appIdentity + body +
        say("仅演示设置步骤，不会更改手机选项。") + systemReturn());
    }

    function world() {
      const hint = game.time ? "导出前需保存并停止服务器，在线玩家将断开连接。" : "停服后可直接导出。卸载应用会删除本机存档。";
      const error = problem ? `<div class="error" role="alert">${problem}<br>原存档已保留，服务器已停止。</div>` : "";
      const mainAction = packed ? main("pick-again", "folder", "重新选择位置") : main("export-local", "download", "导出存档");
      const last = saved ? group("clock", "最近一次导出") +
        panel(tap("receipt", "doc", esc(archiveName)), "compact recent") : "";
      return scroll(
        panel(`<div class="hero">${image("archive")}<h3>世界存档</h3><p>Java 版 1.21.11 · ZIP 压缩包</p></div>
          <div class="options">${slot("map", "世界", "主世界、下界和末地")}${slot("player", "玩家数据", "物品、位置和进度")}</div>`, "world-card") +
        error + (problem ? "" : say(hint)) + mainAction +
        (problem ? btn("start-3", icon("play") + "重新开服", "btn full") : "") +
        last + say("压缩包不含服务端、服务器设置和日志。"));
    }
    function confirmExport() {
      const impact = game.count ? `${game.count} 名在线玩家将断开连接。` : "当前没有玩家在线。";
      dialog("导出「" + game.name + "」的存档", `<p>这台手机 · ${impact}</p><p>将先保存世界并停服。导出后可手动重开。</p>`,
        "stop-export", "停服并导出", true);
    }
    function picker() {
      return systemTitle("保存文件") + scroll(
        group("phone", "这台手机") +
        panel(["下载", "文档"].map(name => btn("location-" + name,
          `${icon("folder")}<span class="grow">${name}</span>${folder === name ? icon("check") : ""}`, "tap",
          `aria-pressed="${folder === name}"`)).join(""), "locations") +
        group("doc", "文件名") + panel(`<div class="file"><b>${esc(archiveName)}</b><small>ZIP · 18.6 MiB</small></div>`) +
        say("取消保存后，服务器仍处于停止状态。") +
        main("save", "save", "保存到「" + folder + "」") + btn("cancel-file", "取消", "link-text"));
    }
    function receipt() {
      const again = game.time ? main("overview", "", "返回概览") :
        main("start-3", "play", "重新开服") + btn("overview", "保持停服", "link-text");
      return head("存档导出", "back") + scroll(
        panel(`<div class="hero">${image("check")}<h3>存档已导出</h3>
          <p>${esc(archiveName)}</p></div><div class="options">${slot("archive", "文件大小", "18.6 MiB")}
          ${slot("server", "服务器", game.time ? "运行中" : "已停止")}</div>`, "world-card") +
        say("本机仍保留原存档。解压 ZIP 后可在电脑上使用。") +
        `<div class="vbox guide-actions">${again}</div>`);
    }

    function progress() {
      return `<div role="status" class="job">
        ${job.file ? image("archive") : MDPixel16.svg("vanilla", 48)}
        <h3>${game.name}</h3><p aria-live="polite"></p>
        <div class="rail" aria-hidden="true"><i></i></div></div>`;
    }
    // 只更新正在进行的阶段；重置或切换场景后，旧进度不会写回新预览。
    function run(stages, done, file = false) {
      job = { file };
      render("working");
      let n = 0;
      function next() {
        if (!phone.isConnected) return;
        if (n === stages.length) {
          job = null;
          done();
          return;
        }
        get(".job p").textContent = stages[n++];
        get(".rail i").style.setProperty("--progress", n / stages.length);
        setTimeout(next, 520);
      }
      next();
    }
    function stopped() {
      game.time = "";
      game.count = 0;
      game.logs.push("Saving worlds", "Saved the game", "Server stopped");
      interrupted = false;
    }
    function launch(first = false, restarting = false) {
      ui.choose();
      problem = "";
      packed = false;
      const stages = first ? ["准备内置 Java 21", "下载服务端 · 32 / 54 MiB", "校验服务端", "创建世界", "启动中"] :
        [...(restarting ? ["保存世界", "停止中"] : []), "校验服务端", "启动中"];
      run(stages, () => {
        ui.create();
        game.count = 0;
        game.last = "今天 09:41";
        game.time = "0:00:01";
        game.logsOnly = true;
        game.logs = ["Starting minecraft server version 1.21.11", "Preparing level \"world\"", "Done!"];
        interrupted = false;
        render("overview");
      });
    }
    function pack() {
      run(["整理世界文件", "压缩存档", "校验 ZIP"], () => {
        packed = true;
        render("osFiles", "push");
      }, true);
    }
    function leavePicker() {
      problem = "已取消保存，存档未导出。";
      render("backup", "back");
    }
    function leaveSettings() {
      visited = true;
      marked = false;
      render("power", "back");
    }

    function page(view) {
      if (["appinfo", "osBattery", "policy"].includes(view)) return systemPage(view);
      return ({ setup, power, osFiles: picker, saved: receipt, working: progress })[view]?.();
    }
    function back() {
      switch (ui.view) {
        case "setup": return render(ui.tab, "back");
        case "power": return render(powerOrigin, "back");
        case "appinfo": return leaveSettings();
        case "osBattery": return render("appinfo", "back");
        case "policy": return render("osBattery", "back");
        case "osFiles": return leavePicker();
        case "saved": return render("backup", "back");
      }
    }
    const actions = {
      "new-local"() {
        ui.choose();
        consent = false;
        render("setup", "push");
      },
      terms() {
        dialog("Minecraft EULA", "<p>正式版将在浏览器中打开 minecraft.net/eula。</p><small>草图开关只用于预览，不会记录真实同意。</small>");
      },
      agree(target) {
        consent = !consent;
        target.setAttribute("aria-checked", String(consent));
        get(".error").textContent = "";
      },
      "fix-wifi"() {
        wifi = true;
        render();
      },
      begin() {
        if (!wifi || !consent) {
          get(".error").textContent = !wifi ? "请先连接 Wi-Fi。" : "请先阅读并同意 Minecraft EULA。";
          get(wifi ? "[data-act=agree]" : "[data-act=fix-wifi]").focus();
          return;
        }
        launch(true);
      },
      adjust() {
        dialog("内存上限", [1,2,3].map(n => btn("chooseGB-" + n,
          `<span class="grow">${n} GB</span>${n === ui.memory ? icon("check") : ""}`, "tap")).join(""));
      },
      guide() {
        powerOrigin = ui.view;
        render("power", "push");
      },
      vendor() { vendor = !vendor; render(); },
      skip() { render(powerOrigin, "back"); },
      system() { render("appinfo", "push"); },
      osBattery() { render("osBattery", "push"); },
      policy() { render("policy", "push"); },
      "return-app": leaveSettings,
      mark() {
        marked = true;
        render(powerOrigin, "back");
      },
      "start-3"() { launch(); },
      "export-local"() { game.time ? confirmExport() : pack(); },
      "stop-export"() { run(["保存世界", "停止服务器"], () => { stopped(); pack(); }); },
      "cancel-file": leavePicker,
      "pick-again"() { render("osFiles", "push"); },
      save() {
        run(["写入 ZIP 文件", "完成写入"], () => {
          saved = true;
          packed = false;
          problem = "";
          render("saved");
        }, true);
      },
      receipt() { render("saved", "push"); },
    };
    function act(action, target) {
      if (job) return true;
      if (action === "back" && ["setup", "power", "appinfo", "osBattery", "policy", "osFiles", "saved"].includes(ui.view)) {
        back();
        return true;
      }
      if (action === "empty") {
        consent = marked = visited = packed = saved = interrupted = false;
        problem = "";
        wifi = vendor = true;
        choice = "auto";
        return false;
      }
      if (action === "yes-restart" && ui.local) { launch(false, true); return true; }
      if (action === "yes-stop" && ui.local) {
        run(["保存世界", "停止中"], () => { stopped(); render("overview"); });
        return true;
      }
      if (action.startsWith("chooseGB-")) {
        ui.setMemory(Number(action.split("-")[1]));
        render();
        return true;
      }
      if (action.startsWith("set-") || action.startsWith("location-")) {
        if (action.startsWith("set-")) choice = action.slice(4);
        else folder = action.slice(9);
        for (const b of get(".scroll").querySelectorAll("[aria-pressed]")) {
          b.ariaPressed = String(b === target);
          if (action.startsWith("location-")) {
            b.querySelector(".ico:not(:first-child)")?.remove();
            if (b === target) b.insertAdjacentHTML("beforeend", icon("check"));
          }
        }
        if (action.startsWith("location-")) get("[data-act=save]").innerHTML = icon("save") + "保存到「" + folder + "」";
        return true;
      }
      if (!Object.hasOwn(actions, action)) return false;
      actions[action](target);
      return true;
    }
    return { page, overview, world, act, entry, welcome, ready() { if (is("confirm")) confirmExport(); } };
  }

  window.EXTRA_ICONS = {
    powerCell: '<rect x="1.4" y="4.1" width="12" height="7.8" rx="2"/><path d="M15 6.9v2.2M3.8 6.5h5.6v3H3.8Z" fill="currentColor" stroke-width=".8"/>',
    external: '<path d="M7 3H3a1 1 0 0 0-1 1v9a1 1 0 0 0 1 1h9a1 1 0 0 0 1-1V9M9 2h5v5M14 2 7 9"/>',
  };
  window.MDLocalStudy = { modes, initial, mount };
})();
