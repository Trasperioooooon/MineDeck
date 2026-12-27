// Node 26 --expose-internals，仅在盘点中用随 Node 分发的 Acorn 解析脚本。
const fs = require('node:fs'), { execFileSync } = require('node:child_process')
const { parse } = require('internal/deps/acorn/acorn/dist/acorn')
const files = execFileSync('git', ['ls-files', '-z'], {encoding:'utf8',maxBuffer:8<<20}).split('\0')
const read = f=>fs.readFileSync(f,'utf8')
const bins = new Map()
function add(k,f,s){
  if(!s || !/\p{Script=Han}/u.test(s))return
  if(!bins.has(k))bins.set(k,{files:new Set(),texts:new Set(),count:0,han:0})
  const b=bins.get(k)
  b.files.add(f); b.texts.add(s); b.count++; b.han+=s.match(/\p{Script=Han}/gu).length
}
for(const f of files){ if(f.includes('/devtest/') || f.includes('/stubs/'))continue
  if(/^internal\/web\/ui\/js\/.*\.js$/.test(f) || /^tools\/ui-dev\/tests\/[^/]+\.test\.js$/.test(f)){
    const ui=f.startsWith('internal')
    function walk(n){
      if(!n || typeof n!=='object')return
      const s=n.type==='Literal' && typeof n.value==='string' ? n.value :
        n.type==='TemplateElement' ? n.value.cooked : ''
      add(ui?'UI':'test',f,s)
      if(ui)add(f.split('/').slice(4,f.includes('/pages/')?6:5).join('/'),f,s)
      for (const v of Object.values(n)) walk(v)
    }
    walk(parse(read(f),{ecmaVersion:'latest',sourceType:ui?'module':'script'}))
  }
  if(/^(companion|bridge\/voicechat)\/.*\.java$/.test(f) || /^internal\/machost\/.*\.m$/.test(f)){
    for(const [s] of read(f).matchAll(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|"(?:\\.|[^"\\])*"/g))
      if(s.startsWith('"'))add(f.split('/')[0],f,s)
  }
  if(f.startsWith('companion/') && f.endsWith('/lang/zh_cn.json'))
    for(const s of Object.values(JSON.parse(read(f))))add('lang',f,s)
}
const news=JSON.parse(read('website/news/feed.json')).items
console.log('news',news.length)
for(const item of news)for(const v of [item.title,item.summary,item.fit,item.body,...(item.links||[]).map(x=>x.label)])add('news',item.id,v)
const kb=JSON.parse(read('website/data/kb.json'))
console.log('entries',kb.entries.length)
for(const c of kb.categories)add('category',c.id,c.name)
for(const [key,b] of bins)console.log(key,b.files.size,b.count,b.texts.size,b.han)
const cmap=new Set()
for(const f of files.filter(x=>/^internal\/web\/ui\/fonts\/.*\.woff2$/.test(x))){
  const output=execFileSync('fc-query',['--index','0','--format=%{charset}',f],{encoding:'utf8'})
  for(const range of output.trim().split(/\s+/)){
    const [a,b=a]=range.split('-').map(x=>parseInt(x,16))
    for(let i=a;i<=b;i++)cmap.add(i)
  }
}
for(const [label,chars] of [['JA',read('README_JA.md').match(/\p{Script=Han}/gu)],
  ['KO',read('README_KO.md').match(/\p{Script=Hangul}/gu)],['DE FR','„‚ßẞäëÖŸœ«»'],
  ['syllables',Array.from({length:11172},(_,i)=>String.fromCodePoint(i+0xac00))]]){
  const unique=[...new Set(chars)],missing=unique.filter(c=>!cmap.has(c.codePointAt(0)))
  console.log(label,unique.length,missing.length,missing.slice(0,15).join(''))
}
