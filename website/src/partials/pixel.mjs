// 像素插画：用字符画写形状，一个字符是一格。画法和程序里的核心图标一致（深色描边、左上受光）：
// grass、anvil 取自 internal/web/ui/js/lib/pixel16.js 的 vanilla、neoforge，map、cloud 是照同样画法补的。
// 插画自带颜色，深浅色主题下相同；草皮地面的颜色走令牌。
// live 里列的颜色单独成层并带上 pa-live，悬停和选中时闪两下（motion.css）：铁砧的火星、地图上的标记、云服务器的指示灯。
// pal1、pal2 是从控制台后面探出头的两个人，比例和像素标题一致（一格 2px），不照任何现成的角色画。
import { esc } from './util.mjs';

const ART = {
  grass: {
    pal: { a: '#1f1a12', b: '#6cbf3a', c: '#5aa832', d: '#7fcd48', e: '#8fd65a', f: '#5eaa34', g: '#4a922b', h: '#4c9a2c', i: '#3f8524', j: '#7a5030', k: '#6f4727', l: '#93613a', m: '#a8754a', n: '#8d6038', o: '#5a3a20' },
    rows: [
      '......aaaa......',
      '....aabbcbaa....',
      '..aaddcdeccdaa..',
      'aabcdcecbbecbcaa',
      'aedcbbcbbdbbbbea',
      'afeecdcdbddceega',
      'afhfeebdbceeggia',
      'ahfhhfeeeeiiggja',
      'akhlfhffggiggjja',
      'amlmkmhfggnijjoa',
      'akkklllfngjjjoja',
      'aallkklmjnjjjoaa',
      '..aalllmjoojaa..',
      '....aalljnaa....',
      '......aaaa......',
      '................',
    ],
  },
  anvil: {
    pal: { a: '#ffd35a', b: '#6b1f08', c: '#ffe08a', d: '#1e232a', e: '#cfd6de', f: '#8f99a6', g: '#5c6470' },
    live: 'a',
    rows: [
      '............a...',
      '...a............',
      '.....bbbbbb..a..',
      '..a..bccccb.....',
      '.....bbbbbb.....',
      '.dddddddddddddd.',
      '..deeeeeeeeeeed.',
      '...dddefffgdddd.',
      '......defgd.....',
      '......defgd.....',
      '......defgd.....',
      '.....defffed....',
      '...ddefffffedd..',
      '...defffffffed..',
      '..deggggggggged.',
      '..ddddddddddddd.',
    ],
  },
  map: {
    pal: { o: '#4a3620', p: '#e6d3a3', q: '#d3bb84', h: '#f4e7c4', w: '#4f8fc7', v: '#3f78ad', g: '#5fa23a', e: '#4a8429', r: '#c8452f' },
    live: 'r',
    rows: [
      '................',
      '.oooooooooooooo.',
      'ohhhhhhhhhhhhhho',
      'ohpwwwwwppppppqo',
      'ohwwwwwwwpgggpqo',
      'ohwwvwwwwggggpqo',
      'ohpwwwwwgggggpqo',
      'ohppwwwgggeggpqo',
      'ohpppwggggggppqo',
      'ohppgggggergrpqo',
      'ohpgggegggerppqo',
      'ohpggggggergrpqo',
      'ohppggggppppppqo',
      'ohqqqqqqqqqqqqqo',
      '.oooooooooooooo.',
      '................',
    ],
  },
  cloud: {
    pal: { o: '#33475c', w: '#eef4fa', h: '#ffffff', s: '#c3d3e2', d: '#a3b8cb', g: '#6fd04a', k: '#2f8a1f' },
    live: 'gk',
    rows: [
      '................',
      '......oooo......',
      '....oohhhhoo....',
      '...ohhhwwwwwo...',
      '..ohhwwwwwwwwoo.',
      '.oohwwwwwwwwwwso',
      'ohhwwwwwwwwwwwso',
      'ohwwwwwwwwwwwsso',
      'owwwwwwwwwwwssdo',
      'osswwwwwwwsssddo',
      '.oddddddddddddo.',
      '..oooooooooooo..',
      '................',
      '..oooooooooooo..',
      '..ogkoddddddso..',
      '..oooooooooooo..',
    ],
  },
  pal1: {
    pal: { o: '#1f1a12', h: '#3a2a1c', s: '#e9b98a', k: '#1f1a12', c: '#d96b4a' },
    rows: [
      '..oooooooo..',
      '.ohhhhhhhho.',
      '.ohhhhhhhho.',
      '.ohssssssho.',
      '.osksssskso.',
      '.osssssssso.',
      '..oooooooo..',
      '.occcccccco.',
      'occcccccccco',
      'occcccccccco',
    ],
  },
  pal2: {
    pal: { o: '#1f1a12', h: '#f0d98a', s: '#c98f62', k: '#1f1a12', c: '#a985d6' },
    rows: [
      '..oooooooo..',
      '.ohhhhhhhho.',
      '.ohhhhhhhho.',
      '.osssssshho.',
      '.osksssskso.',
      '.osssssssso.',
      '..oooooooo..',
      '.occcccccco.',
      'occcccccccco',
      'occcccccccco',
    ],
  },
};

