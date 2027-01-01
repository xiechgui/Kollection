const {chromium}=require('playwright-core')
const fs=require('node:fs')
const assert=require('node:assert/strict')
const build=require('./ui/build.cjs')
;(async()=>{
 await build()
 fs.mkdirSync('ui-check',{recursive:true})
 const browser=await chromium.launch({channel:'chrome',headless:true})
 try {
  const page=await browser.newPage()
  page.setDefaultTimeout(7500)
  const errors=[]
  page.on('pageerror',e=>{errors.push(e);console.error(e)})
  const b={ID:'public',Name:'普通库'}
  let files=false
  const state={revision:0,tags:[],properties:[],items:[]}
  await page.route('http://127.0.0.1:5280/**',async route=>{
    const req=route.request(),path=new URL(req.url()).pathname
    if(path.startsWith('/api/v1/libraries'))return route.fulfill({json:req.method()==='GET'?[b]:{Book:b,Token:'test'}})
    if(path==='/api/v1/workflows')return route.fulfill({json:[]})
    if(path==='/api/v1/capabilities')return route.fulfill({json:[{plugin:'library-count',id:'catalog.search',provider:'收藏统计',name:'搜索收藏',input:'text',output:'items',fingerprint:'demo',approval:'demo'}]})
    if(path==='/api/v1/tasks')return route.fulfill({json:[{id:"one",plugin:"sample",name:"字段完整度",version:"1.0",done:340,total:500,message:"正在检查字段",status:"running",cooperative:true,started:"2026-12-27T01:00:00Z"}]})
    if(path==='/api/v1/plugins/status')return route.fulfill({json:[]})
    if(path==='/api/v1/files/page')return route.fulfill({json:{
      count:2,queue:2,copies:0,revision:1,drives:[{id:'demo',mounts:'D:',count:2,active:2,bytes:67326307}],
      items:state.items.map(x=>({...x,locations:x.values.loc.map(v=>v.text),pending:(x.values.issues||[]).map(v=>v.text)}))
    }})
    if(path==='/api/v1/preferences/disks')return route.fulfill({json:{demo:'资料盘'}})
    if(files&&path==='/api/v1/plugins')return route.fulfill({json:{packages:[{installed:{
      fileImport:{kind:'index'},mapping:{file:{tag:'files',fields:{locations:'loc',pending:'issues'}}}
    }}]}})
    if(path==='/api/v1/plugins')return route.fulfill({json:{python:true,issues:[],directory:'C:/Kollection/data/v1/plugins',packages:[{id:'library-count',available:{name:'收藏统计',version:'1.0',description:'只读示例',permissions:['item.read'],fingerprint:'a'.repeat(64)}},{id:'field-check',available:{...JSON.parse(fs.readFileSync('examples/field-check/plugin.json','utf8')),fingerprint:'b'.repeat(64)}}]}})
    if(path==='/api/v1/resources/covers')return route.fulfill({json:{}})
    if(path==='/api/v1/items/item0')return route.fulfill({json:{...state.items[0],incoming:[],targets:{},revision:1}})
    if(path==='/api/v1/resources/item0')return route.fulfill({json:{revision:1,resources:[
      {id:'1',kind:'attachment',name:'初版封面.png',image:true,size:42800,mime:'image/png',cover:true},
      {id:'2',kind:'local',name:'电子书',locator:'D:/原始文件/图书/'+ 'A'.repeat(130)+'.pdf'},
      {id:'3',kind:'web',name:'出版社介绍',locator:'https://example.org/books/1'}]}})
    if(path==='/api/v1/events')return route.fulfill({status:204})
    if(path.startsWith('/api/v1/'))return route.fulfill({json:{...state,counts:{w:3},total:state.items.length}})
    if(path==='/'||path.startsWith('/assets/'))return route.fulfill({path:'webdist'+(path==='/'?'/index.html':path)})
    return route.abort()
  })
  async function shot(name){
    await page.screenshot({path:'ui-check/'+name+'.png',fullPage:true})
    assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),name)
    console.log('PASS layout',name)
  }
  for(const [size,width,height] of [['desktop',1360,860],['mobile',390,844]]){
    await page.setViewportSize({width,height})
    state.tags=[];state.properties=[];state.items=[]
    await page.goto('http://127.0.0.1:5280/')
    await page.getByText('从第一个标签开始').waitFor()
    await shot(size+'-welcome')
    state.tags=[{id:'w',name:'作品',parent:''},{id:'a',name:'人物',parent:''},{id:'b',name:'图书',parent:'w'}]
    state.properties=[{id:'publisher',owner:'b',name:'出版社',kind:'text',mode:'single',target:'',reverse:'',extras:[],options:[]},{id:'author',owner:'w',name:'作者',kind:'reference',mode:'list',target:'a',reverse:'创作的作品',extras:['署名','分工'],options:[]}]
    state.items=['设计中的设计','A'.repeat(150),'平面设计与日常生活'].map((name,k)=>({id:'item'+k,name,tags:['b'],values:{},updatedAt:'2026-12-26'}))
    await page.getByRole('button',{name:'启用示例标签包'}).click()
    await page.getByText('作者',{exact:true}).waitFor()
    await shot(size+'-tags')
    await page.locator('nav button').first().click()
    await page.locator('.record').first().waitFor()
    await shot(size+'-items')
    await page.locator('.record').first().click()
    await page.getByText('初版封面.png').waitFor()
    await shot(size+'-resources')
    await page.getByRole('button',{name:'关闭',exact:true}).click()
    await page.getByText('新建收藏',{exact:true}).click()
    await page.getByLabel('作品 / 图书').check()
    await shot(size+'-editor')
    await page.getByRole('button',{name:'取消'}).click()
    await page.getByRole('button',{name:'插件管理'}).click()
    await page.locator('[data-plugin="library-count"]').getByRole('button',{name:'安装',exact:true}).waitFor()
    await shot(size+'-plugins')
    await page.locator('[data-plugin="library-count"]').getByRole('button',{name:'安装',exact:true}).click()
    await page.getByRole('button',{name:'确认安装'}).waitFor()
    await shot(size+'-grant')
    await page.getByRole('button',{name:'取消'}).click()
    await page.locator('[data-plugin="field-check"]').getByRole('button',{name:'安装',exact:true}).click()
    await page.getByLabel('统计对象标签',{exact:true}).selectOption('b')
    await page.getByLabel('文本字段',{exact:true}).selectOption('publisher')
    await shot(size+'-mapping')
    await page.getByRole('button',{name:'取消'}).click()
    await page.getByRole('button',{name:'任务中心'}).click()
    await page.getByRole('button',{name:'暂停'}).waitFor()
    await shot(size+'-tasks')
    await page.locator('nav').getByRole('button',{name:'工作流',exact:true}).click()
    await page.getByRole('button',{name:'新建工作流'}).click()
    await page.getByLabel('工作流名称').fill('查找已有收藏')
    await page.getByRole('button',{name:'添加步骤'}).click()
    await page.getByRole('button',{name:'添加条件'}).click()
    await page.getByLabel('条件字段').waitFor()
    await shot(size+'-workflow')
    files=true
    const name='冬日海岸 · 剪辑稿.mp4'
    const loc={path:'D:\\旅行\\'+name,vol:'demo',sig:'sample',created:'today',modified:'today',state:'待处理',size:67108864}
    const value=x=>({text:JSON.stringify(x)})
    state.tags=[{id:'files',name:'文件',parent:''}]
    state.properties=[]
    state.items=[{id:'item1',name,tags:['files'],values:{loc:[value(loc)],issues:[value({...loc,reason:'同路径文件变化'})]},updatedAt:'2026-12-26'},
      {id:'item2',name:'山谷.jpg',tags:['files'],values:{loc:[value({...loc,path:'D:\\相册\\'+'A'.repeat(128)+'.jpg',state:'丢失',size:217443})]},updatedAt:'2026-12-26'}]
    await page.reload()
    await page.getByRole('button',{name:'文件中心'}).click()
    await page.getByRole('button',{name:'更新原对象'}).waitFor()
    await shot(size+'-file-center')
    await page.getByRole('button',{name:/磁盘.*1/}).click()
    await page.getByRole('button',{name:'保存别名'}).waitFor()
    await shot(size+'-volumes')
    files=false
  }
  assert.deepEqual(errors,[])
 } finally {await browser.close()}
})().catch(e=>{console.error(e);process.exit(1)})
