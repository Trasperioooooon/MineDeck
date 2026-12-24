// 截图：构建时按几档宽度转成 WebP，页面用 srcset 让浏览器挑合适的一档。
// 转换用 Pillow（和头像压缩一样可选）：没有装时返回空列表，页面只用原来的 PNG。转好的按内容缓存在临时目录，重复构建不再转。
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';

const QUALITY = 90; // 界面截图是平色加小字，90 时看不出和原图的差别，体积约为 PNG 的三分之一
const PY = `import sys, json, os
from PIL import Image
for j in json.load(sys.stdin):
    im = Image.open(j["src"]).convert("RGB")
    if j["w"] != im.width: im = im.resize((j["w"], round(im.height * j["w"] / im.width)), Image.LANCZOS)
    part = j["out"] + "." + str(os.getpid())
    im.save(part, "WEBP", quality=j["q"], method=6)
    os.replace(part, j["out"])  # 写完再改名，中途打断不会留下半截的缓存
`;

/** PNG 的宽高在文件头里，不必解码 */
export const pngSize = (buf) => ({ width: buf.readUInt32BE(16), height: buf.readUInt32BE(20) });

/**
 * @param {{ src: string, widths: number[] }[]} jobs widths 里大于原图的档位会去掉，原图宽度总会带上
 * @returns {Map<string, { w: number, buf: Buffer }[]>} 以 src 为键；转换不了时值是空数组
 */
export function webpVariants(jobs, log = () => {}) {
  const dir = join(tmpdir(), 'minedeck-website-webp');
  mkdirSync(dir, { recursive: true });
  const plan = jobs.map(({ src, widths }) => {
    const png = readFileSync(src);
    const { width } = pngSize(png);
    const key = createHash('sha256').update(png).digest('hex').slice(0, 20);
    const ws = [...new Set([...widths.filter((w) => w < width), width])].sort((a, b) => a - b);
    return { src, files: ws.map((w) => ({ w, out: join(dir, `${key}-${w}-q${QUALITY}.webp`) })) };
  });
  const todo = plan.flatMap((p) => p.files.filter((f) => !existsSync(f.out)).map((f) => ({ src: p.src, out: f.out, w: f.w, q: QUALITY })));
  if (todo.length) {
    const ok = ['python3', 'python'].some((bin) => spawnSync(bin, ['-c', PY], { input: JSON.stringify(todo), stdio: ['pipe', 'ignore', 'ignore'] }).status === 0);
    if (!ok) log('没有转出 WebP（需要 pip install pillow），截图改用原来的 PNG。');
  }
  return new Map(plan.map((p) => [p.src, p.files.every((f) => existsSync(f.out)) ? p.files.map((f) => ({ w: f.w, buf: readFileSync(f.out) })) : []]));
}
