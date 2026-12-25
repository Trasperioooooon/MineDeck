// 拍官网用的界面局部。仿真后端（tools/ui-dev/server.js）上跑的是程序真正的前端，只有数据是示例；
// 这里只点击和截图，不往页面里插东西，也不改接口返回。界面改版以后重跑一遍即可。
//
// 用法（在 website/ 下）：node scripts/shoot.mjs [名字的正则]
// 需要：tools/ui-dev 里装过依赖（npm install），见 tools/ui-dev/README.md。装在别处时用 NODE_PATH 指过去。
// 输出：website/shots/<名字>.png，两倍清晰度。构建时自动转成几档 WebP，页面用 picture(ctx, '<名字>.png') 引用。
import { createRequire } from 'node:module';
import { mkdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const REPO = resolve(HERE, '..');
const UI_DEV = join(REPO, 'tools/ui-dev');
const OUT = join(HERE, 'shots');
const need = createRequire(join(UI_DEV, 'package.json'));
const { launch } = need('./browser.js');
const { start } = need('./server.js');

const FRIENDS = `#/inst/${encodeURIComponent('生存服 · 朋友')}`; // 示例数据里正在运行、有人在线的那台
const PACK = `#/inst/${encodeURIComponent('机械动力整合包')}`; // 示例数据里启动失败的那台

// clip：要拍的元素（可以多个，取外框的并集）；pad：四周多留多少，padX 只管左右；steps：拍之前点哪些，要打字或选文件时写成函数；
// ai：先在仿真后端里配好一家 AI 服务商；
// host：模拟 Windows 版窗口注入的函数，只在窗口里才有的页面要用；width、height：窗口大小。390 宽时界面换成手机排法，局部更紧凑，适合放在窄栏里；窗口矮一点，撑满高度的卡片会自己收紧
const NARROW = { width: 320, height: 1300 };
// 选一个客户端整包，停在「确认服务端使用的模组」。仿真后端按文件名认格式，内容不看
const clientPack = async (page) => {
  await page.setInputFiles('.imp-srcp input[type="file"]', { name: 'client-single.zip', mimeType: 'application/zip', buffer: Buffer.alloc(22) });
  await page.locator('.tb-sp2').waitFor({ timeout: 20000 });
  await page.mouse.move(0, 0);
};
const SHOTS = {
  // ---- 窄栏里的配图：首页和下载页的步骤 ----
  kinds: { ...NARROW, hash: '#/new', clip: ['.s3-plays'] },
  booting: { ...NARROW, hash: '#/', clip: ['article.hm-lc:nth-child(1)'] },
  // 340 宽：再窄一点，格式那一行末尾的「4 GB」会折开
  'import-pack': { ...NARROW, width: 340, hash: '#/import/modpack', clip: ['.imp-dzc', '.imp-client-actions'], padX: 8, pad: 12 },
  'client-mods': { ...NARROW, hash: '#/import/modpack', steps: [clientPack], clip: ['[data-group="client"]'] },
  entries: { ...NARROW, height: 1700, hash: '#/new', clip: ['.s3-alt-link:nth-child(1)', '.s3-alt-link:nth-child(4)'], pad: 10 },
  // 云服务器只在 Windows 版窗口里有，没有手机排法：从桌面宽度裁列表的左半边
  'cloud-list': { host: true, width: 1040, height: 700, hash: '#/settings/cloud', clip: ['.sc-hd'], pad: 12, size: { width: 296, height: 184 } },
  online: { ...NARROW, width: 390, hash: `${FRIENDS}/net`, clip: ['.in-head'] },
  'address-card': { ...NARROW, hash: `${FRIENDS}/net`, steps: ['.np-vcard-1'], clip: ['.np-lbody > .np-lb', '.np-lbody > .np-bigaddr'], pad: 14 },
  // ---- 控制台：从启动完成到朋友打招呼，桌面宽度下正好四行 ----
  done: { hash: `${FRIENDS}/console`, clip: ['.in-ln:has-text("Done (")', '.in-ln:has-text("大家好")'], padX: 8, size: { width: 416, height: 80 } },
  // ---- 「联机」页里的两种地址，裁成一样大，首页换着显示 ----
  'address-wan': { hash: `${FRIENDS}/net`, clip: ['.nt-lb'], pad: 16, size: { width: 420, height: 78 } },
  'address-lan': { hash: `${FRIENDS}/net`, steps: ['.np-vcard-1'], clip: ['.np-lbody > .np-lb'], pad: 16, size: { width: 420, height: 78 } },
  // ---- 大图 ----
  diagnosis: { hash: `${PACK}/console`, width: 1040, steps: ['.in-dgh button'], clip: ['.in-dgh', '.in-dg pre'], pad: 8 },
  'diagnosis-phone': { hash: `${PACK}/console`, width: 390, height: 1100, steps: ['.in-dgh button'], clip: ['.in-dgh', '.in-dg pre'], pad: 8 },
  wizard: { hash: '#/new', clip: ['.s3-plays', '.s3-pick'], pad: 12 },
  // 三栏都只拍到最后一行模组，不带下面的空白和选项条
  'client-mods-wide': { hash: '#/import/modpack', width: 1040, height: 640, steps: [clientPack], clip: ['.tb-mcov', '[data-group="server"] .tb-sprow:last-child'], pad: 12 },
  'network-phone': { hash: `${FRIENDS}/net`, width: 390, height: 1100, clip: ['.np-vias', '.nt-card'], pad: 8 },
  'backup-phone': { hash: `${FRIENDS}/world`, width: 390, height: 1100, clip: ['.in-cp'] },
  network: { hash: `${FRIENDS}/net`, width: 1040, height: 640, clip: ['.np-vias', '.np-vdet'], pad: 10 },
  // 示例数据里的 AI 按关键字回话：提到人数时，它提议把 max-players 改成 10
  assist: {
    ai: true, hash: `${FRIENDS}/console`, clip: ['.as-dk'], pad: 6,
    steps: ['[data-dock="ai"]', async (page) => {
      await page.fill('.as-ta', '把最大人数改成 10');
      await page.keyboard.press('Enter');
    }],
  },
  backup: { hash: `${FRIENDS}/world`, width: 1040, height: 600, clip: ['.in-head', '.in-body'] },
};

const only = process.argv[2] ? new RegExp(process.argv[2]) : null;
mkdirSync(OUT, { recursive: true });
const mock = await start({ ui: join(REPO, 'internal/web/ui') });
const browser = await launch();
try {
  for (const [name, shot] of Object.entries(SHOTS)) {
    if (only && !only.test(name)) continue;
    const page = await browser.newPage({ viewport: { width: shot.width || 1440, height: shot.height || 900 }, deviceScaleFactor: 2, colorScheme: 'dark', reducedMotion: 'reduce', ...(shot.width < 600 ? { isMobile: true, hasTouch: true } : {}) });
    page.setDefaultTimeout(5000);
    if (shot.host) await page.addInitScript(() => { window.hostWinClose = window.hostWinMin = window.hostWinMaxToggle = window.hostWinDrag = () => {}; window.hostWinIsMax = async () => false; });
    if (shot.ai) await fetch(new URL('/__mock/state', mock.url), { method: 'POST', body: JSON.stringify({ ai: { preset: 'deepseek', protocol: 'openai', baseUrl: 'https://api.deepseek.com', model: 'deepseek-v4-flash', key: 'example' } }) });
    await page.goto(mock.url + shot.hash);
    for (const s of shot.steps || []) await (typeof s === 'function' ? s(page) : page.click(s));
    await page.locator(shot.clip[0]).first().waitFor();
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(400);
    const boxes = await Promise.all(shot.clip.map((c) => page.locator(c).first().boundingBox()));
    const pad = shot.pad || 0, padX = shot.padX ?? pad;
    const x = Math.min(...boxes.map((b) => b.x)) - padX, y = Math.min(...boxes.map((b) => b.y)) - pad;
    const clip = { x, y, width: Math.max(...boxes.map((b) => b.x + b.width)) + padX - x, height: Math.max(...boxes.map((b) => b.y + b.height)) + pad - y };
    if (shot.size) Object.assign(clip, shot.size); // 只要左上角的一块时写死宽高
    await page.screenshot({ path: join(OUT, `${name}.png`), clip });
    console.log(name, `${Math.round(clip.width)}×${Math.round(clip.height)}`);
    await page.close();
  }
} finally {
  await browser.close();
  await mock.close();
}
