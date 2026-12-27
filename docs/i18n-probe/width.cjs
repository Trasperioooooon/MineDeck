// 仅重建向导末步的几何条件，文字是测量样本。
const { chromium }=require('playwright')
const fs=require('node:fs')
const variants=[['zh-CN','上一步','创建服务器'],['en','Back','Create server'],['ja','戻る','サーバーを作成'],['ko','이전','서버 만들기'],['de','Zurück','Server erstellen'],['fr','Précédent','Créer le serveur']]
async function run(){
 const b=await chromium.launch()
 try{
  const p=await b.newPage()
  const css=['fonts/fonts','styles/tokens','styles/base','styles/shell']
  const assets=Object.fromEntries(fs.readdirSync('internal/web/ui/fonts').filter(f=>f.endsWith('.woff2')).map(f=>['/fonts/'+f,fs.readFileSync('internal/web/ui/fonts/'+f)]))
  for(const f of css)assets['/'+f+'.css']=fs.readFileSync('internal/web/ui/'+f+'.css')
  const html='<!doctype html><html data-narrow><meta charset="utf-8">'+css.map(f=>'<link rel="stylesheet" href="/'+f+'.css">').join('')+
   '<div class="wnav"><div class="wnav-in"><button class="wbtn wbtn-back"><span class="wbtn-lbl"><svg class="ico"></svg><span></span></span></button>'+
   '<div class="wnav-dots">'+('<span class="wnav-dot"></span>'.repeat(3))+'<span class="wnav-dot on"></span></div>'+
   '<button class="wbtn wbtn-next wbtn-plain"><span class="wbtn-lbl"></span></button></div></div>'
  await p.route('**/*',r=>{
   const f=new URL(r.request().url()).pathname
   if(f==='/')return r.fulfill({body:html,contentType:'text/html'})
   if(!Object.hasOwn(assets,f))return r.abort()
   return r.fulfill({body:assets[f],contentType:f.endsWith('css')?'text/css':'font/woff2'})
  })
  await p.goto('https://probe.invalid/')
  for(const width of [320,360,390]){
   await p.setViewportSize({width,height:760})
   for(const v of variants){
    console.log(width,v[0],await p.evaluate(async ([lang,a,z])=>{
     document.documentElement.lang=lang
     const el=s=>document.querySelector(s)
     el('.wbtn-back span span').textContent=a
     el('.wbtn-next span').textContent=z
     document.body.offsetWidth
     await document.fonts.ready
     const box=s=>el(s).getBoundingClientRect()
     const dots=box('.wnav-dots')
     return [dots.left-box('.wbtn-back').right,box('.wbtn-next').left-dots.right].map(Math.round)
    },v))
   }
  }
 }finally{await b.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1})
