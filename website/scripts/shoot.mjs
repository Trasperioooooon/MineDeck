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

// clip：要拍的元素（可以多个，取外框的并集）；pad：四周多留多少，padX 只管左右；steps：拍之前点哪些；
// width、height：窗口大小。390 宽时界面换成手机排法，局部更紧凑，适合放在窄栏里；窗口矮一点，撑满高度的卡片会自己收紧
const PHONE = { width: 390, height: 1300 };
const SHOTS = {
  // 首页四步
  kinds: { ...PHONE, hash: '#/new', clip: ['.s3-plays'] },
  booting: { ...PHONE, hash: '#/', clip: ['article.hm-lc:nth-child(1)'] },
  // 控制台里从启动完成到朋友打招呼的几行；英文站少拍最后一行中文聊天
  joined: { ...PHONE, hash: `${FRIENDS}/console`, clip: ['.in-ln:has-text("Done (")', '.in-ln:has-text("大家好")'], padX: 8 },
  'joined-en': { ...PHONE, hash: `${FRIENDS}/console`, clip: ['.in-ln:has-text("Done (")', '.in-ln:has-text("Alex joined")'], padX: 8 },
  pack: { ...PHONE, hash: '#/import/modpack', clip: ['.imp-srcp'] },
  save: { ...PHONE, hash: '#/import/map', clip: ['.imp-srcp'] },
  online: { ...PHONE, hash: `${FRIENDS}/net`, clip: ['.in-head'] },
  // 大图
  diagnosis: { hash: `${PACK}/console`, width: 1040, steps: ['.in-dgh button'], clip: ['.in-dgh', '.in-dg pre'], pad: 8 },
  wizard: { hash: '#/new', clip: ['.s3-plays', '.s3-pick'], pad: 12 },
  network: { hash: `${FRIENDS}/net`, width: 1040, height: 640, clip: ['.np-vias', '.np-vdet'], pad: 10 },
  backup: { hash: `${FRIENDS}/world`, width: 1040, height: 600, clip: ['.in-head', '.in-body'], pad: 0 },
  // 「联机」页里的两种地址，裁成一样大，首页清单里换着显示
  'address-wan': { hash: `${FRIENDS}/net`, clip: ['.nt-lb'], pad: 16, size: { width: 420, height: 80 } },
  'address-lan': { hash: `${FRIENDS}/net`, steps: ['.np-vcard-1'], clip: ['.np-lbody > .np-lb'], pad: 16, size: { width: 420, height: 80 } },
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
    await page.goto(mock.url + shot.hash);
    for (const s of shot.steps || []) await page.click(s);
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
