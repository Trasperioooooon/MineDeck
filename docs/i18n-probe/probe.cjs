// 离线运行。把不同规模的词包写到空的试验目录，不修改工作树。
const fs = require('node:fs'), path = require('node:path'), assert=require('node:assert/strict')
const { chromium } = require('playwright')
const dest = path.resolve(process.argv[2])
fs.mkdirSync(dest)
const rows = {
  'zh-CN':['启动服务器','停止服务器','{n} 名玩家','{n} 名玩家','在访达中显示','打开文件夹','端口 {port} 已被占用','保存「{name}」'],
  en:['Start server','Stop server','{n} player','{n} players','Show in Finder','Open folder','Port {port} is in use','Save “{name}”'],
  ja:['サーバーを起動','サーバーを停止','プレイヤー {n} 人','プレイヤー {n} 人','Finder で表示','フォルダーを開く','ポート {port} は使用中です','「{name}」を保存'],
  ko:['서버 시작','서버 중지','플레이어 {n}명','플레이어 {n}명','Finder에서 보기','폴더 열기','포트 {port} 사용 중','「{name}」 저장'],
  de:['Server starten','Server stoppen','{n} Spieler','{n} Spieler','Im Finder anzeigen','Ordner öffnen','Port {port} ist belegt','„{name}“ speichern'],
  fr:['Démarrer le serveur','Arrêter le serveur','{n} joueur','{n} joueurs','Afficher dans le Finder','Ouvrir le dossier','Le port {port} est occupé','Enregistrer « {name} »']
}
const fields=['server.start','server.stop','players.one','players.other','folder.darwin','folder.default','error.busy','save']
const langs=Object.keys(rows)
const moduleSource = `export function make(lang,pack,base){
 const pr=new Intl.PluralRules(lang),nf=new Intl.NumberFormat(lang)
 return (id,data={})=>{
  const key=id==='players'?id+'.'+pr.select(data.n):id
  const msg=pack[key]??pack[id+'.other']??base[key]??base[id+'.other']??'…'
  return msg.replace(/\\{(\\w+)\\}/g,(_,k)=>typeof data[k]==='number'&&k!=='port'?nf.format(data[k]):String(data[k]??'…'))
 }
}`
const engine= 'data:text/javascript,'+encodeURIComponent(moduleSource)
const samples={}
for(const size of [8,512,6000]){
 const files={'i18n.js':moduleSource};samples[size]={}
 for(const lang of langs){
  const pack={}
  for(let i=0;i<size;i++){
   const j=i%fields.length
   pack[(i<fields.length?'':'demo.'+i+'.')+fields[j]]=rows[lang][j]
  }
  samples[size][lang]=pack
  files[lang+'.js']='export default '+JSON.stringify(pack)
 }
 const folder=path.join(dest,String(size)); fs.mkdirSync(folder)
 for(const [f,body] of Object.entries(files))fs.writeFileSync(path.join(folder,f),body)
 console.log(size,'sum',Object.values(files).reduce((a,b)=>a+Buffer.byteLength(b),0),'fr',Buffer.byteLength(files['fr.js']))
}
async function run(){
 const {make}=await import(engine)
 for(const lang of langs){
  const t=make(lang,samples[8][lang],samples[8]['zh-CN'])
  for(const n of [0,1,2,10000,1000000]){
   const which=new Intl.PluralRules(lang).select(n)==='one'?2:3
   assert.equal(t('players',{n}),rows[lang][which].replace('{n}',n.toLocaleString(lang)))
  }
  assert.equal(t('folder.darwin'),rows[lang][4])
  assert.equal(t('error.busy',{port:25565}),rows[lang][6].replace('{port}','25565'))
  assert.equal(t('save',{name:'<b>{n}$&'}),rows[lang][7].replace('{name}',()=>'<b>{n}$&'))
 }
 assert.equal(make('fr',{},samples[8].en)('server.start'),'Start server')
 assert.equal(make('fr',{},samples[8].en)('missing'),'…')
 const browser=await chromium.launch({headless:true})
 try{
  console.log('Chromium',browser.version())
  const page=await browser.newPage()
  const times={0:[],8:[],512:[],6000:[]}
  const cases=Object.keys(times)
  // 所有请求都由本机的内存数据应答。每次导航重建文档，禁用 HTTP 缓存。
  await page.route('**/*',async route=>{
   const {pathname}=new URL(route.request().url())
   const [_,size,file]=pathname.split('/')
   if(!cases.includes(size))return route.abort()
   if(file==='i18n.js'||file==='fr.js')return route.fulfill({contentType:'text/javascript',body:fs.readFileSync(path.join(dest,size,file))})
   if(file!=='index.html')return route.abort()
   const script=size==='0'?'const text="Démarrer le serveur";':
      'import {make} from "./i18n.js";import fr from "./fr.js"; const t=make("fr",fr,{});'
   const expr=size==='0'?'text':'t("server.start")'
   return route.fulfill({contentType:'text/html',body:'<!doctype html><meta charset="UTF-8"><body><script type="module">'+script+
     'for(let i=0;i<24;i++){let el=document.createElement("button");el.textContent='+expr+';document.body.append(el)}'+
     'document.body.offsetWidth;window.ready=performance.now()</script>'})
  })
  for(let i=-5;i<50;i++)for(let j=0;j<cases.length;j++){
   const size=cases[(j+i+8)%4]
   await page.goto('https://probe.invalid/'+size+'/index.html')
   const [ms,txt,count]=await page.evaluate(()=>[window.ready,document.querySelector('button').textContent,document.querySelectorAll('button').length])
   assert.ok(ms>0);assert.equal(txt,rows.fr[0]);assert.equal(count,24)
   if(i>=0)times[size].push(ms)
  }
  for(const [size,series] of Object.entries(times)){
   series.sort((a,b)=>a-b)
   console.log(size,'p50',((series[24]+series[25])/2).toFixed(2),'p95',series[47].toFixed(2))
  }
  fs.writeFileSync(path.join(dest,'timings.json'),JSON.stringify(times))
 }finally{await browser.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1})
