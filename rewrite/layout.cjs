// Exercise the same embedded HTML at several viewport sizes without a real library.
const {chromium}=require('playwright-core')
const {readFileSync}=require('node:fs')
const assert=require('node:assert/strict')
const html=readFileSync('index.html','utf8').replaceAll('__VERSION__','v'+readFileSync('VERSION','utf8').trim())
const mock=[
 ['雨后的京都 · 色彩练习','图片/插画 城市','收集雨后街道的色彩，作为下次绘画的参考。',[['来源链接','https://www.pixiv.net/artworks/123456'],['平台','Pixiv'],['画师','青川'],['系列','雨与街道']]],
 ['设计中的设计','书籍 设计/灵感','',[['作者','原研哉'],['出版社','山东人民出版社']]],
 ['山海之间 · 生活在极地','视频/网络 纪录片','',[['来源链接','https://www.youtube.com/watch?v=example'],['平台','YouTube'],['频道','North Studio'],['时长','27 分钟']]],
 ['黄昏的回声','音乐 原声','',[['艺术家','夏野'],['专辑','季节来信']]],
 ['第二章 · 沿海列车','写作 笔记','列车穿过隧道时，窗外的海面忽然亮了起来。',[]],
 ['Untitled '.repeat(45)+'word'.repeat(65),'摄影 旅行 设计 书籍 资料 参考 灵感','',[]]
].map(([Title,Tags,Note,pairs],i)=>({
 ID:i+1,Rev:1,Title,Tags,Note,Private:i===2,Fields:pairs.map(([Name,Value])=>({Name,Value,Kind:'文本'})),
 Videos:i===2?[{ID:1,Path:'X:\\Demo\\polar.mp4',Bytes:1280000000,Second:-1}]:[],Links:[],
 Profile:{Favorite:i===2,Rating:i===2?4:0,State:i===2?'在看':''}
}))
;(async()=>{
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try{
 const p=await browser.newPage({viewport:{width:1360,height:860},locale:'zh-CN'})
 const errors=[]
 p.on('pageerror',e=>{console.error(e);errors.push(e)})
 p.setDefaultTimeout(10000)
 let empty=true
 await p.route('**/*',route=>{
  const req=route.request(),path=new URL(req.url()).pathname
  if(path==='/vue.js')return route.fulfill({path:'node_modules/vue/dist/vue.global.prod.js',contentType:'text/javascript'})
  if(path==='/')return route.fulfill({body:html,contentType:'text/html; charset=utf-8'})
  if(path!=='/api')return route.abort()
  const d=req.postDataJSON()
  if(d.Op==='unlock')return route.fulfill({json:'fixture'})
  if(d.Op==='detail')return route.fulfill({json:{Entry:mock[2],Incoming:[],Aliases:[]}})
  if(d.Op!=='list')return route.fulfill({status:204})
  const rows=empty?[]:mock.filter(i=>(!i.Private||req.headers()['x-session'])&&i.Title.includes(d.Query)&&(!d.Tag||i.Tags.includes(d.Tag))&&(!d.Criteria.Favorite||i.Profile.Favorite))
  return route.fulfill({json:{Items:rows,Total:rows.length,Tags:empty?[]:['图片','图片/插画','书籍','视频','视频/网络','音乐','人物','写作','笔记','设计','设计/灵感'],Roots:empty?[]:['X'],Rules:empty?{}:{'每周精选':'{}'},Actors:[]}})
 })
 const capture=async name=>p.screenshot({path:'ui-check/'+name+'.png',animations:'disabled'})
 const fit=async()=>assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),'horizontal overflow at '+p.viewportSize().width)
 const size=async(width,height=844)=>{await p.setViewportSize({width,height});await fit()}
 await p.goto('http://127.0.0.1:5279/')
 await p.getByText('还没有收藏',{exact:true}).waitFor()
 await capture('empty')
 empty=false
 await p.keyboard.press('Alt+k')
 await p.getByLabel('私密库密码',{exact:true}).fill('mock-only-password')
 await p.getByRole('button',{name:'解锁',exact:true}).click()
 await p.getByText('6 条收藏',{exact:true}).waitFor()
 await capture('desktop')
 await p.locator('.mode').click()
 await capture('dark')
 await p.locator('.mode').click()
 await p.locator('article').nth(2).getByText('详情',{exact:true}).click()
 await capture('detail')
 await p.keyboard.press('Escape')
 for(const w of [1024,861,768,640,430,375,360,320,390])await size(w)
 await capture('mobile')
 await p.locator('.hamburger').click()
 await p.locator('aside').getByText('星标收藏',{exact:true}).click()
 await p.getByText('1 条收藏',{exact:true}).waitFor()
 await p.locator('.chips .chip').first().click()
 await p.getByText('6 条收藏',{exact:true}).waitFor()
 await p.getByText('组合筛选',{exact:true}).click()
 await fit()
 await p.getByPlaceholder('例如 7680').fill('7680')
 await p.getByText('应用筛选',{exact:true}).click()
 await p.locator('.chips').getByText('宽度 ≥ 7680',{exact:true}).waitFor()
 await p.locator('.chips .chip').first().click()
 assert.equal(await p.getByLabel('发行年份起',{exact:true}).inputValue(),'')
 assert.equal(await p.getByLabel('发行年份止',{exact:true}).inputValue(),'')
 await p.getByText('新建收藏',{exact:true}).click()
 await fit()
 await p.getByLabel('收藏模板',{exact:true}).selectOption({label:'写作'})
 await p.getByPlaceholder('在这里写作或记录想法…').fill('FIRST\nSECOND')
 await fit()
 await p.getByText('取消',{exact:true}).click()
 await p.getByText('画廊',{exact:true}).click()
 await fit()
 await size(1360,860)
 await capture('gallery')
 await p.getByText('新建收藏',{exact:true}).click()
 await p.getByLabel('来源链接',{exact:true}).fill('https://www.artstation.com/artwork/demo')
 await p.locator('.sourceBox .chip').waitFor()
 assert.equal(await p.getByLabel('收藏模板',{exact:true}).inputValue(),'插画')
 await p.getByPlaceholder('标题',{exact:true}).fill('远方的灯塔')
 await capture('editor')
 await p.getByText('取消',{exact:true}).click()
 await size(390)
 await p.getByText('表格',{exact:true}).click()
 await fit()
 await p.locator('.lock').click()
 await p.getByText('5 条收藏',{exact:true}).waitFor()
 assert.equal(await p.getByText(mock[2].Title,{exact:true}).count(),0)
 assert.equal(errors.length,0)
 console.log('PASS Chrome mobile, long content, theme, detail, favorites, editor, filtering, grid and locking')
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1})
