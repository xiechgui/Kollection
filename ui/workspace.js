const app=Vue.createApp({setup(){
 const {ref}=Vue,q=ref(''),rows=ref([]),draft=ref({}),edit=ref(false),pw=ref(''),auth=ref(false),token=ref(''),msg=ref('')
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
 const root=ref(''),panel=ref(false),busy=ref(false),report=ref(''),roots=ref([])
 function size(n){return n>=1099511627776?(n/1099511627776).toFixed(2)+' TiB':n>=1073741824?(n/1073741824).toFixed(2)+' GiB':n>=1048576?(n/1048576).toFixed(1)+' MiB':n+' B'}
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
 function newClause(Kind){
  if(Kind==='group'||Kind==='link')return {Kind,Not:false,Mode:'all',Reverse:false,Role:'',Children:Kind==='group'?[newClause('tag')]:[]}
  return {Kind,Not:false,Mode:'contains',Value:'',Property:'',Tag:'',Upper:''}
 }
 function switchClause(row,kind){row.parent.Children.splice(row.index,1,newClause(kind))}
 function flattenTree(root){
  const out=[]
  function walk(x,parent,index,depth,inLink){
   out.push({x,parent,index,depth,inLink})
   x.Children?.forEach((c,i)=>walk(c,x,i,depth+1,inLink||x.Kind==='link'))
  }
  if(root)walk(root,null,0,0,false)
  return out
 }
 const logicRows=Vue.computed(()=>flattenTree(pending.value.Tree))
 function validateTree(tree){
  const rows=flattenTree(tree)
  if(rows.length>40)return false
  return rows.every(({x,depth})=>{
   if(depth>5)return false
   if(x.Kind==='group')return x.Children.length>0
   if(x.Kind==='link')return true
   if(x.Kind==='tag')return !!x.Tag&&!/[，,\s]|^\/|\/\/|\/$/.test(x.Tag)&&x.Tag.split('/').length<=12&&new TextEncoder().encode(x.Tag).length<=512
   if(x.Kind==='title')return !!x.Value
   if(!x.Property||new TextEncoder().encode(x.Property).length>160)return false
   if(x.Mode!=='range')return x.Mode==='has'||!!x.Value
   return !!(x.Value||x.Upper)&&(!x.Value||!x.Upper||Number(x.Value)<=Number(x.Upper))
  })
 }
 function blank(){return {Tree:null,Exact:false,EdgeName:'',EdgeValue:'',FieldName:'',FieldValue:'',Role:'',Favorite:false,Rating:0,State:'',Actor:0,Tag:'',Exclude:'',Studio:'',Cover:'',Codec:'',Status:'',From:'',To:'',Width:'',FPS:''}}
 const advanced=ref(false),pending=ref(blank()),criteria=ref({}),active=ref(false)
 function filterForm(values){
  const draft={...blank(),...values}
  for(const k of ['From','To','Width','FPS'])if(!draft[k])draft[k]=''
  return draft
 }
 function applyFilters(){
  if(!validateTree(pending.value.Tree)){msg.value='请检查空条件、标签和数值范围。';return}
  const {Tag,Actor,...c}=JSON.parse(JSON.stringify(pending.value))
  for(const k of ['From','To','Width','FPS'])c[k]=Number(c[k])||0
  if(c.To&&c.From>c.To){msg.value='起始年份不能晚于截止年份';return}
  actor.value=Actor;criteria.value=c;active.value=!!(Actor||Tag||Object.values(c).some(Boolean));filter(Tag)
 }
 function resetFilters(){pending.value=blank();criteria.value={};active.value=false;actor.value=0;q.value='';filter('')}
 const wall=ref(false),expanded=ref(0)
 const covers=ref({}),coverMessage=ref('')
 function release(){for(const url of Object.values(covers.value))URL.revokeObjectURL(url);covers.value={}}
 async function cover(i,fetchNew=false){
  const g=generation,n=seq,Provider=fetchNew?provider.value.trim():'',Code=product(i)
  if(Provider&&!confirm('将向 '+Provider+' 请求 '+Code+' 的封面，继续吗？'))return
  if(fetchNew)coverMessage.value='正在缓存封面…'
  try{
   const r=await fetch('/api',{method:'POST',headers:{'Content-Type':'application/json','X-Session':token.value},body:JSON.stringify({Op:fetchNew?'cacheCover':'cover',Item:{ID:i.ID},Provider,Code})})
   if(!r.ok)throw Error()
   const blob=await r.blob()
   // A debounced list refresh must not suppress a save in the still-open editor.
   if(g!==generation||(fetchNew?draft.value!==i:n!==seq))return
   if(covers.value[keyOf(i)])URL.revokeObjectURL(covers.value[keyOf(i)])
   covers.value[keyOf(i)]=URL.createObjectURL(blob)
   if(fetchNew){i.HasCover=true;arm();coverMessage.value='封面已存入当前库。'}
  }catch{if(g===generation&&fetchNew&&draft.value===i)coverMessage.value='读取失败，请检查封面位置和格式。'}
 }
 async function launch(v,op){
 if(!token.value||v.Offline||v.Missing||!confirm('将通过 Windows 打开文件或目录，可能留下访问记录。继续？'))return
 const g=generation
 try{await api(op,{VideoID:v.ID})}catch{if(g===generation)alert('打开失败，请重扫目录并检查默认应用。')}
}
 async function personal(Kind=''){
  const i=detail.value,g=generation
  try{await api('personal',{Focus:i.ID,Kind,Item:{Profile:i.Profile,Rev:i.Rev}});if(g===generation){await refresh();if(detail.value===i){await view(i.ID,true);detailMsg.value='已保存'}}}catch{if(g===generation)detailMsg.value='未保存，请刷新重试'}
 }
 const aliases=ref(''),other=ref(''),detailMsg=ref('')
 async function manage(op){
  const i=detail.value,g=generation
  try{
   const r={Focus:i.ID,Item:{Rev:i.Rev},Aliases:names(aliases.value)}
   if(op==='merge'){
    const y=(await api('detail',{Focus:Number(other.value)})).Entry
    if(g!==generation||detail.value!==i||!confirm('保留 #'+i.ID+' '+i.Title+'，合并并移除 #'+y.ID+' '+y.Title+'。操作不可撤销，建议先备份。继续？'))return
    r.Other=y.ID;r.OtherRev=y.Rev
   }
   await api(op,r);if(g!==generation)return
   closeDetail();resetFilters();await view(i.ID)
  }catch{if(g===generation)detailMsg.value='请核对编号、版本、演员类型、别名、番号、封面或属性冲突。'}
 }
 const detail=ref(null),incoming=ref([]),trail=ref([])
 let detailNo=0
 function closeDetail(){forgetOriginal();forgetFrames();aliases.value=other.value=detailMsg.value="";detailNo++;detail.value=null;incoming.value=[];trail.value=[]}
 async function view(id,back=false){
  const g=generation,n=++detailNo
  try{
   const r=await api('detail',{Focus:id})
   if(g!==generation||n!==detailNo)return
   if(detail.value&&!back)trail.value.push(detail.value.ID)
   aliases.value=(r.Aliases||[]).join("、");other.value=detailMsg.value="";forgetOriginal();forgetFrames();detail.value=r.Entry;menuFor(r.Entry,n);for(const v of detail.value.Videos||[])if(v.Second>=0)frame(v,"read");incoming.value=r.Incoming||[]
   if(r.Entry.HasCover)cover(r.Entry)
   albumThumbs(detail.value)
   arm()
  }catch{if(g===generation)msg.value='详情不可用，请刷新或重新解锁。'}
 }
 async function drives(){try{await api('drives');root.value='';await refresh()}catch{msg.value='请先暂停任务再检测硬盘。'}}
 const dup=ref([]),checked=ref(false)
 async function getDup(){const g=generation;const list=await api('duplicates');if(g===generation){dup.value=list;checked.value=true}}
 async function variant(v){const Value=prompt('同一影片可设置不同版本，如 原版 / 压缩版 / 分段 1',v.Label);if(Value===null)return;await api('variant',{VideoID:v.ID,Value});v.Label=Value}
 const sources=ref([]),showSources=ref(false)
 const flowRows=ref([]),listeners=ref([]),flowMenu=ref([]),withFiles=ref(false),flowMsg=ref(''),pairState=ref({}),bridgePort=location.port
 let flowSeq=0,pairSeq=0,flowTimer,codeTimer
 function flowRights(x){
  const map={'items.read':'查重','items.create':'新增','items.update':'补全当前条目','relations.write':'建立关系','downloads.create':'申请下载','network.request':'访问公网 HTTPS','events.subscribe':'订阅新增事件'}
  return (x.permissions||[]).map(k=>map[k]||k).join('、')
 }
 function resetFlows(){
  flowSeq++;pairSeq++;clearTimeout(flowTimer);clearTimeout(codeTimer);flowRows.value=[];listeners.value=[];pairState.value={};flowMenu.value=[]
 }
 async function pairBrowser(Kind=''){
  if(!canPair.value||remote)return
  const g=generation,n=++pairSeq
  try{
   const data=await api('pairing',{Kind})
   if(n!==pairSeq||g!==generation)return
   pairState.value=data||{};clearTimeout(codeTimer)
   if(Kind==='start')codeTimer=setTimeout(()=>pairBrowser(),120000)
  }catch{if(g===generation)pluginMsg.value='暂时无法配对。'}
 }
 async function reloadFlows(Kind='',Focus=0,x={}){
  if(remote)return
  clearTimeout(flowTimer)
  const g=generation,n=++flowSeq
  try{
   const data=await api('flows',{Kind,Focus,Provider:x.id,Key:x.digest})
   if(n!==flowSeq||g!==generation||!showSources.value)return
   flowRows.value=data?.Tasks||[];listeners.value=data?.Listeners||[]
   if(flowRows.value.some(j=>j.State==='执行中'||j.State==='待执行'&&j.Due<=Date.now()/1000+5))flowTimer=setTimeout(()=>reloadFlows(),2200)
  }catch{if(g===generation)pluginMsg.value='任务不可用，请刷新或检查授权。'}
 }
 function listenFlow(x){
  const off=listeners.value.includes(x.id)
  if(off||confirm('今后新增「'+x.matchTag+'」时自动执行「'+x.name+'」并写入当前库？自动任务不会下载附件。'))reloadFlows(off?'unlisten':'listen',0,x)
 }
 async function menuFor(i,n){
  flowMenu.value=[];flowMsg.value='';withFiles.value=false
  if(remote||i.Storage)return
  try{
   const data=await api('extensionList',{})
   if(n===detailNo&&Array.isArray(data))flowMenu.value=data.filter(x=>x.enabled&&x.apiVersion===2&&(!x.matchTag||i.Tags.split(/\s+/).some(t=>t===x.matchTag||t.startsWith(x.matchTag+'/'))))
  }catch{}
 }
 async function runFlow(x,All){
  const i=detail.value,n=detailNo
  const files=x.permissions.includes('downloads.create')&&withFiles.value
  if(!confirm((All?'每日':'立即')+'运行「'+x.name+'」？'+bookName.value+'将自动写入经校验的结果。权限包括'+flowRights(x)+(files?'，将下载附件。':'，不下载附件。')))return
  try{
   await api('flows',{Kind:'run',Provider:x.id,Key:x.digest,Focus:i.ID,Item:{Rev:i.Rev},All,Replace:files})
   if(n===detailNo)flowMsg.value='已提交，请在对应库的插件页查看任务。'
  }catch{if(n===detailNo)flowMsg.value='未提交，请检查版本与插件授权。'}
 }
 const installed=ref([]),extChoice=ref(''),extBusy=ref(false),extStatus=ref(''),pluginMsg=ref(''),extChanges=ref([])
 const extensionAction=()=>intake.value?'import.inspect':'item.enrich'
 const connected=Vue.computed(()=>installed.value.filter(x=>x.enabled&&!x.problem&&x.actions.includes(extensionAction())))
 const chosenExtension=Vue.computed(()=>connected.value.find(x=>x.id===extChoice.value))
 let extSeq=0,extListSeq=0,extAbort
 function describePermissions(x){
  const names={title:'标题',tags:'标签',source:'来源网址（不含查询参数）'}
  return (x.read||[]).map(k=>names[k]||k.replace(/^field:/,'属性 · ')).join('、')||'无'
 }
 function dropPreview(){
  extSeq++;extAbort?.abort();extAbort=null;extBusy.value=false;extChanges.value=[];extStatus.value=''
 }
 function clearPlugins(){
  dropPreview();extListSeq++;installed.value=[];extChoice.value=pluginMsg.value=''
 }
 function setPlugins(list){
  installed.value=Array.isArray(list)?list:[]
  extChoice.value=connected.value[0]?.id||''
 }
 async function loadPlugins(){
  if(remote)return
  const n=++extListSeq
  try{
   const data=await api('extensionList',{})
   if(n===extListSeq)setPlugins(data)
  }catch{if(n===extListSeq){setPlugins([]);pluginMsg.value='读取列表失败，请重试。'}}
 }
 async function enablePlugin(x){
  if(!x.enabled&&!confirm('在'+bookName.value+'启用「'+x.name+'」？\n读取 '+describePermissions(x)+'。\n'+(x.apiVersion===2?'权限包括'+flowRights(x)+'。\n':'')+(x.engine==='python'?'脚本没有沙箱，可读取本机文件和联网。仅在信任作者和代码时确认。':'本地规则，不执行外部程序。')))return
  const n=++extListSeq
  dropPreview()
  try{
   const data=await api('extensionEnable',{Provider:x.id,Key:x.digest,Replace:!x.enabled})
   if(n!==extListSeq)return
   setPlugins(data);reloadFlows();pluginMsg.value=x.enabled?'已停用':'已启用，可用模拟数据测试。'
  }catch{if(n===extListSeq)pluginMsg.value='插件已变更或不可用，请重新加载。'}
 }
 async function plugins(p){
  const g=generation
  pluginMsg.value='';showSources.value=true;reloadFlows();pairBrowser()
  loadPlugins()
  if(!token.value)return
  try{const list=await api(p?'toggle':'plugins',p?{Provider:p.Name,Replace:!p.Disabled}:{})
   if(g===generation)sources.value=list||[]}
  catch{if(g===generation)pluginMsg.value='无法加载影片元数据源。'}
 }
 function extInput(item,source){
  const {ID,Rev,Title,Tags,Fields,Links}=item
  return {Item:{ID,Rev,Title,Tags,Fields,Links},Value:source||''}
 }
 function draftInput(x){
  return extInput(x,intake.value?sourceOf(x):urlDraft.value)
 }
 function runPlugin(x,Kind,data){
  return api('extensionRun',{Provider:x.id,Key:x.digest,Kind,...data},token.value,extAbort?.signal)
 }
 function extError(e){
  return ({changed:'插件内容已变化，请重新加载并启用。',not_enabled:'请先在当前库启用插件。',invalid_response:'输出不符合 v1 格式。',invalid_suggestion:'建议与当前标签、属性、关系或版本冲突。',bad_input:'输入无效或超过 64 KiB。',busy:'插件正在运行，请稍后重试。',timeout_or_cancel:'调用超时或已取消。',execution_failed:'运行失败，请检查脚本、Python 环境及输出大小。'})[e.pluginCode]||'插件调用失败，请检查会话和插件设置。'
 }
 async function tryPlugin(x){
  if(extBusy.value)return
  const n=++extSeq
  extBusy.value=true;pluginMsg.value='正在使用模拟数据测试…';extAbort=new AbortController()
  try{
   const data=await runPlugin(x,x.actions[0],extInput({Title:'[绘画] 色彩笔记',Tags:'笔记',Fields:[]},'https://example.org/demo'))
   if(n===extSeq)pluginMsg.value='测试通过 · '+[data.Title,...(data.Tags||[]),...(data.Fields||[]).map(f=>f.Name+' = '+f.Value),...(data.Links||[]).map(l=>l.Role+' · '+l.Title)].filter(Boolean).join('，').slice(0,400)
  }catch(e){if(n===extSeq)pluginMsg.value=extError(e)}
  finally{if(n===extSeq){extBusy.value=false;extAbort=null}}
 }
 async function previewPlugin(){
  const x=chosenExtension.value,items=intake.value?selectedIntake.value:[draft.value]
  if(!x||extBusy.value)return
  dropPreview()
  if(items.length>50){extStatus.value='一次最多处理 50 条，请减少勾选数量。';return}
  const n=extSeq,action=extensionAction()
  extAbort=new AbortController();extBusy.value=true
  let skipped=0,errors=0,last=''
  const changes=[]
  try{
   for(const item of items){
    if(n!==extSeq)return
    const input=draftInput(item),stamp=JSON.stringify(input)
    try{
     const data=await runPlugin(x,action,input)
     if(n!==extSeq)return
     if(stamp!==JSON.stringify(draftInput(item))){skipped++;continue}
     skipped+=data.Skipped||0
     if(data.Title||data.Tags?.length||data.Fields?.length||data.Links?.length)changes.push({data,item,stamp,take:true})
    }catch(e){if(n!==extSeq)return;errors++;last=extError(e);if(e.status===403||e.pluginCode!=='invalid_suggestion')break}
   }
   if(n!==extSeq)return
   extChanges.value=changes
   extStatus.value=(changes.length?'请核对建议，应用后仍需保存。':'没有可应用的建议。')+(skipped?' 已跳过 '+skipped+' 项。':'')+(errors?' 失败 '+errors+' 条。'+last:'')
  }finally{if(n===extSeq){extBusy.value=false;extAbort=null}}
 }
 function acceptPreview(){
  let done=0,stale=0
  for(const {data,item,stamp,take} of extChanges.value){
   if(!take)continue
   if((intake.value?item.done||!item.selected||!intakeRows.value.includes(item):draft.value!==item)||JSON.stringify(draftInput(item))!==stamp){stale++;continue}
   if(data.Title&&!item.Title)item.Title=data.Title
   item.Tags=[item.Tags,...(data.Tags||[])].filter(Boolean).join(' ')
   item.Fields.push(...(data.Fields||[]))
   if(data.Links?.length)item.Links.push(...data.Links)
   done++
  }
  dropPreview()
  extStatus.value='已更新 '+done+' 条草稿。'+(stale?' 有 '+stale+' 条已变化，请重新预览。':'')
 }

function pref(k,defaultValue){try{return JSON.parse(localStorage.getItem(k))??defaultValue}catch{return defaultValue}}
function remember(k,v){try{localStorage.setItem(k,JSON.stringify(v))}catch{}}
const dark=ref(pref('dark',matchMedia('(prefers-color-scheme: dark)').matches))
function palette(toggle){if(toggle){dark.value=!dark.value;remember('dark',dark.value)}document.documentElement.classList.toggle('dark',dark.value)}
palette(false)
const grid=ref(false),cols=['编号','标题','标签','评分','文件数','总大小'],widths=ref(pref('cols',[92,300,180,88,92,120])),sort=ref(pref('sort',0)),asc=ref(pref('asc',false))
function order(k){asc.value=k===sort.value?!asc.value:true;sort.value=k;remember('sort',k);remember('asc',asc.value);filter(tag.value)}
function resizeCol(e,k){const x=e.clientX,w=widths.value[k],el=e.currentTarget;el.setPointerCapture(e.pointerId);el.onpointermove=m=>widths.value[k]=Math.max(72,Math.min(960,w+m.clientX-x));el.onlostpointercapture=()=>{el.onpointermove=null;remember('cols',widths.value)}}
const faces=ref(false)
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
const rules=ref({})
async function rule(name,remove=false){
 if(remove){if(!confirm('移除收藏夹 '+name+'？不会删除收藏。'))return;await api('removeRule',{Key:name});await refresh();return}
 if(name){tiles.value=bin.value=false;const r=JSON.parse(rules.value[name]);q.value=r.Query;pending.value=filterForm({...r.Criteria,Tag:r.Tag,Actor:r.Actor});wall.value=!!token.value&&r.Wall;faces.value=grid.value=false;sort.value=r.Sort;asc.value=r.Asc;applyFilters();return}
 const Key=prompt('为当前已应用的筛选条件命名')?.trim()
 if(!Key||(Object.hasOwn(rules.value,Key)&&!confirm('覆盖同名条件？')))return
 await api('saveRule',{Key,Query:q.value,Tag:tag.value,Actor:actor.value,Criteria:criteria.value,Wall:wall.value,Sort:sort.value,Asc:asc.value});await refresh()
}
const bin=ref(false),undo=ref(null),before=ref(null)
function toggleBin(){tiles.value=advanced.value=false;bin.value=!bin.value;faces.value=wall.value=grid.value=bulk.value=false;resetFilters()}
async function recycle(i){
 const g=generation,Op=bin.value?'recover':'discard'
 try{await api(Op,{Item:{ID:i.ID,Rev:i.Rev}})
 if(g!==generation)return
 undo.value={op:bin.value?'discard':'recover',item:{ID:i.ID,Rev:i.Rev+1}};await refresh()
 }catch{if(g===generation)msg.value='无法移动，请检查是否仍被其他收藏引用或已发生修改。'}
}
async function revert(){
 const x=undo.value,g=generation
 if(!x)return
 try{await api(x.op,{Item:x.item});if(g===generation){undo.value=null;await refresh()}}
 catch{if(g===generation)msg.value='条目已改变，无法撤销。'}
}
const remote=location.protocol==='https:';document.documentElement.classList.toggle('remote',remote)
let taps=0,lastTap=0,searchTimer
function tapLogo(){const now=Date.now();taps=now-lastTap>650?1:taps+1;lastTap=now;if(taps===3){taps=0;menu.value=false;bookShortcut()}}
function delayed(){clearTimeout(searchTimer);searchTimer=setTimeout(()=>filter(tag.value),250)}

 const stats=ref(null)
 async function statsView(){if(stats.value){stats.value=null;return};const g=generation,o=await api('stats');if(g===generation)stats.value=o}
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
 @@backup.js@@
 const allMode=ref(false)
 async function matches(videos){
  return api('matches',{Query:q.value,Criteria:criteria.value,Wall:videos||wall.value,Actor:actor.value,Tag:tag.value})
 }
 const patch=ref({})
 async function batch(){
  const Selected=allMode.value?await matches(false):chosen().map(({ID,Rev})=>({ID,Rev}))
  if(!Selected.length||!confirm('更新 '+Selected.length+' 个条目？'+(patch.value.Replace?'将覆盖同名文本属性。':'')))return
  const g=generation
  try{await api('batch',{All:allMode.value,Selected:allMode.value?[]:Selected,...patch.value});if(g===generation){picked.value=[];patch.value={};await refresh();queue.value='已更新 '+Selected.length+' 条'}}
  catch{if(g===generation)queue.value='没有写入。请检查条件、属性类型或刷新版本。'}
 }
 const picked=ref([]),bulk=ref(false),queue=ref(''),cancelled=ref(false),failed=ref([]),source=ref('')
 function selectPage(){picked.value=rows.value.map(i=>i.ID)}
 function chosen(){return rows.value.filter(i=>picked.value.includes(i.ID))}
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
    item.Cast=names(m.actors.join('、')).filter(n=>!i.Links.some(l=>l.Role==='演员'&&l.Title===n))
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
const picturePreview=ref(''),preset=ref('通用'),urlDraft=ref(''),picture=ref(''),imageName=ref(''),fileError=ref(''),busyImage=ref(false)
const targetQuery=ref(''),targetList=ref([]),role=ref(''),original=ref(''),tiles=ref(false),saving=ref(false)
const hints=Vue.computed(()=>enabledTypes.value.includes(preset.value)?blueprints[preset.value][1].split(' ').filter(n=>!draft.value.Fields?.some(f=>f.Name===n)):[])
const parsed=Vue.computed(()=>identify(urlDraft.value))
const asText=Vue.computed(()=>draft.value.Display?.Layout==='正文'||['写作','笔记'].includes(preset.value))
let autoTag='',autoTitle='',autoType=true,targetTimer,matchNo=0,photoNo=0,originalNo=0
// File objects and preview URLs are transient. Only metadata is returned in lists.
const files=ref([]),fileDirty=ref(false),fileWarning=ref(''),localPath=ref(''),pathMode=ref(false)
const previews=ref({}),player=ref(null),assetMessage=ref(''),assetLoading=ref(false)
const picturesOf=i=>(i?.Assets||[]).filter(a=>a.Mime.startsWith('image/'))
const storedBytes=i=>(i.Assets||[]).reduce((sum,a)=>sum+a.Bytes,0)
let playerNo=0,albumNo=0
function clearFiles(){
 for(const a of files.value)if(a.preview)URL.revokeObjectURL(a.preview)
 files.value=[];fileDirty.value=pathMode.value=false;localPath.value=fileWarning.value=''
}
function appendFiles(input){
 if(saving.value)return
 fileWarning.value=''
 let bytes=files.value.reduce((n,a)=>n+(a.file?.size||0),0),skip=[]
 for(const file of Array.from(input)){
  const image=/\.(png|jpe?g|gif)$/i.test(file.name)
  const legal=image||/\.(mp4|m4v|mov|mkv|webm|avi|mp3|m4a|ogg|wav|flac|aac|opus|epub|pdf|mobi|azw3|txt|md)$/i.test(file.name)
  if(!legal||!file.size||file.size>(image?12:32)*1048576||bytes+file.size>48*1048576||files.value.length>=100){
   skip.push(file.name);continue
  }
  files.value.push({Name:file.name,Bytes:file.size,file,preview:image?URL.createObjectURL(file):''})
  bytes+=file.size
  if(!draft.value.Title)draft.value.Title=file.name.replace(/\.[^.]+$/,'')
  if(image&&preset.value==='通用'&&!draft.value.Display)switchType('图片',true)
  fileDirty.value=true
 }
 if(skip.length)fileWarning.value='以下文件未添加，请检查格式、大小、数量或改用路径引用。'+skip.join('、')
}
function referenceFile(){
 const Path=localPath.value.trim().replace(/^"(.*)"$/,'$1')
 const Name=Path.split(/[\\/]/).pop()
 if(!/^[a-z]:[\\/]/i.test(Path)||!Name||files.value.length>=100){fileWarning.value='请使用带盘符的完整文件路径，最多 100 个附件。';return}
 if(files.value.some(a=>a.Path===Path)){fileWarning.value='已引用该路径。';return}
 files.value.push({Name,Path})
 if(!draft.value.Title)draft.value.Title=Name.replace(/\.[^.]+$/,'')
 fileDirty.value=true;localPath.value=fileWarning.value='';pathMode.value=false
}
function moveFile(index,step){
 if(saving.value)return
 const [file]=files.value.splice(index,1)
 if(step)files.value.splice(index+step,0,file)
 else if(file.preview)URL.revokeObjectURL(file.preview)
 fileDirty.value=true
}
async function encodeFiles(d){
 if(!fileDirty.value)return undefined
 const result=[]
 for(const a of files.value){
  if(d!==draft.value)throw Error('closed')
  if(a.ID)result.push({ID:a.ID})
  else if(a.Path)result.push({Path:a.Path})
  else{
   const Data=await new Promise((resolve,reject)=>{
    const r=new FileReader()
    r.onload=()=>resolve(r.result.split(',')[1])
    r.onerror=r.onabort=reject
    r.readAsDataURL(a.file)
   })
   result.push({Name:a.Name,Data})
  }
 }
 return result
}
async function assetBlob(i,a,Kind){
 const r=await fetch('/api',{method:'POST',headers:{'Content-Type':'application/json','X-Session':token.value},
  body:JSON.stringify({Op:'asset',Focus:i.ID,Cursor:a.ID,Kind})})
 if(!r.ok)throw Error('unavailable')
 return r.blob()
}
function stopPlayer(){
 ++playerNo
 if(player.value)URL.revokeObjectURL(player.value.url)
 player.value=null;assetMessage.value='';assetLoading.value=false
}
function clearAlbum(){
 stopPlayer();++albumNo
 for(const url of Object.values(previews.value))URL.revokeObjectURL(url)
 previews.value={}
}
async function albumThumbs(i){
 const n=albumNo
 for(const a of picturesOf(i)){
  if(n!==albumNo)return
  try{
   const blob=await assetBlob(i,a,'thumb')
   if(n===albumNo)previews.value[a.ID]=URL.createObjectURL(blob)
  }catch{if(n===albumNo)assetMessage.value='部分缩略图不可用。'}
 }
}
async function playAsset(a){
 stopPlayer()
 const n=playerNo,i=detail.value
 if(a.Path){
  try{await navigator.clipboard.writeText(a.Path);if(n===playerNo)assetMessage.value='路径已复制。'}
  catch{if(n===playerNo)assetMessage.value='请选中路径手动复制。'}
  return
 }
 assetLoading.value=true
 try{
  const blob=await assetBlob(i,a,'full')
  if(n!==playerNo||i!==detail.value)return
  const kind=a.Mime.split('/')[0]
  player.value={...a,kind,url:URL.createObjectURL(blob)}
  arm()
  Vue.nextTick(()=>document.querySelector('.assetPlayer')?.scrollIntoView({block:'nearest'}))
 }catch{if(n===playerNo)assetMessage.value='读取失败，请检查条目或重新解锁。'}
 finally{if(n===playerNo)assetLoading.value=false}
}
function stepAsset(delta){
 const images=picturesOf(detail.value)
 const index=images.findIndex(a=>a.ID===player.value.ID)
 playAsset(images[(index+delta+images.length)%images.length])
}
async function albumCover(i){
 const a=picturesOf(i)[0],g=generation,n=seq
 if(!a)return
 try{
  const b=await assetBlob(i,a,'thumb')
  if(g!==generation||n!==seq)return
  const key=keyOf(i)
  if(covers.value[key])URL.revokeObjectURL(covers.value[key])
  covers.value[key]=URL.createObjectURL(b)
 }catch{}
}

function clearPreview(){
 if(picturePreview.value)URL.revokeObjectURL(picturePreview.value)
 picturePreview.value=''
}
const designs=ref([]),design=ref(null),designError=ref(''),designBusy=ref(false),customID=ref(0)
@@choices.js@@
const intake=ref(false),intakeTab=ref('网页与路径'),intakeRows=ref([]),intakeMsg=ref(''),intakePage=ref(0)
const pasted=ref(''),folderPath=ref(''),importing=ref(false),stopIntake=ref(false)
const visibleIntake=Vue.computed(()=>intakeRows.value.slice(intakePage.value*30,intakePage.value*30+30))
const selectedIntake=Vue.computed(()=>intakeRows.value.filter(x=>x.selected&&!x.done))
const pickIntake=b=>{for(const x of intakeRows.value)if(!x.done)x.selected=b}
let intakeNo=0
function clearIntake(){
 dropPreview()
 intakeNo++;intakeRows.value=[];intakePage.value=0;intakeMsg.value=pasted.value=folderPath.value=''
 stopIntake.value=importing.value=false
}
function closeIntake(){clearPlugins();clearIntake();intake.value=false}
function openIntake(){showSources.value=false;menu.value=false;clearIntake();intakeTab.value='网页与路径';intake.value=true;loadPlugins()}
function mapSource(source,file,bytes){
 const link=(!file&&identify(source))||null
 const fields=[]
 const add=(Name,v,Kind='文本',fixed=false)=>{if(v!==undefined&&v!==null&&v!=='')fields.push({Name,Value:String(v),Kind,fixed})}
 const row={source,Fields:fields,selected:true,status:'',done:false,file}
 if(link){
  row.Title=link.id?link.platform+' · '+link.id:link.href
  row.Tags=blueprints[link.kind][0]||'网页';row.mode='链接'
  add('来源链接',link.href,'文本',true);add('平台',link.platform);add('来源编号',link.id)
 }else{
  const name=file?.name||source.split(/[\\/]/).pop()
  if(!name||!file&&!/^[a-z]:[\\/]/i.test(source))return
  const ext=name.includes('.')?name.split('.').pop().toLowerCase():''
  const image=/^(png|jpe?g|gif)$/.test(ext)
  const video=/^(mp4|m4v|mov|mkv|webm|avi)$/.test(ext)
  const music=/^(mp3|m4a|ogg|wav|flac|aac|opus)$/.test(ext)
  const book=/^(epub|pdf|mobi|azw3)$/.test(ext)
  const note=/^(txt|md)$/.test(ext)
  if(file&&(!(image||video||music||book||note)||!file.size||file.size>(image?12:32)*1048576))return
  row.Title=name.replace(/\.[^.]+$/,'')||name
  row.Tags=image||/^(webp|avif|bmp|tiff?)$/.test(ext)?'图片':video||/^(ts|wmv|flv|mpeg|mpg)$/.test(ext)?'视频/本地':music?'音乐':book?'书籍':note?'笔记':'资料/文档'
  row.mode=file?'附件':'路径引用'
  add('文件名',name);add('扩展名',ext);add('原始字节数',file?.size??bytes,'数字')
  if(!file)row.Path=source
 }
 return row
}
function queueIntake(list){
 let skipped=0
 for(const x of list){
  if(!x||intakeRows.value.length>=5000){skipped++;continue}
  intakeRows.value.push(x)
 }
 intakeMsg.value=skipped?'已跳过 '+skipped+' 条，请检查地址、文件格式、大小或预览数量。':''
}
function readFiles(list){if(!importing.value)queueIntake(Array.from(list).map(f=>mapSource(f.name,f)))}
function readLines(){
 const lines=pasted.value.split(/\r?\n/).map(x=>x.trim().replace(/^"(.*)"$/,'$1')).filter(Boolean)
 queueIntake(lines.map(x=>mapSource(x)));if(!intakeMsg.value)pasted.value=''
}
async function readFolder(){
 if(importing.value)return
 const n=++intakeNo;importing.value=true;stopIntake.value=false;intakeMsg.value='正在读取文件目录…'
 try{
  const data=await api('previewFolder',{Root:folderPath.value})
  if(n!==intakeNo)return
  if(stopIntake.value){intakeMsg.value='已放弃本次预览。';return}
  queueIntake(data.Files.map(f=>mapSource(f.Path,null,f.Bytes)))
  intakeMsg.value+=' 找到 '+data.Files.length+' 个文件，跳过 '+data.Skipped+' 项。'+(data.Truncated?'超过 5000 个文件，请按子目录分批。':'')
 }catch{if(n===intakeNo)intakeMsg.value='无法读取文件夹，请检查路径和权限。'}
 finally{if(n===intakeNo)importing.value=false}
}
async function runIntake(){
 if(importing.value||extBusy.value)return
 dropPreview()
 const work=selectedIntake.value,n=++intakeNo
 let saved=0,skipped=0,errors=0
 importing.value=true;stopIntake.value=false
 try{
  for(const x of work){
   if(n!==intakeNo||stopIntake.value)break
   intakeMsg.value='正在导入 '+(saved+skipped+errors+1)+' / '+work.length
   try{
    if(!x.Title||!x.Tags||x.Fields.some(f=>!f.Name))throw Error()
    let Files
    if(x.Path)Files=[{Path:x.Path}]
    if(x.file){
     const Data=await new Promise((resolve,reject)=>{
      const reader=new FileReader()
      reader.onload=()=>resolve(reader.result.split(',')[1]);reader.onerror=reader.onabort=reject;reader.readAsDataURL(x.file)
     })
     Files=[{Name:x.file.name,Data}]
    }
    if(n!==intakeNo||stopIntake.value)break
    const res=await api('importOne',{Item:{Title:x.Title,Tags:x.Tags,Fields:x.Fields},Files})
    if(n!==intakeNo)return
    if(res.Duplicate){x.status='已跳过重复项';skipped++}else{x.status='已导入';saved++}
    x.selected=false;x.done=true;x.file=null
   }catch(e){
    if(n!==intakeNo)return
    if(e.status===403){lock();return}
    x.status='失败，请检查属性与文件';errors++
   }
  }
  if(n!==intakeNo)return
  intakeMsg.value=(stopIntake.value?'已停止 · ':'')+'新增 '+saved+' 条 · 重复 '+skipped+' 条 · 失败 '+errors+' 条'
  if(saved){undo.value=null;resetFilters()}
 }finally{if(n===intakeNo)importing.value=false}
}
const customColumns=Vue.computed(()=>[...new Set(rows.value.flatMap(i=>i.View?.Columns||[]))])
const viewLabels={Card:'卡片',Detail:'详情',Columns:'表格'},viewKey=ref('Card')
const viewDraft=ref({Card:[],Detail:[],Columns:[]})
const viewOptions=Vue.computed(()=>fieldRules(ownerPath.value).filter(x=>x.Name!=='观看记录'))
function loadView(){
 const profiles=schemaData.value.Views||{}
 const source=Object.keys(profiles).filter(p=>hasPath(ownerPath.value,p)).sort((a,b)=>b.length-a.length)[0]
 const src=profiles[source]||{}
 viewDraft.value=Object.fromEntries(Object.keys(viewLabels).map(k=>[k,[...(src[k]||[])].filter(n=>viewOptions.value.some(x=>x.Name===n))]))
}
function shiftView(j,d){
 const a=viewDraft.value[viewKey.value];a.splice(j+d,0,a.splice(j,1)[0])
}
async function storeView(clear){
 if(ruleBusy.value)return
 const n=++ruleNo,Tag=ownerPath.value,View=clear?null:JSON.parse(JSON.stringify(viewDraft.value))
 ruleBusy.value=true
 try{
  await api('saveView',{Tag,View})
  if(n!==ruleNo)return
  const prefs=schemaData.value.Views??={}
  if(clear)delete prefs[Tag];else prefs[Tag]=View
  loadView();ruleMessage.value='视图已更新';refresh()
 }catch{if(n===ruleNo)ruleMessage.value='请检查字段归属，每组最多 20 个字段。'}
 finally{if(n===ruleNo)ruleBusy.value=false}
}
const conversion=ref(null)
function convertField(){
 const c=conversion.value
 return reshape({...c,Choices:c.Type==='枚举'?c.Choices:''})
}
const destination=ref('')
function movePath(){
 return reshape({Kind:schemaData.value.Paths.includes(destination.value)?'merge':'move',From:ownerPath.value,To:destination.value})
}
async function reshape(Change){
 if(ruleBusy.value)return
 const n=++ruleNo
 ruleBusy.value=true
 try{
  const r=await api('refactor',{Change})
  if(n!==ruleNo)return
  const action=Change.Kind==='merge'?'合并':Change.Kind==='move'?'移动':'更新属性'
  if(!confirm(action+'「'+Change.From+'」 → 「'+Change.To+'」\n涉及 '+r.Tags+' 个标签、'+r.Items+' 个条目、'+r.Values+' 个值、'+r.Templates+' 个模板、'+r.Filters+' 条筛选。确认执行？'))return
  await api('refactor',{Change:{...Change,Apply:true}})
  if(n!==ruleNo)return
  const next=await api('catalog',{})
  if(n!==ruleNo)return
  schemaData.value=next;schemaQuery.value='';undo.value=null
  choosePath(Change.Kind==='property'?ownerPath.value:Change.To)
  ruleMessage.value='已更新，涉及 '+r.Items+' 个条目。'
  resetFilters()
 }catch{if(n===ruleNo)ruleMessage.value='无法完成。请检查内置定义、目标冲突、继承值是否失去归属，或现有值能否转换。'}
 finally{if(n===ruleNo)ruleBusy.value=false}
}
const schemaQuery=ref('')
const knownOwner=Vue.computed(()=>schemaData.value.Paths.includes(ownerPath.value))
const protectedTag=Vue.computed(()=>['文件','文件/视频','个人记录'].includes(ownerPath.value))
const sharedRule=Vue.computed(()=>ruleTab.value==='关系'?schemaData.value.Relations.some(x=>x.Role===config.value.Role):schemaData.value.Props.some(x=>x.Name===config.value.Name))
const filteredPaths=Vue.computed(()=>{
 const {Paths,Props,Relations}=schemaData.value
 const query=schemaQuery.value.toLowerCase()
 if(!query)return Paths
 const matches=x=>[x.Name,x.Caption,x.Section,x.Role,x.Inverse,x.TargetTag].some(s=>s?.toLowerCase().includes(query))
 const hit=new Set(),roles=new Set()
 for(const x of Props)if(matches(x)){if(x.Path)hit.add(x.Path);else roles.add(x.Role)}
 for(const x of Relations)if(matches(x)||roles.has(x.Role))hit.add(x.Path)
 return Paths.filter(p=>p.toLowerCase().includes(query)||hit.has(p))
})
function choosePath(path){ownerPath.value=path;resetRule()}
function makeChild(){
 choosePath(ownerPath.value+'/')
 Vue.nextTick(()=>document.querySelector('.tagRail input[list]')?.focus())
}
function newDefinition(){
 resetRule()
 Vue.nextTick(()=>document.querySelector('.ruleEdit input')?.focus())
}
function openRoleFields(){
 ownerRole.value=config.value.Role;ruleTab.value='关系属性';resetRule()
}
let ruleNo=0
function hasPath(raw,p){return !!p&&(raw||'').split(/[\s,，]+/).some(t=>t===p||t.startsWith(p+'/'))}
function schemaRoles(tags){
 const seen=new Set()
 return schemaData.value.Relations.filter(x=>hasPath(tags,x.Path)&&!seen.has(x.Role)&&seen.add(x.Role))
}
const shownRules=Vue.computed(()=>ruleTab.value==='关系'?schemaData.value.Relations.filter(x=>hasPath(ownerPath.value,x.Path)):
 schemaData.value.Props.filter(x=>ruleTab.value==='关系属性'?ownerRole.value&&x.Role===ownerRole.value:hasPath(ownerPath.value,x.Path)))
function resetRule(){
 viewKey.value='Card';loadView()
 conversion.value=null
 destination.value=''
 config.value=blankRule();ruleMessage.value=''
 if(!schemaRoles(ownerPath.value).some(x=>x.Role===ownerRole.value))ownerRole.value=schemaRoles(ownerPath.value)[0]?.Role||''
}
function editRule(x){
 conversion.value=x.Name?{Kind:'property',From:x.Name,To:x.Name,Type:x.Kind,Choices:x.Choices||''}:null
 config.value={...blankRule(),...x};ruleMessage.value=''}
function reuseRule(){
 const c=config.value
 const x=ruleTab.value==='关系'?schemaData.value.Relations.find(x=>x.Role===c.Role):schemaData.value.Props.find(x=>x.Name===c.Name)
 if(x)editRule(x);else if(c.Managed||c.Path!==undefined)config.value={...blankRule(),Name:c.Name,Role:c.Role}
}
function closeManager(){
 manager.value=false;ruleNo++;schemaQuery.value='';schemaData.value=emptyCatalog();ownerPath.value=ownerRole.value='';ruleBusy.value=false;resetRule()
}
async function readCatalog(d){
 const n=++ruleNo
 try{
  const res=await api('catalog',{})
  if(n===ruleNo&&res?.Paths&&Array.isArray(res.Props)&&Array.isArray(res.Relations)){
   schemaData.value=res
   if(!d){ownerPath.value=(res.Paths.includes(tag.value)?tag.value:res.Paths.find(p=>p==='作品/电影'))||res.Paths[0]||'';resetRule()}
  }
 }catch{if(n===ruleNo)ruleMessage.value='读取失败，请重新解锁。'}
}
function openManager(){
 menu.value=false;ruleTab.value='属性';manager.value=true;readCatalog()
}
async function changeRule(op,old){
 if(ruleBusy.value)return
 const r=old||(op==='dropTag'||op==='defineTag'?{Path:ownerPath.value}:{...config.value,Path:ownerPath.value})
 if(!old&&op==='defineProperty'){
  r.Role=ruleTab.value==='关系属性'?ownerRole.value:''
  if(ruleTab.value==='关系属性'&&!r.Role){ruleMessage.value='请先建立关系。';return}
  if(r.Role)r.Path=''
 }
 if(!r.Path&&!r.Role){ruleMessage.value='请填写标签路径。';return}
 const n=++ruleNo
 ruleBusy.value=true
 try{
  if(op.startsWith('drop')){
   const x=await api('previewDrop',{Kind:op,Rule:r})
   if(n!==ruleNo)return
   const summary='将更新 '+x.Items+' 个条目，删除 '+x.Values+' 个属性值、'+x.Links+' 条关系和 '+x.EdgeValues+' 个关系属性值。'
   if(!confirm('确认删除「'+(old?.Name||old?.Role||r.Path)+'」？\n'+summary+'\n包括回收站中的数据。此操作无法撤销。'))return
  }
  const data=await api(op,{Rule:r})
  if(n!==ruleNo)return
  schemaData.value=data
  if(op==='dropTag')ownerPath.value=data.Paths[0]||''
  if(op==='defineTag'){ownerPath.value=r.Path;schemaQuery.value=''}
  resetRule();ruleMessage.value=op.startsWith('drop')?'已删除':'已保存'
  undo.value=null
  if(op==='dropTag')resetFilters();else refresh()
 }catch{if(n===ruleNo)ruleMessage.value='未保存。请检查共享定义、默认值、子标签和关系约束。'}
 finally{if(n===ruleNo)ruleBusy.value=false}
}
function fieldRules(tags,role=''){
 const out=new Map()
 for(const x of schemaData.value.Props){
  if(role?x.Role!==role:!hasPath(tags,x.Path))continue
  let prev=out.get(x.Name)
  if(!prev||x.Required&&!prev.Required||x.Required===prev.Required&&x.Path.length>prev.Path.length)out.set(x.Name,x)
 }
 return Array.from(out.values()).sort((a,b)=>a.Position-b.Position)
}
function definition(a,role=''){return fieldRules(draft.value.Tags,role).find(x=>x.Name===a.Name)}
function availableFields(l){
 const list=l?.Fields||draft.value.Fields||[]
 return fieldRules(draft.value.Tags,l?.Role||'').filter(x=>!x.ReadOnly&&x.Name!=='来源链接'&&(x.Mode!=='单值'||!list.some(f=>f.Name===x.Name)))
}
function addDefined(x,l){
 const dest=l?(l.Fields??=[]):draft.value.Fields
 dest.push({Name:x.Name,Kind:x.Kind,Value:x.Initial||(x.Kind==='布尔'?'否':'')})
}
function describeEdge(l){return (l.Fields||[]).map(f=>f.Name+' · '+f.Value).join('　')}
function tagLoss(d){
 if(!before.value)return []
 const prev=before.value.Tags
 const props=fieldRules(d.Tags),rels=schemaRoles(d.Tags)
 return [...fieldRules(prev).filter(x=>!props.some(y=>x.Name===y.Name)&&(before.value.Fields.some(f=>f.Name===x.Name)||x.Name==='观看记录'&&before.value.Profile?.History?.length)).map(x=>x.Name),
 ...schemaRoles(prev).filter(x=>!rels.some(y=>x.Role===y.Role)&&before.value.Links.some(f=>f.Role===x.Role)).map(x=>x.Role)]
}

function resetEditor(){
 choiceNo++;studio.value=false;firstSetup.value=false;tplSearch.value=''
 clearPlugins()
 closeIntake()
 closeManager()
 clearFiles()
 design.value=null;designs.value=[];designBusy.value=false;designError.value='';customID.value=0
 clearPreview()
 autoTag=autoTitle='';autoType=true;preset.value='通用'
 urlDraft.value=picture.value=imageName.value=fileError.value=role.value=targetQuery.value=''
 targetList.value=[];clearTimeout(targetTimer);matchNo++;photoNo++
 busyImage.value=saving.value=false
}
function switchType(k,automatic=false){
 if(k!=='通用'&&!enabledTypes.value.includes(k))k='通用'
 const i=draft.value
 if(!automatic)autoType=false
 if(i.Display){
  if(role.value===i.Display.Roles?.[0])role.value=''
  i.Fields=i.Fields.filter(f=>!f.optional||f.Value!=='')
  delete i.Display;customID.value=0
 }
 const tags=i.Tags.split(/[\s,，]+/).filter(t=>t&&!autoTag.split(' ').includes(t))
 preset.value=k
 const t=blueprints[k][0]
 autoTag=t&&!tags.includes(t)?t:''
 i.Tags=[...tags,autoTag].filter(Boolean).join(' ')
}
function startType(k){
 begin(null,k)
 if(k==='网页')Vue.nextTick(()=>document.querySelector('.sourceBox input')?.focus())
}
function sourceChanged(){
 const x=parsed.value,i=draft.value
 if(!x){
  if(i.Title===autoTitle)i.Title=''
  if(autoType&&autoTag)switchType('通用',true)
  return
 }
 if(autoType){
  switchType(x.kind,true)
  if(!i.Tags.trim()){autoTag='网页';i.Tags=autoTag}
 }
 if(!i.Title||i.Title===autoTitle){
  autoTitle=x.platform+' · '+(x.id||x.kind)
  i.Title=autoTitle
 }
}
function setSource(item){
 const u=parsed.value
 if(urlDraft.value&&!u)throw Error('invalid URL')
 const prev=identify(sourceOf(item))
 if(prev?.href===u?.href)return
 const update=(name,value,old)=>{
  const f=item.Fields.find(a=>a.Name===name)
  if(f&&name!=='来源链接'&&f.Value!==old)return
  if(!value)item.Fields=item.Fields.filter(a=>a.Name!==name)
  else if(f)f.Value=value
  else item.Fields.push({Name:name,Value:value,Kind:'文本'})
 }
 update('来源链接',u?.href)
 update('平台',u?.platform,prev?.platform)
 update('来源编号',u?.id,prev?.id)
}
function suggestField(Name){
 if(!draft.value.Fields.some(a=>a.Name===Name))draft.value.Fields.push({Name,Value:'',Kind:Name.endsWith('日期')?'日期':'文本'})
}
function loadFile(file){
 clearPreview()
 const d=draft.value,n=++photoNo
 picture.value=imageName.value=fileError.value='';busyImage.value=false
 if(!file)return
 if(!['image/jpeg','image/png','image/gif'].includes(file.type)||file.size>12*1024*1024){fileError.value='请选用 12 MiB 以内的 JPEG、PNG 或 GIF。';return}
 busyImage.value=true
 const reader=new FileReader()
 reader.onload=()=>{
  if(n!==photoNo||draft.value!==d)return
  busyImage.value=false
  picture.value=reader.result;picturePreview.value=URL.createObjectURL(file);imageName.value=file.name
  if(preset.value==='通用'&&!d.Display)switchType('图片',true)
  if(!d.Title)d.Title=file.name.replace(/\.[^.]+$/,'')
 }
 reader.onerror=()=>{if(n===photoNo){busyImage.value=false;fileError.value='图片读取失败。'}}
 reader.readAsDataURL(file)
}
function findLinks(){
 const n=++matchNo,d=draft.value,Query=targetQuery.value.trim()
 clearTimeout(targetTimer);targetList.value=[]
 if(!Query)return
 targetTimer=setTimeout(async()=>{
  try{
   const list=await api('targets',{Query,Focus:d.ID||0})
   if(n===matchNo&&d===draft.value)targetList.value=list
  }catch{if(n===matchNo)msg.value='无法搜索同库条目。'}
 },180)
}
function linkTo(c){
 let Role=role.value.trim()||({'画师':'画师','作者':'作者','演员':'演员','创作者':'创作者'})[category(c)]||'关联'
 const links=draft.value.Links
 if(schemaRoles(draft.value.Tags).some(x=>x.Role===Role&&x.Multiple)||!links.some(l=>l.Target===c.ID&&l.Role===Role))links.push({Role,Target:c.ID,Title:c.Title})
 targetQuery.value='';findLinks()
}
function forgetOriginal(){
 clearAlbum()
 originalNo++
 if(original.value)URL.revokeObjectURL(original.value)
 original.value=''
}
async function showOriginal(){
 if(original.value){forgetOriginal();return}
 const i=detail.value,n=++originalNo
 try{
  const r=await fetch('/api',{method:'POST',headers:{'Content-Type':'application/json','X-Session':token.value},body:JSON.stringify({Op:'picture',Focus:i.ID})})
  if(!r.ok)throw Error()
  const file=await r.blob()
  if(n===originalNo&&i===detail.value){original.value=URL.createObjectURL(file);arm()}
 }catch{if(n===originalNo)detailMsg.value='无法打开原图。'}
}
function openItem(i){view(i.ID,false)}
function chooseGallery(){mode('tiles')}

 function selectActor(id){tiles.value=bin.value=false;actor.value=id;q.value='';filter('')}
 const tag=ref(''),paths=ref([]),total=ref(0),offset=ref(0)
 function filter(p){clearTimeout(searchTimer);if(p!=='人物/演员')faces.value=false;picked.value=[];failed.value=[];queue.value="";pending.value.Tag=tag.value=p;pending.value.Actor=actor.value;offset.value=0;refresh()}
 function begin(i,selected=''){startDraft();showSources.value=false;resetEditor();menu.value=false;before.value=i?JSON.parse(JSON.stringify(i)):null;window.scrollTo({top:0,behavior:"instant"});coverMessage.value=provider.value=feedback.value=cast.value='';draft.value=i?JSON.parse(JSON.stringify(i)):{Title:'',Tags:tag.value,Note:'',Fields:[],Links:[]};edit.value=true;msg.value='';const same=homeState.value;enabledTypes.value=same?[...same.Enabled]:[];designs.value=same?[...same.Custom]:[];const kind=category(draft.value);preset.value=!i||!enabledTypes.value.includes(kind)?'通用':kind;autoType=!i&&kind==='通用';urlDraft.value=sourceOf(draft.value);files.value=[...(draft.value.Assets||[])];loadDesigns(draft.value,selected);readCatalog(draft.value);loadPlugins()}
 function clear(){finishDraft();resetEditor();cast.value=provider.value=feedback.value=coverMessage.value="";edit.value=false;draft.value={};msg.value=''}
 let generation=0,timer,seq=0
 async function api(Op,data={},t=token.value,signal){
 const r=await fetch('/api',{method:'POST',headers:{'Content-Type':'application/json','X-Session':t,'X-Avatar':Op==='avatar'?'1':'0','X-Files':data.Files?.some(f=>f.Data)?'1':'0','X-Picture':data.Image&&Op!=='avatar'?'1':'0'},body:JSON.stringify({Op,...data}),signal,keepalive:Op==='lock'})
 if(!r.ok){let pluginCode='';if(Op==='extensionRun'&&r.status===409)pluginCode=(await r.json()).code;throw Object.assign(Error(),{permanent:r.status===424||r.status===403,status:r.status,pluginCode})}
 return r.status===204?null:r.json()
 }
 function reset(){resetDrafts();currentBook.value=null;dataDir.value="";clearBooks();resetChoices();resetFlows();resetEditor();tiles.value=false;menu.value=false;tagQuery.value="";clearTimeout(searchTimer);bin.value=false;undo.value=before.value=null;rules.value={};forgetFrames();faces.value=false;stats.value=null;showSources.value=false;sources.value=[];dup.value=[];checked.value=false;allMode.value=false;clearTimeout(poll);hub.value=false;job.value={};tip.value=jobRoot.value="";clearBackup();patch.value={};closeDetail();bulk.value=false;picked.value=[];source.value=queue.value='';failed.value=[];cancelled.value=true;pending.value=blank();criteria.value={};active.value=advanced.value=false;wall.value=false;expanded.value=0;release();coverMessage.value='';
 provider.value=feedback.value='';actors.value=[];actor.value=0;cast.value=personSearch.value='';analyzing.value=false;stop.value=true;progress.value=root.value=report.value='';roots.value=[];panel.value=busy.value=false;tag.value='';paths.value=[];total.value=offset.value=0;generation++;clearTimeout(timer);token.value=pw.value=q.value=msg.value='';rows.value=[];draft.value={};edit.value=auth.value=false
 }
 @@drafts.js@@
 function arm(){clearTimeout(timer);if(protectedBook.value)timer=setTimeout(lock,595000)}
 async function refresh(){
 const n=++seq,g=generation
 try{const data=await api('list',{Bin:bin.value,Sort:sort.value,Asc:asc.value,Query:q.value,Criteria:criteria.value,Wall:wall.value,Actor:actor.value,Tag:tag.value,Offset:offset.value});if(g===generation&&n===seq){rules.value=data.Rules||{};actors.value=data.Actors||[];roots.value=data.Roots||[];release();rows.value=data.Items;for(const i of rows.value)if(!bin.value){if(i.HasCover)cover(i);else if(i.Assets?.length)albumCover(i)};total.value=data.Total;paths.value=[...new Set(data.Tags)].sort();msg.value='';arm()}}
 catch{if(g===generation&&n===seq){reset();showBooks()}}
 }
 @@shelf.js@@
 async function add(){
 if(busyImage.value||saving.value||fileError.value||extBusy.value)return
 const g=generation,d=draft.value
 if(urlDraft.value&&!parsed.value){msg.value='请使用完整的 HTTP 或 HTTPS 链接。';return}
 if(picture.value&&d.HasCover&&!confirm('替换当前原图和封面？旧原图仍保留在「文件资源」。'))return
 if(fileDirty.value&&d.Assets?.some(old=>!files.value.some(a=>a.ID===old.ID))&&!confirm('保存后将解除附件关联，文件条目仍保留在「文件资源」。继续吗？'))return
 saving.value=true
 try{
  const loss=tagLoss(d)
  if(loss.length&&!confirm('保存后将删除失去标签归属的数据：'+loss.join('、')))return
  const Files=await encodeFiles(d)
  if(d!==draft.value||g!==generation)return
  const item=JSON.parse(JSON.stringify(d))
  item.Fields=item.Fields.filter(f=>!f.optional||f.Value!=='')
  setSource(item)
  if(!item.Tags.trim()&&(item.Fields.length||item.Links.length)&&!before.value?.Tags){msg.value='请先填写所属标签。';return}
  item.Cast=names(cast.value).filter(n=>!d.Links.some(l=>l.Role==="演员"&&l.Title===n))
  delete item.Derived;delete item.Videos;delete item.Assets
  await api(item.ID?'edit':'add',{Item:item,Files,Image:picture.value.split(',')[1]})
  if(g!==generation||d!==draft.value)return
  if(before.value&&!picture.value&&!fileDirty.value&&!loss.length){
   const old=before.value;delete old.Videos;old.Rev++;undo.value={op:'edit',item:old}
  }else undo.value=null
  clear();q.value='';bin.value=faces.value=false
  if(!item.ID){wall.value=false;bulk.value=false;resetFilters()}else filter('')
 }catch{if(g===generation&&d===draft.value)msg.value='保存失败，请检查必填项、集合重复值、属性类型、目标标签、附件或版本冲突。'}
 finally{if(g===generation&&d===draft.value)saving.value=false}
 }
const menu=ref(false),tagQuery=ref(''),searchBox=ref(null),dense=ref(!!pref('compact',false))
const visibleTags=Vue.computed(()=>paths.value.filter(p=>p.toLowerCase().includes(tagQuery.value.toLowerCase().trim())))
const actorName=Vue.computed(()=>actors.value.find(a=>a.ID===actor.value)?.Name||'演员作品')
const badges=Vue.computed(()=>{
 const items=[],c=criteria.value
 const push=(key,label)=>items.push({key,label})
 if(tag.value)push('Tag',tag.value)
 if(actor.value)push('Actor',actorName.value)
 if(c.Tree)push('Tree','条件组 · '+(flattenTree(c.Tree).length-1)+' 项')
 if(c.Exact)push('Exact','属性值完全匹配')
 if(c.Favorite)push('Favorite','星标')
 for(const [k,v] of Object.entries({EdgeName:'关系属性 ',EdgeValue:'关系属性值 ',FieldName:'属性 ',FieldValue:'属性值 ',Role:'关联角色 ',Rating:'评分 ≥ ',State:'',Exclude:'排除 ',Studio:'片商 ',From:'年份 ≥ ',To:'年份 ≤ ',Width:'宽度 ≥ ',FPS:'帧率 ≥ ',Codec:'编码 '}))if(c[k])push(k,v+c[k])
 if(c.Cover)push('Cover',c.Cover==='yes'?'已有封面':'缺少封面')
 if(c.Status)push('Status',({online:'上次扫描存在',missing:'文件缺失',offline:'目录离线',todo:'未分析'})[c.Status])
 return items
})
function discardFilter(k){
 pending.value=filterForm({...criteria.value,Tag:tag.value,Actor:actor.value,[k]:blank()[k]})
 applyFilters()
}
function density(){dense.value=!dense.value;remember('compact',dense.value)}
function runSearch(){clearTimeout(searchTimer);filter(tag.value)}
function clearSearch(){q.value='';runSearch();searchBox.value?.focus()}
function jump(n){
 const next=Math.max(1,Math.min(Math.ceil(total.value/30),Math.trunc(Number(n))||1))
 offset.value=(next-1)*30;refresh();window.scrollTo(0,0)
}
function mode(v){
 faces.value=false;tiles.value=v==='tiles';grid.value=v==='grid';wall.value=v==='wall'&&!!token.value&&!bin.value;expanded.value=0
 filter(tag.value)
}
function home(favorite=false){
 menu.value=bin.value=wall.value=faces.value=advanced.value=bulk.value=false
 tagQuery.value=q.value='';pending.value={...blank(),Favorite:favorite}
 applyFilters();window.scrollTo(0,0)
}
function browseFiles(){
 menu.value=bin.value=wall.value=faces.value=advanced.value=bulk.value=false
 tagQuery.value=q.value=''
 pending.value={...blank(),Tag:'文件'}
 applyFilters();window.scrollTo(0,0)
}
function byTag(p){menu.value=faces.value=bin.value=false;filter(p);window.scrollTo(0,0)}
function utility(key){
 menu.value=false
 const opened={scan:panel.value,jobs:hub.value,stats:stats.value,plugins:showSources.value,backup:backupPanel.value}
 panel.value=showSources.value=false;stats.value=null;clearBackup()
 if(hub.value)openHub()
 if(opened[key])return
 if(key==='scan')panel.value=true
 if(key==='jobs')openHub()
 if(key==='stats')statsView()
 if(key==='plugins')plugins()
 if(key==='backup')backups('backups')
 window.scrollTo(0,0)
}

function shortcuts(e){
 if(e.isComposing)return
 if(studio.value){
  if(e.key==='Escape'&&!designBusy.value){
   if(design.value)design.value=null
   else finishStudio()
  }
  if(e.ctrlKey&&e.key==='Enter'&&design.value){e.preventDefault();document.querySelector('.templatePanel')?.requestSubmit()}
  return
 }
 if(intake.value){if(e.key==='Escape'&&!importing.value)closeIntake();return}
 if(manager.value){if(e.key==='Escape')closeManager();return}
 if(edit.value&&e.ctrlKey&&e.key==="Enter"){e.preventDefault();document.querySelector(".editor form")?.requestSubmit();return}
 const typing=e.target.matches?.('input,textarea,select,[contenteditable]')
 if((e.ctrlKey||e.metaKey)&&e.code==='KeyK'||(!typing&&e.key==='/')){
  if(!edit.value&&!detail.value&&!auth.value){
   e.preventDefault();menu.value=false
   Vue.nextTick(()=>{searchBox.value?.focus();searchBox.value?.select()})
  }
  return
 }
 if(e.key==='Escape'){
  if(detail.value)closeDetail()
  else if(auth.value)dismissAuth()
  else if(menu.value)menu.value=false
  else if(design.value&&!designBusy.value)design.value=null
  else if(edit.value&&!saving.value&&!designBusy.value){if(confirm('放弃本次编辑？'))clear()}
  else if(e.target===searchBox.value)clearSearch()
  else if(advanced.value)advanced.value=false
  else utility('')
 }
}
addEventListener('keydown',shortcuts)
matchMedia('(min-width: 861px)').addEventListener('change',()=>menu.value=false)
Vue.watch([auth,edit,detail,menu],()=>Vue.nextTick(()=>{
 const el=document.querySelector('.shade input[placeholder="标题"],.shade input[type=password],.drawer>.line button,aside.opened button')
 if(el)el.focus({preventScroll:true})
}))

 addEventListener('keydown',e=>{if((e.ctrlKey&&e.shiftKey&&e.code==='KeyL')||(e.altKey&&e.code==='KeyK')){e.preventDefault();bookShortcut()}})
 addEventListener('pagehide',()=>{const t=token.value;reset();if(t)api('lock',{},t).catch(()=>{})})
 addEventListener('pageshow',e=>{if(e.persisted)bootBooks(true)});bootBooks(true)
 const bindings={draftList,draftID,draftHint,recoverDraft,removeDraft,scheduleDraft,oldKey,backupKey,books,currentBook,bookName,protectedBook,canPair,bookMode,bookDraft,bookBusy,bookError,reveal,repeatKey,newKey,changeEncryption,showBooks,bookForm,saveBook,chooseBook,studio,firstSetup,tplTab,tplSearch,enabledTypes,dataDir,activeGroups,studioCards,quickTemplates,openStudio,finishStudio,copyPreset,togglePreset,pairState,bridgePort,pairBrowser,flowMsg,flowRows,reloadFlows,flowRights,listeners,listenFlow,flowMenu,withFiles,runFlow,installed,pluginMsg,extChoice,extBusy,extChanges,extStatus,connected,chosenExtension,describePermissions,enablePlugin,tryPlugin,previewPlugin,acceptPreview,dropPreview,intake,intakeTab,intakeRows,intakeMsg,intakePage,pasted,folderPath,importing,stopIntake,visibleIntake,selectedIntake,pickIntake,clearIntake,closeIntake,openIntake,mapSource,readFiles,readLines,readFolder,runIntake,viewDraft,viewOptions,viewLabels,viewKey,shiftView,storeView,customColumns,columnValue,logicRows,newClause,switchClause,validateTree,conversion,convertField,destination,movePath,reshape,schemaQuery,filteredPaths,knownOwner,protectedTag,sharedRule,choosePath,makeChild,newDefinition,openRoleFields,browseFiles,manager,ownerPath,ownerRole,config,ruleMessage,ruleBusy,ruleTab,schemaData,openManager,closeManager,changeRule,shownRules,resetRule,schemaRoles,editRule,reuseRule,definition,availableFields,addDefined,describeEdge,files,fileDirty,fileWarning,localPath,pathMode,previews,player,assetMessage,assetLoading,picturesOf,storedBytes,appendFiles,referenceFile,moveFile,stopPlayer,playAsset,stepAsset,designs,design,designError,designBusy,customID,manageDesign,selectDesign,saveDesign:()=>changeDesign(false),removeDesign:()=>changeDesign(true),picturePreview,category,isPerson,isVideo,symbol,artPaths,sourceOf,platformOf,extraFields,keyOf,typeGroups,preset,urlDraft,parsed,sourceChanged,switchType,startType,hints,suggestField,asText,picture,busyImage,imageName,fileError,loadFile,role,targetQuery,targetList,findLinks,linkTo,tiles,chooseGallery,original,showOriginal,openItem,saving,criteria,menu,tagQuery,visibleTags,actorName,badges,discardFilter,searchBox,dense,density,runSearch,clearSearch,jump,mode,home,byTag,utility,dismissAuth,remote,tapLogo,delayed,bin,undo,recycle,revert,toggleBin,rules,rule,frame,frames,seconds,faces,actorsView,avatar,grid,cols,widths,sort,asc,order,resizeCol,dark,palette,stats,statsView,plugins,showSources,sources,personal,dup,checked,getDup,variant,drives,allMode,hub,job,jobRoot,jobKind,tip,work,openHub,backups,backupPanel,backupList,snapshot,secret,backupMsg,clearBackup,batch,patch,launch,aliases,other,manage,detailMsg,detail,incoming,trail,view,closeDetail,picked,bulk,source,queue,cancelled,failed,selectPage,scrape,advanced,pending,active,applyFilters,resetFilters,product,wall,expanded,cover,covers,coverMessage,provider,metadata,feedback,actors,actor,personSearch,cast,selectActor,suggest,analyze,describe,stop,progress,analyzing,scan,size,roots,panel,root,busy,report,begin,clear,filter,tag,paths,total,offset,q,rows,draft,edit,pw,auth,token,msg,add,refresh,lock}
Vue.provide('workspace',bindings)
 return bindings
}})