/** 字符画 -> 每种颜色一条 path，横向相邻的格子合并 */
function paths(rows, attr) {
  const by = {};
  rows.forEach((row, y) => {
    for (let x = 0, e; x < row.length; x = e) {
      for (e = x + 1; row[e] === row[x]; e++);
      if (row[x] !== '.') (by[row[x]] ||= []).push(`M${x} ${y}h${e - x}v1h-${e - x}z`);
    }
  });
  return Object.entries(by).map(([k, d]) => `<path ${attr(k)} d="${d.join('')}"/>`).join('');
}

/** @param {'grass'|'anvil'|'map'|'cloud'|'pal1'|'pal2'} name */
export function pixelArt(name, { cls = '' } = {}) {
  const a = ART[name];
  if (!a) throw new Error(`没有这幅像素画：${name}`);
  const w = a.rows[0].length;
  if (a.rows.some((r) => r.length !== w)) throw new Error(`像素画 ${name} 各行不一样宽`);
  const live = a.live || '';
  return `<svg class="pixel-art${cls ? ' ' + esc(cls) : ''}" viewBox="0 0 ${w} ${a.rows.length}" aria-hidden="true" focusable="false" shape-rendering="crispEdges">${paths(a.rows, (k) => `fill="${a.pal[k]}"${live.includes(k) ? ' class="pa-live"' : ''}`)}</svg>`;
}

// 草皮地面：g 亮草 G 草 k 草影 d 泥 D 深泥 e 浅泥。横向重复，铺满整行
const GROUND = [
  'GGGgGGGGGgGGGGGgGGGGGGgGGGGGgGGG',
  'GgGGGGkGGGGgGGGGGGkGGGGGGGGGGkGG',
  'kGGkGGkkGGkGGkGGGkkGGkGGGkGGkkGG',
  'dkkddkddkkddkdkkkddkkdkkkdkkddkk',
  'dddeddddddDddddddkddddDddddddedd',
  'DddddDdedddddDdddddddddddDdddddd',
  'dddDddddddeddddddDddeddddddddDdd',
];
const PX = 4; // 一格 4px，和 48px 像素标题的笔画一样粗

/** 横贯整屏的草皮线。同一页用两次时传不同的 id */
export function ground(id = 'ground') {
  const w = GROUND[0].length * PX, h = GROUND.length * PX;
  return `<svg class="ground" width="100%" height="${h}" aria-hidden="true" focusable="false" shape-rendering="crispEdges"><defs><pattern id="${esc(id)}" width="${w}" height="${h}" patternUnits="userSpaceOnUse"><g transform="scale(${PX})">${paths(GROUND, (k) => `class="gr-${k}"`)}</g></pattern></defs><rect width="100%" height="100%" fill="url(#${esc(id)})"/></svg>`;
}
