function names(raw){
 return [...new Set(raw.split(/[,，、;；\n]+/).map(x=>x.trim()).filter(Boolean))]
}
function suggest(title){
 const m=title.normalize("NFKC").match(/(?:^|[^a-z0-9])\d{0,2}[a-z]{2,12}[-_ ]\d{3,6}\s+(.+)/i)
 if(!m)return []
 let s=m[1].trim(),after=/^(?:[468]K|1080p|2160p)\s+/i.test(s)
 s=s.replace(/^(?:[468]K|1080p|2160p)\s+/i,'')
 if(!after&&!/\s(?:[468]K|1080p|2160p)\b/i.test(s))return []
 const candidates=s.split(/\s(?:[468]K|1080p|2160p)\b/i)[0].split(/[\s、,，]+/)
 return [...new Set(candidates.slice(0,after?1:16).filter(n=>/^[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}ー々]{2,12}$/u.test(n)))]
}
function fanza(data,code){
 const [label,num]=code.toLowerCase().split('-')
 const hit=(data.result?.items||[]).filter(x=>[x.product_id,x.content_id].some(id=>{
  const m=String(id||'').toLowerCase().replace(/[-_]/g,'').match(/^([a-z0-9]+?[a-z])([0-9]+)$/)
  return m&&(m[1]===label||(!/^\d/.test(label)&&m[1].replace(/^\d+/,'')===label))&&Number(m[2])===Number(num)
 }))
 if(hit.length!==1)throw Error('没有唯一匹配的编号')
 const x=hit[0],i=x.iteminfo||{}
 return {title:x.title,date:x.date?.slice(0,10),studio:i.maker?.[0]?.name,series:i.series?.[0]?.name,actors:i.actress,genres:i.genre}
}
function bus(html,code){
 const clean=x=>x.replace(/<[^>]*>/g,' ').replace(/&amp;/gi,'&').replace(/&quot;/gi,'"').replace(/&#39;/g,"'").replace(/\s+/g,' ').trim().slice(0,1024)
 const first=re=>clean(html.match(re)?.[1]||'')
 const title=first(/<h3\b[^>]*>([\s\S]*?)<\/h3>/i)
 if(!code||title.split(/\s+/)[0].toUpperCase()!==code.toUpperCase())throw Error('ID mismatch')
 const items=kind=>[...new Set(Array.from(html.matchAll(/<a\b[^>]*href=["'][^"']*\/(star|studio|series|genre)\/[^"']+["'][^>]*>([\s\S]*?)<\/a>/gi)).filter(x=>x[1]===kind).map(x=>clean(x[2])).filter(Boolean))]
 return {title,studio:items('studio')[0],series:items('series')[0],genres:items('genre'),actors:items('star'),date:first(/(?:發行日期|发行日期|発売日|Release Date)[^0-9]{1,60}(\d{4}-\d\d-\d\d)/i)}
}
function readSource(r){
 if(r.Format?.startsWith('javbus:'))return bus(r.Body,r.Format.slice(7))
 const clean=x=>typeof x==='string'||typeof x==='number'?String(x).trim().slice(0,2048):''
 if(r.Format==='.nfo'){
  if(/<!DOCTYPE/i.test(r.Body))throw Error()
  const doc=new DOMParser().parseFromString(r.Body,'application/xml')
  if(doc.querySelector('parsererror')||doc.documentElement.localName!=='movie')throw Error()
  const all=s=>Array.from(doc.querySelectorAll(s),x=>clean(x.textContent)).filter(Boolean)
  return {title:all('movie > title')[0],studio:all('movie > studio')[0],date:all('movie > premiered, movie > releasedate')[0],series:all('movie > set > name')[0],actors:all('movie > actor > name'),genres:all('movie > genre')}
 }
 let data=JSON.parse(r.Body);if(r.Format?.startsWith("fanza:"))data=fanza(data,r.Format.slice(6))
 const get=k=>(r.Map?.[k]||k).split('.').reduce((o,key)=>o&&Object.hasOwn(o,key)?o[key]:undefined,data)
 const list=k=>[].concat(get(k)||[]).map(x=>clean(x?.name||x)).filter(Boolean)
 return {title:clean(get('title')),date:clean(get('date')),studio:clean(get('studio')),series:clean(get('series')),actors:list('actors'),genres:list('genres')}
}
function fillMissing(i,m,source){
 const pairs=[['原始标题',m.title],['片商',m.studio],['发行日期',m.date],['系列',m.series],]
 if(!m.actors.length&&!pairs.some(x=>x[1]))throw Error()
 if(!i.Fields.some(f=>f.Name==='分类'))for(const Value of new Set(m.genres.filter(Boolean)))i.Fields.push({Name:'分类',Kind:'文本',Value})
 for(const [Name,Value] of [...pairs,['元数据来源',source]])if(Value&&!i.Fields.some(f=>f.Name===Name))i.Fields.push({Name,Value,Kind:Name==='发行日期'&&/^\d{4}-\d\d-\d\d$/.test(Value)?'日期':'文本'})
}
async function runQueue(jobs,work,alive,delay,report){
 const failed=[];let done=0,attempts=0
 for(const job of jobs){
  let ok=false
  for(let k=0;k<3&&alive();k++){
   if(attempts++)await delay(k)
   if(!alive())break
   try{await work(job);ok=true;break}catch(e){if(e.permanent)break}
  }
  if(!alive())break
  if(!ok)failed.push(job.ID)
  report(++done,failed)
 }
 return {failed,done}
}
// Templates suggest tags and fields. Existing items remain plain, composable records.
const blueprints={
 '通用':['','来源 备注日期'],
 '图片':['图片','画师 分辨率 拍摄日期'],
 '插画':['图片/插画','画师 系列 作品编号'],
 '网络视频':['视频/网络','频道 发布日期 时长'],
 '影片':['影片','导演 年份 片商'],
 '画师':['人物/画师','别名 地区 风格'],
 '作者':['人物/作者','笔名 地区 代表作'],
 '演员':['人物/演员','别名 地区 出生日期'],
 '创作者':['人物/创作者','别名 领域'],
 '游戏':['游戏','开发商 发行商 游戏平台 发行日期 游玩进度'],
 '小说':['小说','作者 系列 阅读进度 出版社'],
 '书籍':['书籍','作者 ISBN 出版社 阅读进度'],
 '音乐':['音乐','艺术家 专辑 发行日期 曲风'],
 '写作':['写作','项目 章节 稿件状态'],
 '笔记':['笔记','主题 记录日期'],
 '网页':['网页','站点 作者 发布日期']
}
const typeGroups={'自由收藏':['通用','网页'],'视觉与视频':['图片','插画','网络视频','影片'],'人物':['画师','作者','演员','创作者'],'作品与创作':['游戏','小说','书籍','音乐','写作','笔记']}
function category(i){
 if(i.Storage)return i.Tags.includes("文件/图片")?"图片":i.Tags.includes("文件/音频")?"音乐":"通用"
 if(i.Videos?.length)return '影片'
 const tags=i.Tags?.split(/[\s,，]+/)||[]
 return Object.keys(blueprints).filter(k=>k!=='通用').sort((a,b)=>blueprints[b][0].length-blueprints[a][0].length)
 .find(k=>tags.some(t=>t===blueprints[k][0]||t.startsWith(blueprints[k][0]+'/')))||'通用'
}
function sourceURL(value){
 try{
  if(!/^https?:\/\//i.test(value)||/[\s\\]/.test(value))return ''
  const u=new URL(value)
  return !u.hostname||u.username||u.password?'':u.href
 }catch{return ''}
}
function identify(value){
 const href=sourceURL(value)
 if(!href)return null
 const u=new URL(href),host=u.hostname.toLowerCase(),path=u.pathname.split('/').filter(Boolean)
 const domain=d=>host===d||host.endsWith('.'+d)
 let platform=host,kind='网页',id=''
 if(domain('bilibili.com')||host==='b23.tv'){
  platform='哔哩哔哩'
  if(host==='space.bilibili.com'&&/^\d+$/.test(path[0])){kind='创作者';id=path[0]}
  else if(path[0]==='video'||host==='b23.tv'){kind='网络视频';id=host==='b23.tv'?'':path[1]}
 }else if(domain('youtube.com')||host==='youtu.be'){
  platform='YouTube'
  if(path[0]?.startsWith('@')||['channel','c','user'].includes(path[0])){kind='创作者';id=path[0][0]==='@'?path[0]:path[1]}
  else if(host==='youtu.be'||['watch','shorts','live','embed'].includes(path[0])){
   kind='网络视频';id=host==='youtu.be'?path[0]:path[0]==='watch'?u.searchParams.get('v'):path[1]
  }
 }else if(domain('pixiv.net')){
  platform='Pixiv'
  if(path.includes('artworks')){kind='插画';id=path[path.indexOf('artworks')+1]}
  else if(path.includes('users')){kind='画师';id=path[path.indexOf('users')+1]}
  else if(path.includes('novel')){kind='小说';id=u.searchParams.get('id')}
  else if(u.searchParams.has('illust_id')){kind='插画';id=u.searchParams.get('illust_id')}
 }else if(domain('artstation.com')){
  platform='ArtStation'
  if(path[0]==='artwork'||path[0]==='projects'){kind='插画';id=path[1]}
  else if(path.length===1&&!['learning','marketplace','blogs','jobs','search','channels'].includes(path[0])){kind='画师';id=path[0]}
 }
 return {href,platform,kind,id:(id||'').slice(0,160)}
}
function sourceOf(i){return sourceURL(i.Fields?.find(a=>a.Name==='来源链接')?.Value||'')}
function platformOf(i){return i.Fields?.find(a=>a.Name==='平台')?.Value||identify(sourceOf(i))?.platform||''}
function viewFields(i,key){
 const all=[...(i.Fields||[]),...(i.Derived||[])]
 return (i.View?.[key]||[]).flatMap(n=>all.filter(f=>f.Name===n))
}

function columnValue(i,n){return viewFields(i,'Columns').filter(f=>f.Name===n).map(f=>f.Value).join('、')||'—'}
function extraFields(i,key='Card'){
 if(i.View?.[key]?.length)return viewFields(i,key)
 return i.Fields.filter(f=>f.Name!=='来源链接'&&!(f.Name==='平台'&&sourceOf(i)))}
function keyOf(i){return String(i.ID)}
function isVideo(i){return !!i.Videos?.length||['网络视频','影片'].includes(category(i))}
function isPerson(i){return /(^|\s)人物(\/|\s|$)/.test(i.Tags)}
function symbol(i){
 const k=category(i)
 if(isPerson(i))return 'person'
 if(isVideo(i))return 'video'
 return ({'图片':'image','插画':'image','音乐':'music','游戏':'game','小说':'book','书籍':'book','笔记':'pen','写作':'pen','网页':'web'})[k]||'item'
}
const artPaths={
 item:'M6 4h12v17l-6-4-6 4z',video:'M3 5h18v14H3zM10 9l5 3-5 3z',
 person:'M16 8a4 4 0 1 1-8 0 4 4 0 1 1 8 0M4 21a8 6 0 1 1 16 0',
 image:'M3 4h18v16H3zM3 16l5-5 5 5 3-3 5 5M17 8a1 1 0 1 1-2 0 1 1 0 1 1 2 0',
 music:'M9 17V5l11-2v12M9 8l11-2M9 17a3 2.5 0 1 1-6 0 3 2.5 0 1 1 6 0M20 15a3 2.5 0 1 1-6 0 3 2.5 0 1 1 6 0',
 game:'M9 17l-3 3q-4 2-4-4L4 7q1-3 4-2l4 1 4-1q3-1 4 2l2 9q0 6-4 4l-3-3zM6 11h4m-2-2v4m7-1h.2m2-2h.2',
 book:'M12 6Q8 3 2 5v14q6-2 10 1 4-3 10-1V5q-6-2-10 1v14',
 pen:'M12 5H4v16h16v-8m-12 3 1-4 10-10 3 3-10 10z',
 web:'M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M2 12h20M12 2q-9 10 0 20 9-10 0-20'
}
