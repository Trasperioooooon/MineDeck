// 设置 -> Java 运行时（B5-10、B5-11、B5-35、B5-36）与 手机远程管理（B5-14、离线二维码）。
"use strict";

module.exports = {
  "Linux：Java 手动添加按 java 程序名提示（例子是 Linux 路径），没选到 java 程序时短报错写「未找到 java」": async t => {
    await t.state({ platform: "linux" });
    const page = await t.open("#/settings/java", { host: true });
    await page.waitForSelector(".sj-add input");
    await t.until(async () => (await page.getAttribute(".sj-add input", "placeholder")) === "粘贴 java 或 JDK 文件夹的路径",
      async () => "输入框提示：" + await page.getAttribute(".sj-add input", "placeholder"));
    const tip = await page.getAttribute(".sj-add", "data-tip");
    t.ok(tip.includes("/usr/lib/jvm/java-21-openjdk-amd64/bin/java") && !tip.includes("java.exe"), "悬停里的例子：" + tip);
    t.allowErrors = true;
    await page.fill(".sj-add input", "/opt/notfound");
    await page.press(".sj-add input", "Enter");
    await t.until(() => page.evaluate(() => document.querySelector(".sj-add .sj-msg")?.textContent.trim() === "未找到 java"),
      async () => "短报错：" + await page.evaluate(() => document.querySelector(".sj-add .sj-msg")?.textContent));
  },

  "Linux：从别的设备打开时，「仅本机」的提示说去经 SSH 转发打开的管理页（Java 手动添加；Windows 照旧说到主机上）": async t => {
    const addTip = p => p.getAttribute(".sj-add", "data-tip");
    await t.state({ local: false });
    let page = await t.open("#/settings/java");
    await page.waitForSelector(".sj-add input");
    await t.until(async () => (await addTip(page)) === "仅限本机操作；通过手机远程管理时需在主机上操作",
      async () => "Windows 的提示：" + await addTip(page));

    await t.state({ platform: "linux", headless: true, local: false });
    page = await t.open("#/settings/java");
    await page.waitForSelector(".sj-add input");
    await t.until(async () => (await addTip(page)) === "仅支持在经 SSH 转发打开的管理页里操作（在服务器上运行 minedeck url 查看地址）",
      async () => "Linux 的提示：" + await addTip(page));
    t.eq(await page.$eval(".sj-add input", el => el.disabled), true, "别的设备打开时手动添加照旧填不了");
  },

  "Java 运行时：自动检查与坏运行时重下、使用中服务器胶囊与卸载保护、下载卸载、手动添加与分栏宽持久化": async t => {
    await t.state({
      incompleteJavas: [11],
      stage5: {
        javaBrokenPaths: {
          "d:\\minedeck\\runtimes\\java-17\\bin\\java.exe": "运行 java -version 失败：缺少 jvm.dll",
        },
      },
    });
    const page = await t.open("#/settings/java", { host: true, theme: "dark" });
    await page.waitForSelector('.sj-row[data-sj-k="p21"]');

    // 1. B5-35 自动检查：Java 17 标「无法启动」且重下按钮高亮
    await t.until(() => page.evaluate(() => {
      const row = document.querySelector('.sj-row[data-sj-k="p17"]');
      return !!row?.querySelector(".sj-tg.is-bad") && !!row?.querySelector(".sj-rd.is-hot");
    }), "打开页面自动检查后，坏掉的 Java 17 应标出「无法启动」并高亮重下按钮");

    // 2. B5-10 使用中服务器胶囊与卸载/重下保护：Java 21 正被运行中的服务器使用，重下与卸载均禁用
    const p21Href = await page.getAttribute('.sj-row[data-sj-k="p21"] a.sj-sv', "data-href");
    t.ok(p21Href && p21Href.startsWith("#/inst/") && p21Href.endsWith("/settings/jvm"), "使用中服务器胶囊应指向对应服务器启动与内存设置页");
    t.eq(await page.getAttribute('.sj-row[data-sj-k="p21"] [data-sj-act="redl"]', "aria-disabled"), "true", "运行中服务器占用的 Java 重下按钮应禁用");
    t.eq(await page.getAttribute('.sj-row[data-sj-k="p21"] [data-sj-act="rm"]', "aria-disabled"), "true", "运行中服务器占用的 Java 卸载按钮应禁用");

    // 3. B5-36 重新下载坏掉的 Java 17（对应服务器已停服）-> 恢复正常，「无法启动」消失
    await page.click('.sj-row[data-sj-k="p17"] [data-sj-act="redl"]');
    await t.until(() => page.evaluate(() => {
      const row = document.querySelector('.sj-row[data-sj-k="p17"]');
      return !!row && !row.querySelector(".sj-tg.is-bad") && !row.querySelector(".sj-rd.is-hot");
    }), "重新下载 Java 17 完成后应清除「无法启动」标记");

    // 4. 清理残留 Java 11
    await page.waitForSelector('.sj-row[data-sj-k="i11"]');
    await page.click('.sj-row[data-sj-k="i11"] [data-sj-act="clean"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => !document.querySelector('.sj-row[data-sj-k="i11"]')), "确认清理后残留 Java 11 应移除");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 5. B5-11 下载 Java 16 -> 出现在左栏 -> 再卸载
    await page.click('[data-sj-act="dl"]');
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.click('.k-menu .k-menu-it:has-text("Java 16")');
    await t.until(() => page.evaluate(() => !!document.querySelector('.sj-row[data-sj-k="p16"]')), "下载 Java 16 后应在左栏出现");
    await page.click('.sj-row[data-sj-k="p16"] [data-sj-act="rm"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => !document.querySelector('.sj-row[data-sj-k="p16"]')), "卸载空闲的 Java 16 后应移除");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 6. 右栏手动添加本机 Java：无效路径就地红字报错，有效路径加入列表
    t.allowErrors = true;
    await page.fill(".sj-add input", "C:\\missing\\java.exe");
    await page.press(".sj-add input", "Enter");
    await t.until(() => page.evaluate(() => {
      const box = document.querySelector(".sj-add");
      return !!box?.classList.contains("is-bad") && !!box?.querySelector(".sj-msg")?.textContent.trim();
    }), "手动添加不存在路径应在框内标红并展示短错误");

    await page.fill(".sj-add input", "C:\\Program Files\\Java\\jdk-17");
    await page.click('[data-sj-act="add"]');
    await t.until(() => page.evaluate(() => [...document.querySelectorAll(".sj-row")].some(el => el.dataset.sjK === "sc:\\program files\\java\\jdk-17\\bin\\java.exe")), "手动添加有效 JDK 路径后应出现在本机列表");

    // 7. 分隔手柄键盘调整持久化 + 双击重置回中线
    await page.focus(".sj-split");
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    const savedRatio = await page.evaluate(() => localStorage.getItem("amh_java_split"));
    t.ok(savedRatio && Number(savedRatio) > 0.5, "键盘右移分栏手柄后应持久化非 0.5 比例");
    await page.dblclick(".sj-split");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_java_split")), null, "双击分栏手柄应回中并清除持久化记录");
    t.eq(t.errors.filter(e => !e.includes("400")).length, 0, "除预期的 400 校验错误外不应有其他控制台错误");
  },

  "Java 运行时：下载中显示「等待下载…」，离开再回来从 /api/tasks 接续进度而不显示成残留": async t => {
    await t.state({ stage5: { javaKeepRunning: true } });
    const page = await t.open("#/settings/java", { host: true, theme: "dark" });
    await page.waitForSelector('[data-sj-act="dl"]');

    await page.click('[data-sj-act="dl"]');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("Java 16")');
    await page.click('.k-menu .k-menu-it:has-text("Java 16")');
    await t.until(() => page.evaluate(() => document.querySelector('.sj-row[data-sj-k="p16"] .sj-prog')?.textContent === "等待下载…"), "发起下载未拿到字节进度前应显示「等待下载…」");

    // 切去外观页再切回 Java 页：应从 GET /api/tasks 接续进度，不显示成「残留」
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".sa");
    await page.click('.st-nav-item[data-sec="java"]');
    await page.waitForSelector(".sj");
    await t.until(() => page.evaluate(() => {
      const row = document.querySelector('.sj-row[data-sj-k="p16"]');
      const inc = document.querySelector('.sj-row[data-sj-k="i16"]');
      return !!row && !inc && row.querySelector(".sj-prog")?.textContent === "等待下载…";
    }), "返回 Java 页后应继续显示 Java 16 下载进度而不是残留行");
  },

  "手机远程管理：无密码拦开关与带开保存、重启态/实时扫码态、IP 排序切换持久化、无 IP 态与离开前拦（B5-14）": async t => {
    await t.state({ lanSet: false, listenLan: false, lanActive: false });
    const page = await t.open("#/settings/remote", { host: true, theme: "dark" });
    await page.waitForSelector(".sr");

    // 1. 初始未设密码：关闭态，二维码模糊，点开关就地拦下并记住想开
    t.eq(await page.getAttribute('.sr-tg-row [role="switch"]', "aria-checked"), "false", "初始开关应为关闭");
    t.ok(await page.evaluate(() => document.querySelector(".sr-qr")?.classList.contains("is-dim")), "未开启时二维码应模糊");
    await page.click('.sr-tg-row [role="switch"]', { force: true });
    await t.until(() => page.evaluate(() => {
      const box = document.querySelector(".sr-in");
      return !!box?.classList.contains("is-bad") && box?.querySelector(".sr-msg")?.textContent.includes("请先设置访问密码");
    }), "未设密码拨开关应拦下并提示先设密码");
    t.eq(await page.getAttribute('.sr-tg-row [role="switch"]', "aria-checked"), "false", "拦下后开关仍应保持关闭");

    // 2. 超长密码（>72 字节）校验拦下
    await page.fill(".sr-in input", "a".repeat(75));
    await page.click('[data-sr-act="save"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sr-msg")?.textContent.includes("72")), "超过 72 字节应就地报超长错误");

    // 3. 填合规密码保存 -> 同时打开远程管理（因刚才点过开关），进入「重启 MineDeck 后生效」
    await page.fill(".sr-in input", "my-lan-pass-123");
    await page.click('[data-sr-act="save"]');
    await t.until(() => page.evaluate(() => {
      return document.querySelector('.sr-tg-row [role="switch"]')?.getAttribute("aria-checked") === "true"
        && document.querySelector(".sr-under")?.getAttribute("data-st") === "restart"
        && document.querySelector(".sr-note")?.textContent.includes("重启 MineDeck 后生效");
    }), "填完密码保存应同步开启远程管理并展示重启生效提示");

    // 4. 模拟重启生效（lanActive=true）-> 二维码清晰展示，且按 192.168 优先排序
    await t.state({ listenLan: true, lanActive: true, lanSet: true });
    await page.reload();
    await page.waitForSelector('.sr-under[data-st="live"]');
    t.ok(await page.evaluate(() => !document.querySelector(".sr-qr")?.classList.contains("is-dim") && !!document.querySelector(".sr-qr svg.qr")), "生效后应清晰展示离线生成的 SVG 二维码");
    const firstUrl = await page.textContent(".sr-u");
    t.ok(firstUrl.startsWith("http://192.168.1.23:"), "默认应按家用网段优先选中 192.168.1.23，实际：" + firstUrl);

    // 5. B5-14 切换 IP 并持久化，刷新后保持选择
    await page.click('[data-sr-act="ips"]');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("10.0.0.5")');
    await page.click('.k-menu .k-menu-it:has-text("10.0.0.5")');
    await t.until(() => page.evaluate(() => document.querySelector(".sr-u")?.textContent.startsWith("http://10.0.0.5:")), "切换网卡 IP 后地址应更新为 10.0.0.5");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_lan_ip")), "10.0.0.5", "切换后的 IP 应持久化到 localStorage.amh_lan_ip");

    await page.reload();
    await page.waitForSelector('.sr-under[data-st="live"]');
    t.ok((await page.textContent(".sr-u")).startsWith("http://10.0.0.5:"), "刷新后应保持记住的 10.0.0.5");

    // 6. 防火墙命令包含实际端口
    t.ok((await page.textContent(".sr-cmd")).includes("netsh advfirewall firewall add rule"), "应展示完整防火墙放行命令");

    // 7. 无局域网 IP 态
    await t.state({ stage5: { ips: [] } });
    await page.reload();
    await page.waitForSelector('.sr-under[data-st="noip"]');
    t.ok((await page.textContent(".sr-note")).includes("未检测到本机局域网 IP"), "无局域网 IP 时应展示明确提示");
    t.ok(await page.evaluate(() => document.querySelector(".sr-qr")?.classList.contains("is-dim")), "无局域网 IP 时二维码应模糊");

    // 8. 密码未保存切页触发离开前拦 -> 点「不保存」丢弃并放行
    await page.fill(".sr-in input", "unsaved-pw");
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    t.ok((await page.textContent(".k-mask:not(.is-leave) .k-dlg-title")).includes("未保存"), "密码框有未保存输入时切页应触发离开前拦");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="discard"]');
    await page.waitForSelector(".sa");
  },
};
