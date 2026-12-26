// Local video workflows are enabled independently of collection templates.
const mediaEnabled=ref(false)
async function toggleMedia(){
 const next=!mediaEnabled.value
 if(!await writeChoice('setModule','media',next))return
 if(!next){
  panel.value=hub.value=wall.value=faces.value=false
  clearTimeout(poll);actor.value=0;cast.value=provider.value=''
  resetFilters()
 }else await refresh()
}
function castRelations(item,raw){
 const entries=names(raw).filter(n=>!item.Links.some(l=>l.Role==='演员'&&l.Title===n))
 return entries.map(Title=>({Role:'演员',Tag:'人物/演员',Title}))
}
 const progress=ref(''),analyzing=ref(false),stop=ref(false)
 function describe(i){
  return [i.Width+'×'+i.Height,i.Codec.toUpperCase(),i.FPS?Number(i.FPS.toFixed(3))+' fps':'',i.Pixel,i.Seconds?Math.round(i.Seconds)+' 秒':'',i.Mbps?'总码率 '+i.Mbps.toFixed(2)+' Mbps':''].filter(Boolean).join(' · ')
 }
 async function analyze(id){
  if(busy.value||!token.value)return
  const g=generation,dir=root.value
  busy.value=analyzing.value=true;stop.value=false;progress.value='正在读取视频参数…'
  let cursor=0,good=0,bad=0
  try{
   do{
    const r=await api('analyze',{Root:dir,VideoID:id,Cursor:cursor})
    if(g!==generation)return
    if(r.Status==='tool'){progress.value='请将随包的 ffprobe.exe 放在主程序同一目录。';return}
    if(r.Status==='busy'){progress.value='已有任务正在运行。';return}
    if(r.Status==='done')break
    if(r.Status==='ok')good++;else bad++
    cursor=r.Cursor;progress.value='已分析 '+good+' 个，失败 '+bad+' 个'
   }while(!id&&!stop.value)
   progress.value=(stop.value?'已停止':'分析完成')+' · 成功 '+good+' · 失败 '+bad+(bad?'。请重扫或检查视频格式。':'')
   await refresh()
  }catch{if(g===generation)progress.value='无法分析，请重新解锁或重试。'}
  finally{if(g===generation)busy.value=analyzing.value=false}
 }
 async function scan(){
  if(busy.value||!token.value)return
  const g=generation;busy.value=true;report.value='';arm()
  try{
   const r=await api('scan',{Root:root.value})
   if(g!==generation)return
   report.value=r.Offline?'目录离线，已保留索引。':'发现 '+r.Found+' 个视频 · 新增收藏 '+r.Created+' 条 · 新增文件 '+r.Added+' · 更新 '+r.Changed+' · 未变 '+r.Unchanged+' · 缺失 '+r.Missing
   q.value='';filter('')
  }catch{if(g===generation)report.value='扫描失败。请检查路径、权限、目录重叠或解锁状态。'}
  finally{if(g===generation)busy.value=false}
 }
 async function drives(){try{await api('drives');root.value='';await refresh()}catch{msg.value='请先暂停任务再检测硬盘。'}}
 const dup=ref([]),checked=ref(false)
 async function getDup(){const g=generation;const list=await api('duplicates');if(g===generation){dup.value=list;checked.value=true}}
 async function variant(v){const Value=prompt('同一影片可设置不同版本，如 原版 / 压缩版 / 分段 1',v.Label);if(Value===null)return;await api('variant',{VideoID:v.ID,Value});v.Label=Value}
