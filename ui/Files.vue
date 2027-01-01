<script setup lang="ts">
import {onMounted,onUnmounted,ref,watch} from 'vue'
import {HardDrive,RefreshCw,ArrowUpRight,Copy,Check,FolderSearch} from 'lucide-vue-next'
import {useStore,type Item} from './store'

type Loc={path:string;vol:string;size:number;state:string;sig:string}
type Issue={path:string;sig:string;reason:string;choice?:string}
type FileRow={item:Item;locs:Loc[];issues:Issue[];damaged?:boolean;raw?:string}
type Drive={id:string;count:number;bytes:number;mounts:string;active:number}
const s=useStore(),m=s.fileTags
const rows=ref<FileRow[]>([]),aliases=ref<Record<string,string>>({})
const tab=ref<'queue'|'copies'|'disks'>('queue'),term=ref(''),notice=ref('')
const selected=ref<string[]>([]),next=ref(''),drives=ref<Drive[]>([])
const count=ref(0),queue=ref(0),copies=ref(0),loading=ref(false)
let revision=0,sequence=0,timer=0
function bytes(n:number){
  const u=['B','KiB','MiB','GiB','TiB','PiB']
  let k=0
  while(n>=1024&&k<u.length-1){k++;n/=1024}
  return n.toLocaleString('zh-CN',{maximumFractionDigits:2})+' '+u[k]
}
function parse(item:Item&{locations:string[];pending:string[]}):FileRow{
  try{
    const locs:Loc[]=item.locations.map(x=>JSON.parse(x)),issues:Issue[]=item.pending.map(x=>JSON.parse(x))
    const text=(v:unknown)=>typeof v==='string'&&v.length>0
    if(locs.some(x=>!text(x.path)||!text(x.vol)||!text(x.state)||!text(x.sig)||!Number.isInteger(x.size)||
        x.size<0||!text((x as any).created)||!text((x as any).modified))||
      issues.some(x=>!text(x.path)||!text(x.reason)||(x.choice!=='relink'&&!text(x.sig))))throw Error()
    return {item,locs,issues}
  }catch{return {item,locs:[],issues:[],damaged:true,raw:JSON.stringify({locations:item.locations,pending:item.pending},null,2)}}
}
async function load(more=false,summary=true){
  const id=++sequence
  loading.value=true
  try{
    const page=await s.request('files/page','POST',{tab:tab.value,term:term.value.trim(),tag:m.file,
        after:more?next.value:'',summary,revision})
    const names=summary?await s.request('preferences/disks'):undefined
    if(id!==sequence)return
    if(summary){
      count.value=page.count;queue.value=page.queue;copies.value=page.copies
      drives.value=page.drives;aliases.value=names
    }
    const list=(page.items||[]).map(parse)
    rows.value=more?rows.value.concat(list):list
    revision=page.revision;next.value=page.next||''
    if(!more)selected.value=[]
  }catch(e){if(id===sequence)s.error=(e as Error).message}
  finally{if(id===sequence)loading.value=false}
}
async function refresh(){
  await s.refresh()
  await load()
}
function switchTo(t:typeof tab.value){
  tab.value=t
  rows.value=[];selected.value=[];next.value=''
  if(term.value)term.value=''
  else void load(false,false)
}
watch(term,()=>{
  sequence++;next.value='';selected.value=[]
  window.clearTimeout(timer)
  timer=window.setTimeout(()=>void load(false,false),200)
})
onUnmounted(()=>{sequence++;window.clearTimeout(timer)})
function repair(r:FileRow){
  const raw=window.prompt('仅修正本对象的内部路径数据。请先备份原值，再填写修正后的 JSON。',r.raw)
  if(!raw)return
  void s.run(async()=>{
    const data=JSON.parse(raw)
    if(!Array.isArray(data.locations)||!Array.isArray(data.pending))throw Error('请保留两个列表')
    const fixed=parse({...r.item,locations:data.locations,pending:data.pending})
    if(fixed.damaged)throw Error('路径或待办格式仍不正确')
    const status=new Set(fixed.locs.map(l=>l.state))
    if(!fixed.locs.length)status.add('丢失')
    if(fixed.locs.length>1)status.add('重复')
    if(fixed.issues.length)status.add('待处理')
    if(!confirm('确认覆盖该对象的路径和待办记录？磁盘文件不会改变。'))return
    await s.request('items/'+r.item.id,'PATCH',{revision:r.item.revision,values:{
      [m.locations]:fixed.locs.map(x=>({text:JSON.stringify(x)})),
      [m.pending]:fixed.issues.map(x=>({text:JSON.stringify(x)})),
      [m.path]:fixed.locs.map(x=>({text:x.path})),[m.status]:Array.from(status,text=>({text}))}})
    await refresh()
  })
}
function relink(r:FileRow){
  const path=window.prompt('输入文件完整路径。若原对象只有长度指纹，请自行确认内容相同。重新扫描时会复核并保留原引用。')?.trim()
  if(!path)return
  if(!/^[a-z]:\\/i.test(path)){s.error='请输入本地文件的绝对路径';return}
  void s.run(async()=>{
    await s.request('items/'+r.item.id,'PATCH',{revision:r.item.revision,values:{
      [m.pending]:[{text:JSON.stringify({path,reason:'重新关联路径',choice:'relink'})}]}})
    await refresh()
    notice.value='已登记新路径，请重新扫描该文件所在目录。'
  })
}
function detail(r:FileRow){
  void s.run(async()=>{await s.show(r.item.id);s.page='items'})
}
function decide(list:FileRow[],choice:string,only?:Issue){
  if(!list.length)return
  if(choice==='link'&&!confirm('旧内容无法校验。确定用新路径替换原路径，并保留原有引用？'))return
  if(choice==='replace'&&!confirm('保留当前文件对象和引用，接受新内容？请随后重新提取元信息。'))return
  void s.run(async()=>{
    const operations=list.map(r=>({op:'item.update',id:r.item.id,revision:r.item.revision,
      values:{[m.pending]:r.issues.filter(x=>choice||only!==x||x.choice!=='relink').map(x=>({text:JSON.stringify(
        (only?only!==x:!!x.choice||['等待原路径复核','盘符已被其他磁盘占用'].includes(x.reason))?x:{...x,choice:choice==='split'?(x.reason==='旧文件无法校验'?'separate':'new'):choice||undefined})}))}}))
    for(let i=0;i<operations.length;i+=100)
      await s.request('commands','POST',{atomic:true,operations:operations.slice(i,i+100)})
    await refresh()
    notice.value=choice?'已保存选择。再次扫描相应目录时，插件会复核文件并应用。':'已撤销处理选择。'
  })
}
function detach(r:FileRow,loc:Loc){
  if(!confirm('仅移除库中这条失效路径，保留文件对象和磁盘上的文件？'))return
  void s.run(async()=>{
    const locs=r.locs.filter(x=>x!==loc)
    const statuses=new Set(locs.map(x=>x.state))
    if(locs.length>1)statuses.add('重复')
    if(!locs.length)statuses.add('丢失')
    if(r.issues.length)statuses.add('待处理')
    await s.request('items/'+r.item.id,'PATCH',{revision:r.item.revision,values:{
      [m.locations]:locs.map(x=>({text:JSON.stringify(x)})),[m.path]:locs.map(x=>({text:x.path})),
      [m.status]:Array.from(statuses,text=>({text}))}})
    await refresh()
    notice.value='已移除路径，原文件未改动。'
  })
}
function save(){
  void s.run(async()=>{
    await s.request('preferences/disks','POST',aliases.value)
    notice.value='磁盘别名已保存在当前库。'
  })
}
const labels:Record<string,string>={relink:'重新关联',new:'另建或匹配新内容',separate:'单独入库',link:'关联到原对象',replace:'更新原对象'}
onMounted(()=>void load())
</script>
<template>
<header class="head">
  <div><h1>文件中心</h1><p>共 {{count}} 个文件对象 · {{drives.length}} 个磁盘</p></div>
  <button @click="s.run(refresh)" :disabled="s.busy"><RefreshCw/>刷新记录</button>
</header>
<div class="switcher">
  <button :class="{on:tab==='queue'}" @click="switchTo('queue')"><FolderSearch/>待处理 <b>{{queue}}</b></button>
  <button :class="{on:tab==='copies'}" @click="switchTo('copies')"><Copy/>多路径 <b>{{copies}}</b></button>
  <button :class="{on:tab==='disks'}" @click="switchTo('disks')"><HardDrive/>磁盘 <b>{{drives.length}}</b></button>
</div>
<p v-if="notice" class="feedback" role="status"><Check/>{{notice}}</p>
<template v-if="tab==='disks'">
  <p>按最近一次扫描统计物理路径，包含暂时离线的文件。磁盘重新连接后，请扫描当前盘符。</p>
  <article v-for="d in drives" :key="d.id" class="panel drive">
    <div><b>{{d.mounts}} · {{d.active?'在线':'离线'}}</b><small>{{d.count}} 条路径 · {{bytes(d.bytes)}}</small><small>{{d.id}}</small></div>
    <input v-model.trim="aliases[d.id]" maxlength="60" placeholder="为磁盘命名" aria-label="磁盘别名">
  </article>
  <button v-if="drives.length" class="primary" @click="save" :disabled="s.busy">保存别名</button>
  <p v-else>扫描文件后，这里会列出已记录的磁盘。</p>