function actorsView(){tiles.value=bulk.value=advanced.value=false;const next=!faces.value;rows.value=[];bin.value=grid.value=wall.value=false;resetFilters();faces.value=next;if(next)filter('人物/演员')}
async function avatar(event){
 const file=event.target.files?.[0],g=generation,d=detail.value
 if(!file)return
 if(file.size>4194304){detailMsg.value='头像最大 4 MiB';return}
 const reader=new FileReader()
 reader.onload=async()=>{
  if(g!==generation||d!==detail.value)return
  try{await api('avatar',{Focus:d.ID,Image:reader.result.split(',')[1]});if(g===generation){d.HasCover=true;await cover(d);detailMsg.value='头像已保存'}}catch{if(g===generation)detailMsg.value='无法保存，请用 JPEG 或 PNG'}}
 reader.readAsDataURL(file)
}
const frames=ref({}),seconds=ref({})
function forgetFrames(){for(const x of Object.values(frames.value))URL.revokeObjectURL(x);frames.value={};seconds.value={}}
async function frame(v,Kind){
 const d=detail.value,g=generation
 try{
  const Offset=Number(seconds.value[v.ID]??Math.floor((v.Info?.Seconds||0)/4))
  const r=await fetch('/api',{method:'POST',headers:{'Content-Type':'application/json','X-Session':token.value},body:JSON.stringify({Op:'frame',VideoID:v.ID,Offset,Kind})})
  if(!r.ok)throw Error()
  const blob=await r.blob()
  if(d!==detail.value||g!==generation)return
  if(frames.value[v.ID])URL.revokeObjectURL(frames.value[v.ID])
  frames.value[v.ID]=URL.createObjectURL(blob)
  if(Kind==='poster'){await cover(d);detailMsg.value='封面已更新'}
  if(Kind==='capture')v.Second=Offset
 }catch{if(g===generation)detailMsg.value='截图失败，请检查文件、时间与 FFmpeg。'}
}
 const hub=ref(false),job=ref({}),jobRoot=ref(''),jobKind=ref('参数分析'),tip=ref('')
 let poll
 async function work(op){
  const g=generation
  if(op==='jobStart'&&job.value.State==='已暂停'&&!confirm('新任务会替换现有进度，继续？'))return
  try{
   const j=await api(op,{Root:jobRoot.value,Kind:jobKind.value})
   if(g!==generation)return
   job.value=j;tip.value='';clearTimeout(poll)
   if(j.State==='运行中'&&hub.value)poll=setTimeout(()=>work('jobStatus'),1800)
   else if(j.State==='已完成')refresh()
  }catch{if(g===generation)tip.value='无法操作任务，请检查目录或会话。'}
 }
 function openHub(){hub.value=!hub.value;clearTimeout(poll);if(hub.value){jobRoot.value=roots.value[0]||'';work('jobStatus')}}
 async function scrape(retry=false){
  const jobs=allMode.value?(await matches(true)).filter(i=>!retry||failed.value.includes(i.ID)):rows.value.filter(i=>i.Videos?.length&&(retry?failed.value:picked.value).includes(i.ID))
  const Provider=source.value.trim(),g=generation
  if(!jobs.length||busy.value)return
  if(!confirm((Provider?'向 '+Provider+' 提交 '+jobs.length+' 个编号':'从本地读取 '+jobs.length+' 部影片')+'，补充空缺字段并关联演员？每条最多尝试 3 次。'))return
  busy.value=true;cancelled.value=false;failed.value=[];queue.value='准备读取…'
  const alive=()=>generation===g&&!cancelled.value
  try{
   const result=await runQueue(jobs,async i=>{
    if(!i.Fields){const current=(await api('detail',{Focus:i.ID})).Entry;if(current.Rev!==i.Rev||!alive())throw Object.assign(Error(),{permanent:true});i=current}
    const r=await multi(i,Provider)
    if(!alive())return
    const m=r.data,item=JSON.parse(JSON.stringify(i))
    fillMissing(item,m,r.Name)
    item.RelatedItems=castRelations(item,m.actors.join('、'))
    delete item.Videos
    try{await api('edit',{Item:item})}catch{throw Object.assign(Error(),{permanent:true})}
   },alive,k=>new Promise(resolve=>setTimeout(resolve,Provider?1600*(k+1):100)),(n,bad)=>{queue.value='已处理 '+n+' / '+jobs.length+' · 失败 '+bad.length})
   if(g!==generation)return
   failed.value=result.failed;queue.value=(cancelled.value?'已停止':'已完成')+' · 成功 '+(result.done-result.failed.length)+' · 未处理 '+(jobs.length-result.done)+(result.failed.length?' · 失败编号 #'+result.failed.join('、#'):'')
   await refresh()
  }finally{if(g===generation)busy.value=false}
 }
function combine(list){
 const m={actors:[],genres:[]}
 for(const x of list){
  for(const k of ['title','date','studio','series'])if(!m[k]&&x[k])m[k]=x[k]
  for(const k of ['actors','genres'])m[k]=[...new Set([...m[k],...(x[k]||[])])]
 }
 return m
}
async function multi(i,spec){
 const g=generation,parts=[...new Set((spec||'local').split(/[,，>]/).map(x=>x.trim()).filter(Boolean))]
 if(parts.length>8)throw Error()
 const list=[],used=[]
 for(const src of parts){
  if(g!==generation)throw Error()
  try{
   const r=await api('metadata',{Item:{ID:i.ID},Provider:src==='local'?'':src,Code:product(i)})
   const x=readSource(r)
   if(x.title||x.studio||x.date||x.series||x.actors.length||x.genres.length){list.push(x);used.push(r.Name)}
  }catch(e){if(parts.length===1)throw e}
 }
 if(!list.length)throw Error()
 return {data:combine(list),Name:used.join(' > ')}
}
 const provider=ref(''),feedback=ref('')
 function product(i){return i.Fields.find(a=>a.Name==='番号')?.Value||''}
 async function metadata(){
  const i=draft.value,g=generation,Provider=provider.value.trim(),Code=product(i)
  if(Provider&&!confirm('将向已配置的 '+Provider+' 请求编号 '+Code+' 的元数据，继续吗？'))return
  feedback.value='读取中…'
  try{
   const r=await multi(i,Provider)
   if(g!==generation||draft.value!==i)return
   const m=r.data;fillMissing(i,m,r.Name)
   cast.value=names([cast.value,...m.actors].join('、')).join('、')
   feedback.value='已补充空缺字段，请核对后保存。来源 '+r.Name
  }catch(e){if(g===generation&&draft.value===i)feedback.value=e.status===424?'请配置 KOLLECTION_DMM_API_ID 和 KOLLECTION_DMM_AFFILIATE_ID 后重启。':'没有匹配资料。请检查同目录文件、插件配置或编号。'}
 }
 const actors=ref([]),actor=ref(0),cast=ref(''),personSearch=ref('')