</template>
<template v-else>
  <div class="tools">
    <input v-model="term" type="search" placeholder="搜索名称或完整路径" aria-label="搜索文件路径">
    <button v-if="tab==='queue'&&selected.length" :disabled="s.busy" @click="decide(rows.filter(r=>selected.includes(r.item.id)),'split')">单独处理所选新内容 · {{selected.length}}</button>
  </div>
  <p v-if="tab==='queue'">重新定位时，先扫描新位置。无法验证旧文件的候选项会显示在这里，处理选择在下次扫描时生效。</p>
  <p v-else>每个对象可以有多个路径。点击对象名称可选择要打开的文件。</p>
  <article v-for="r in rows" :key="r.item.id" class="panel entry">
    <div class="name">
      <input v-if="tab==='queue'&&r.issues.length" type="checkbox" :value="r.item.id" v-model="selected" aria-label="选中对象">
      <button class="link" @click="detail(r)">{{r.item.name}}<ArrowUpRight/></button>
      <small>{{r.locs.length}} 条路径</small>
    </div>
    <details v-if="r.damaged"><summary>路径数据异常 · 已保留原值 · {{r.item.id}}</summary>
      <pre style="white-space:pre-wrap">{{r.raw}}</pre>
      <button @click="repair(r)">修正路径记录</button>
    </details>
    <button v-else-if="!r.locs.length&&!r.issues.length" @click="relink(r)">暂无路径 · 重新关联文件</button>
    <div v-for="loc in r.locs" :key="loc.path" class="location">
      <span :class="{warn:loc.state!=='正常'}">{{loc.state}}</span>
      <div>{{loc.path}}<small>{{aliases[loc.vol]?aliases[loc.vol]+' · ':''}}{{bytes(loc.size)}}</small></div>
      <button v-if="['丢失','离线'].includes(loc.state)&&!r.issues.length" class="plain danger" :disabled="s.busy" @click="detach(r,loc)">移除路径</button>
    </div>
    <div v-for="x in r.issues" :key="x.path" class="issue">
      <b>{{x.reason}}</b><p>{{x.path}}</p>
      <small v-if="x.reason==='同路径文件变化'">若有同大小的旧文件无法校验，将保留其原记录，不自动关联。</small>
      <div v-if="x.choice" class="tools"><span>待复核 · {{labels[x.choice]}}</span><button @click="decide([r],'',x)">撤销选择</button></div>
      <div v-else-if="x.reason==='盘符已被其他磁盘占用'"><p>请重新连接原磁盘，或在其他盘符扫描。</p></div>
      <div v-else-if="x.reason==='等待原路径复核'"><p>请先复核原文件或恢复读取权限，再重新扫描。</p></div>
      <div v-else class="tools">
        <button v-if="x.reason==='同路径文件变化'&&r.locs.length===1" @click="decide([r],'replace',x)">更新原对象</button>
        <button v-if="x.reason==='旧文件无法校验'&&r.locs.length===1&&['丢失','离线'].includes(r.locs[0].state)" @click="decide([r],'link',x)">关联到原对象</button>
        <button @click="decide([r],'split',x)">{{x.reason==='旧文件无法校验'?'单独入库':'作为新内容'}}</button>
      </div>
    </div>
  </article>
  <div class="panel blank" v-if="!rows.length&&!s.busy&&!loading">{{term?'未找到匹配路径':tab==='queue'?'没有待处理的文件':'暂未发现多路径文件'}}</div>
  <button v-if="next" :disabled="loading" @click="load(true,false)">加载更多 · 已显示 {{rows.length}}</button>
</template>
</template>
<style scoped>
.head,.tools,.name,.switcher,.drive,.feedback{display:flex;align-items:center;gap:10px;flex-wrap:wrap}
.head,.drive{justify-content:space-between}.head{margin-bottom:22px}
.switcher{gap:6px;margin:14px 0 20px}.switcher button{border:0;background:transparent;padding:9px 12px}
.switcher .on,.feedback{background:var(--soft);color:var(--green)}
.feedback{padding:10px;border-radius:9px;margin-bottom:14px}
.entry,.drive,.blank{padding:16px 20px;margin:12px 0;overflow-wrap:anywhere}
.name .link{font-weight:650;font-size:16px;text-align:left;padding-left:0;overflow-wrap:anywhere}
.name small{margin-left:auto}.tools input{flex:1;max-width:500px}.tools{margin:10px 0}
.location{display:grid;grid-template-columns:auto minmax(0,1fr) auto;gap:14px;padding:10px 0;align-items:center;border-top:1px solid var(--edge);font-size:14px}
.location span{color:var(--green);font-size:12px}.location .warn{color:#97561b}
.issue{background:#fbf6eb;border-radius:10px;padding:12px;margin-top:8px}
.blank{text-align:center;color:var(--muted);padding:40px 8px}.drive input{max-width:100%}
@media(max-width:600px){.switcher button{padding:8px 6px;font-size:13px;gap:4px}.entry,.drive{padding:12px}.location{gap:8px}.tools input{flex-basis:100%}}
</style>
