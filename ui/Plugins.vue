<script setup lang="ts">
import {ref,onMounted,onUnmounted,computed} from 'vue'
import PluginSettings,{type Definition} from './PluginSettings.vue'
import {Workflow,Settings2,Puzzle,KeyRound,RefreshCw,Play,Square,ScrollText,Plus,Copy,FolderOpen,ShieldCheck,TriangleAlert} from 'lucide-vue-next'
import {useStore,kinds,modes,type Field} from './store'

interface Requirement {key:string;label:string;kind:Field['kind'];mode:Field['mode'];required?:boolean;target?:string}
interface Role {key:string;label:string;fields:Requirement[]}
type Mapping=Record<string,{tag:string;fields:Record<string,string>}>

interface FileImport {kind:'index'|'media';references:{name:string;mode:'single'|'list'|'set';cover:boolean;extras:string[]}[]}
interface Capability {id:string;name:string;input:'none'|'text'|'url'|'item';output:string;hosts?:string[]}
interface Provider extends Capability {plugin:string;provider:string;fingerprint:string;approval:string;busy:boolean}
interface Package {capabilities?:Capability[];settings?:Definition;fileImport?:FileImport;tools?:string[];bindings?:Role[];id:string;name:string;version:string;description:string;permissions:string[];fingerprint:string}
interface Entry {id:string;available?:Package;installed?:Package&{autoStart?:boolean;shared?:boolean;approved:string[];mapping?:Mapping;needsMapping?:boolean};running:boolean}
interface Inventory {directory:string;python:boolean;packages:Entry[];issues:string[]}
interface Credential {id:string;name:string;permissions:string[];created:string}
interface Log {at:string;level:string;text:string}
const labels:Record<string,string>={
  'capability.read':'发现共享能力','capability.invoke':'调用共享能力',
  'resource.read':'读取资源与附件','resource.write':'添加和修改资源','resource.delete':'删除资源',
  'item.read':'读取收藏','item.create':'新增收藏','item.update':'修改收藏','item.delete':'删除收藏',
  'schema.read':'读取标签与属性','schema.write':'创建及重命名结构','schema.delete':'删除结构及数据','events.subscribe':'订阅变更'
}
const s=useStore()
const locationOrigin=location.origin
const tab=ref<'local'|'keys'|'capabilities'>('local'),data=ref<Inventory>(),keys=ref<Credential[]>([])
const sharing=ref(false),providers=ref<Provider[]>([]),operation=ref<Provider>(),input=ref(''),keyword=ref('')
const inputLabels={none:'无需输入',text:'文本',url:'网页地址',item:'收藏 ID'}
const matches=computed(()=>providers.value.filter(p=>[p.name,p.id,p.provider,p.output,...(p.hosts||[])].join(' ').toLowerCase().includes(keyword.value.trim().toLowerCase())))
const selected=ref<Entry>(),dialog=ref(''),grants=ref<string[]>([]),name=ref(''),secret=ref(''),copied=ref(false)
const options=ref<InstanceType<typeof PluginSettings>>()
const importing=computed(()=>selected.value?.available?.fileImport)
const autoStart=ref(false),workFields=ref(true)
const logID=ref(''),logs=ref<Log[]>([]),loading=ref(false)
const requested=computed(()=>selected.value?.available?.permissions||Object.keys(labels))
const roles=computed(()=>selected.value?.available?.bindings||[])
const mapping=ref<Mapping>({})
const repairTogether=ref(false)
const repairPeers=computed(()=>{
  const original=selected.value?.installed?.mapping?.file
  if(!importing.value||!original||original.tag!==mapping.value.file?.tag||
     !Object.values(original.fields).some(id=>!s.state.properties.some(p=>p.id===id)))return []
  return (data.value?.packages||[]).filter(q=>{
    const old=q.installed?.mapping?.file
    return q.id!==selected.value?.id&&q.installed?.needsMapping&&q.installed.fileImport&&
      old?.tag===original.tag&&Object.keys(old.fields).length===Object.keys(original.fields).length&&
      Object.entries(original.fields).every(([k,id])=>old.fields[k]===id)
  })
})
function choices(role:Role,f:Requirement){
  const tag=mapping.value[role.key].tag
  if(!tag)return []
  return s.fields([tag]).filter(p=>p.kind===f.kind&&p.mode===f.mode&&
    (!f.target||!p.target||s.ancestors([mapping.value[f.target].tag]).has(p.target)))
}
function taken(role:Role,f:Requirement,id:string){
  return role.fields.some(q=>q.key!==f.key&&mapping.value[role.key].fields[q.key]===id)
}
function prune(){
  for(const role of roles.value){
    const m=mapping.value[role.key]
    for(const f of role.fields){
      if(!choices(role,f).some(p=>p.id===m.fields[f.key]))m.fields[f.key]=''
    }
  }
}
function initMapping(p?:Entry){
  repairTogether.value=false
  mapping.value={}
  for(const r of roles.value){
    const old=p?.installed?.mapping?.[r.key]
    const tag=old&&s.tags.has(old.tag)?old.tag:''
    mapping.value[r.key]={tag,fields:Object.fromEntries(r.fields.map(f=>[f.key,old?.fields[f.key]||'']))}
  }
  prune()
}
function suggest(){
  const map=mapping.value
  const shared=data.value?.packages.find(q=>q.installed?.fileImport&&!q.installed.needsMapping&&q.installed.mapping?.file)?.installed?.mapping?.file
  for(const r of roles.value){
    const m=map[r.key]
    const old=r.key==='file'?shared:undefined
    const parent=r.key==='file'?'':map.file.tag
    if(!m.tag)m.tag=(old&&s.tags.has(old.tag)&&old.tag)||s.state.tags.find(t=>t.name===r.label&&t.parent===parent)?.id||''
    for(const f of r.fields){
      const p=choices(r,f).find(p=>p.id===old?.fields[f.key])||choices(r,f).find(p=>p.owner===m.tag&&p.name===f.label)
      if(p&&!m.fields[f.key])m.fields[f.key]=p.id
    }
  }
}
async function bootstrap(){
  await s.refresh()
  suggest()
  const ops:object[]=[],plan:string[]=[],ids:Record<string,string>={}
  function tag(alias:string,name:string,parent:string,existing?:string){
    const id=existing||s.state.tags.find(t=>t.name===name&&t.parent===parent)?.id
    if(id)return id
    ops.push({op:'tag.create',as:alias,tag:{name,parent}})
    plan.push('标签 · '+name)
    return '$'+alias
  }
  for(const r of roles.value){
    const m=mapping.value[r.key]
    ids[r.key]=tag(r.key,r.label,r.key==='file'?'':ids.file,m.tag)
    if(r.key==='media'&&m.tag&&(m.tag===ids.file||!s.ancestors([m.tag]).has(ids.file)))throw Error('媒体标签必须是文件标签的子标签')
    const pending=r.fields.filter(field=>!m.fields[field.key])
    if(pending.length)plan.push(r.label+' · '+pending.map(p=>p.label).join('、'))
    for(const field of pending){
      ops.push({op:'property.create',property:{owner:ids[r.key],name:field.label,kind:field.kind,mode:field.mode,
        readOnly:true,options:field.key==='status'?['正常','重复','丢失','读取失败','待处理','离线']:[]}})
    }
  }
  if(importing.value?.kind==="media"&&workFields.value){
    const work=tag('work','作品','')
    for(const field of importing.value?.references||[]){
      if(s.state.properties.some(p=>p.owner===work&&p.name===field.name))continue
      plan.push('作品 · '+field.name)
      ops.push({op:'property.create',property:{owner:work,kind:'reference',...field,target:ids.media,reverse:'所属作品'}})
    }
  }
  if(ops.length){
    if(!confirm('将在当前库创建以下结构，取消安装也会保留。不会创建作品对象。\n'+plan.join('\n')))return
    await s.request('commands','POST',{atomic:true,revision:s.state.revision,operations:ops})
    await s.refresh()
    suggest()
  }
  grants.value=requested.value.slice()
}
function cleanMapping(){
  return Object.fromEntries(Object.entries(mapping.value).map(([k,v])=>
    [k,{tag:v.tag,fields:Object.fromEntries(Object.entries(v.fields).filter(([,id])=>id))}]))
}
const ready=computed(()=>(!importing.value||grants.value.length===requested.value.length)&&roles.value.every(r=>{
  const m=mapping.value[r.key]
  return m?.tag&&r.fields.every(f=>{
    const id=m.fields[f.key]
    return id?choices(r,f).some(p=>p.id===id)&&!taken(r,f,id):!f.required
  })
}))
let timer=0,sequence=0
function different(p:Entry){return p.installed&&p.available&&p.installed.fingerprint!==p.available.fingerprint}
function status(p:Entry){return p.running?'运行中':p.installed?'已停用':'未安装'}
function format(date:string){return new Date(date).toLocaleString('zh-CN',{hour12:false})}
async function refresh(statusOnly=false){
  const id=++sequence
  try{
    if(tab.value==='keys'){
      const list=await s.request('credentials')
      if(id===sequence)keys.value=list
    }else{
      if(statusOnly&&data.value){
        const running:string[]=await s.request('plugins/status')
        if(id!==sequence)return
        for(const p of data.value.packages)p.running=running.includes(p.id)
      }else{
        const inventory=await s.request('plugins')
        if(id!==sequence)return
        data.value=inventory
      }
      if(tab.value==='capabilities'){
        const rows=await s.request('capabilities')
        if(id===sequence)providers.value=rows
      }
      if(logID.value){
        const rows=await s.request('plugins/'+logID.value+'/logs')
        if(id===sequence)logs.value=rows.reverse()
      }
    }
  }catch(e){if(id===sequence)s.error=(e as Error).message}
}
function switchTab(next:'local'|'keys'|'capabilities'){tab.value=next;logID.value='';void refresh()}
function close(){operation.value=undefined;input.value='';dialog.value='';secret.value='';copied.value=false;selected.value=undefined}
function review(p?:Entry){
  selected.value=p
  autoStart.value=!!p?.installed?.autoStart&&!different(p)
  sharing.value=!!p?.installed?.shared&&!different(p)
  initMapping(p)
  if(importing.value)suggest()
  dialog.value=p?'grant':'key'
  name.value=''
  grants.value=p?(p.installed?.approved||['item.read','schema.read']).filter(x=>p.available?.permissions.includes(x)):['item.read']
}
async function act(fn:()=>Promise<void>){
  if(loading.value)return
  loading.value=true;s.error=''
  try{await fn();await refresh()}catch(e){s.error=(e as Error).message}finally{loading.value=false}
}
async function perform(p:Entry,action:string,rights=p.installed?.approved||[]){
  await s.request('plugins/'+p.id+'/'+action,'POST',{
    ...(['start','reload'].includes(action)&&p.available?.settings?options.value!.launchOptions():{}),
    autoStart:p.available?.fileImport?.kind==='index'&&autoStart.value&&['approve','install'].includes(action),
    shared:!!p.available?.capabilities?.length&&sharing.value&&['approve','install'].includes(action),
    fingerprint:p.available?.fingerprint,previous:p.installed?.fingerprint,permissions:rights,
    repair:action==='approve'&&repairTogether.value?repairPeers.value.map(q=>q.id):undefined,
    mapping:action==='approve'||action==='install'?cleanMapping():p.installed?.mapping
  })
}
function save(){
  void act(async()=>{
    const p=selected.value
    if(p){
      if(!ready.value)throw new Error('请完成必填的字段映射')
      await perform(p,p.installed?'approve':'install',grants.value)
      if(importing.value){
        const m=mapping.value.file
        s.fileTags={file:m.tag,...m.fields}
      }
      close()
    }else{
      const result=await s.request('credentials','POST',{name:name.value,permissions:grants.value})
      secret.value=result.token;dialog.value='secret'
    }
  })
}
function change(p:Entry,action:string){
  if(action==='uninstall'&&!confirm('卸载插件并撤销授权？文件、配置和已创建的收藏将保留。如需清除密钥，请先删除配置。'))return
  if(action==='start'||action==='reload'||action==='settings'){
    selected.value=p;dialog.value=action;return
  }
  void act(async()=>{await perform(p,action);if(action==='uninstall')logID.value=''})
}
function tryCapability(p:Provider){
  const entry=data.value?.packages.find(item=>item.id===p.plugin)
  if(!entry?.installed||!entry.available||entry.installed.fingerprint!==p.fingerprint||different(entry)){
    s.error='插件已变化，请重新扫描';return
  }
  selected.value=entry;operation.value=p;input.value='';dialog.value='invoke'
}
function invoke(){
  const p=operation.value!
  void act(async()=>{
    const settings=selected.value?.available?.settings?options.value!.launchOptions():{}
    await s.request('capabilities/invoke','POST',{plugin:p.plugin,id:p.id,fingerprint:p.fingerprint,approval:p.approval,value:input.value.trim(),...settings})
    close();s.page='tasks'
  })
}
function launch(){
  const p=selected.value!
  const op=dialog.value
  void act(async()=>{await perform(p,op);close();logs.value=[];logID.value=p.id;if(p.available?.fileImport)s.page="tasks"})
}
function toggle(id:string){logID.value=logID.value===id?'':id;logs.value=[];void refresh()}
function revoke(k:Credential){
  if(confirm('撤销「'+k.name+'」的凭证？正在使用它的客户端将失去访问权限。'))
    void act(async()=>{await s.request('credentials/'+k.id,'DELETE')})
}
async function copy(){
  try{await navigator.clipboard.writeText(secret.value);copied.value=true}catch{s.error='复制失败，请手动选中凭证复制'}
}
onMounted(()=>{
  void refresh()
  timer=window.setInterval(()=>{if(!loading.value&&!dialog.value&&tab.value==='local'&&!document.hidden)void refresh(true)},3000)
})
onUnmounted(()=>{sequence++;window.clearInterval(timer);close()})
</script>

<template>
<div class="plugins">
  <header>
    <div><h1>插件管理</h1><p>{{s.book?.Name}} · 当前库的授权与配置</p></div>
    <button v-if="tab!=='keys'" @click="refresh()"><RefreshCw/>重新扫描</button>
    <button v-else class="primary" @click="review()"><Plus/>创建凭证</button>
  </header>
  <div class="tabs">
    <button :class="{active:tab==='local'}" @click="switchTab('local')"><Puzzle/>本地插件</button>
    <button :class="{active:tab==='capabilities'}" @click="switchTab('capabilities')"><Workflow/>能力目录</button>
    <button :class="{active:tab==='keys'}" @click="switchTab('keys')"><KeyRound/>访问凭证</button>
  </div>
  <template v-if="tab==='local'&&data">
    <section class="path">
      <FolderOpen/><div><b>插件目录</b><code>{{data.directory}}</code>
        <p>将每个插件解压到单独的文件夹，再点击「重新扫描」。支持带版本号的目录和一层外包装目录。</p></div>
      <span class="badge" :class="{warn:!data.python}">{{data.python?'已找到 Python':'未找到 Python'}}</span>
    </section>
    <section class="panel package" v-if="!data.packages.length&&!data.issues.length"><h2>尚未添加插件</h2><p>插件按需安装。请将 plugin.json 和 main.py 放在同一文件夹内。</p></section>
    <p class="warn" v-if="!data.python&&data.packages.length">运行插件需要 Python 3。请将 python.exe 加入 PATH，或设置 KOLLECTION_PYTHON 指向解释器完整路径后重启。</p>
    <p v-for="issue in data.issues" class="warn">{{issue}}</p>
    <section v-for="p in data.packages" class="panel package" :data-plugin="p.id" :key="p.id">
      <div class="line wrap">
        <i><Puzzle/></i>
        <div class="grow"><b>{{(p.installed||p.available)?.name}}</b>
          <small>{{p.id}} · v{{(p.installed||p.available)?.version}}</small>
        </div>
        <span class="badge" :class="{idle:!p.running}">{{status(p)}}</span>
      </div>
      <p>{{(p.installed||p.available)?.description}}</p>
      <div class="chips"><small>{{p.installed?'已授权':'申请权限'}}</small>
        <span class="badge" v-for="right in p.installed?.approved||p.available?.permissions">{{labels[right]}}</span>
      </div>
      <div v-if="p.installed?.bindings?.length" class="bound">
        <span v-for="r in p.installed.bindings" :key="r.key">{{r.label}} → {{s.path(p.installed.mapping?.[r.key]?.tag||'')||'标签已删除'}}</span>
      </div>
      <div class="bound" v-if="p.available?.capabilities?.length"><span v-for="c in p.available.capabilities" :key="c.id">{{c.name}}</span>
        <strong v-if="p.installed?.shared&&!different(p)">已共享</strong></div>
      <p v-if="p.installed?.needsMapping" class="warn">原映射已失效，请重新选择标签或属性后再启用。</p>
      <p v-if="different(p)" class="warn">检测到文件变更 · v{{p.available?.version}}。请复核代码并重新授权。</p>
      <p v-if="!p.available" class="warn">源文件不可用，可停用或卸载。</p>
      <div class="actions">
        <button v-if="!p.installed" class="primary" @click="review(p)">安装</button>
        <template v-else>
          <button v-if="p.running" @click="change(p,'stop')"><Square/>停用</button>
          <button v-if="p.available&&!different(p)" :disabled="!data.python||loading||p.installed.needsMapping" class="primary" @click="change(p,p.running?'reload':'start')">
            <RefreshCw v-if="p.running"/><Play v-else/>{{p.running?'重新加载':'启用'}}
          </button>
          <button v-if="p.available?.settings&&!different(p)" @click="change(p,'settings')"><Settings2/>设置</button>
          <button v-if="p.available" @click="review(p)"><ShieldCheck/>{{different(p)?'复核更新':p.available.bindings?.length?'权限与映射':'调整权限'}}</button>
          <button @click="toggle(p.id)"><ScrollText/>{{logID===p.id?'收起日志':'运行日志'}}</button>
          <button class="plain danger" @click="change(p,'uninstall')">卸载</button>
        </template>
      </div>
      <div class="logs" v-if="logID===p.id">
        <small>最近 100 条 · 当前库所有会话关闭后清空</small>
        <div v-for="l in logs" :class="{bad:l.level==='error'}"><time>{{format(l.at)}}</time>{{l.text}}</div>
      </div>
    </section>
  </template>
  <template v-else-if="tab==='capabilities'">
    <p>选择已安装的插件运行一次，结果会保存在当前库的任务中心。</p>
    <label>筛选能力<input v-model="keyword" type="search" placeholder="名称、标识、插件或域名"></label>
    <section v-if="!matches.length" class="panel">
      <h2>{{providers.length?'没有匹配的能力':'暂无可用能力'}}</h2>
      <p v-if="!providers.length">可先安装「收藏统计」插件。已变更或缺少映射的插件需要重新确认授权。</p>
    </section>
    <section class="panel package" v-for="p in matches" :key="p.plugin+'-'+p.id" :data-capability="p.id">
      <div class="line wrap"><i><Workflow/></i>
        <div class="grow"><b>{{p.name}}</b><small>{{p.provider}} · {{p.id}}</small></div>
        <button class="primary" :disabled="loading||p.busy||!data?.python" @click="tryCapability(p)">{{p.busy?'占用中':'调用'}}</button>
      </div>
      <div class="chips"><span class="badge">{{inputLabels[p.input]}}</span> → <span class="badge">{{p.output}}</span>
        <small v-if="p.hosts?.length">{{p.hosts.join('、')}}</small></div>
      <p v-if="p.busy">请等待当前任务完成或停用插件，再点击重新扫描。</p>
    </section>
  </template>
  <template v-else-if="tab==='keys'">
    <section class="panel">
      <h2>外部客户端</h2>
      <p>为脚本单独创建 Bearer 凭证。凭证只能访问当前库，锁定授权会话、会话过期或退出程序后失效。</p>
      <code>{{locationOrigin}}/api/v1</code>
      <a href="/api/v1/sdk/kollection.py" download="kollection.py" class="accent">下载 Python SDK · kollection.py</a>
      <p>托管插件可直接使用 from kollection import Client，外部脚本请将 SDK 放在脚本旁。</p>
      <p v-if="!keys.length">暂无有效凭证</p>
      <div v-for="k in keys" :key="k.id" class="row">
        <div class="line"><div class="grow"><b>{{k.name}}</b><small>{{format(k.created)}} · {{k.id.slice(0,8)}}</small></div><button class="danger" @click="revoke(k)">撤销</button></div>
        <div class="chips"><span v-for="p in k.permissions" class="badge">{{labels[p]}}</span></div>
      </div>
    </section>
  </template>
  <div class="veil" v-if="dialog" @keydown.esc="!loading&&close()">
    <section class="sheet" :class="{wide:dialog==='grant'&&roles.length}" role="dialog">
      <template v-if="dialog==='secret'">
        <h2>凭证仅显示一次</h2><p>通过 Authorization 请求头发送 Bearer 及下方凭证。请勿写入日志或网址。</p>
        <textarea readonly rows="3" aria-label="新凭证" :value="secret"></textarea>
        <footer><button @click="copy"><Copy/>{{copied?'已复制':'复制'}}</button><button class="primary" @click="close">完成</button></footer>
      </template>
      <form v-else-if="dialog==='key'||dialog==='grant'" @submit.prevent="save">
        <h2>{{selected?'确认授权':'创建访问凭证'}}</h2>
        <template v-if="selected">
          <b>{{selected.available?.name}} · v{{selected.available?.version}}</b>
          <p>{{selected.available?.description}}</p>
          <p v-if="selected.available?.tools?.length">随插件提供的工具 · {{selected.available.tools.join('、')}}</p>
          <small>SHA-256</small><code>{{selected.available?.fingerprint}}</code>
        </template>
        <label v-else>客户端名称<input required maxlength="64" v-model.trim="name"></label>
        <p>仅限「{{s.book?.Name}}」，至少选择一项权限。</p>
        <div class="rights">
          <label class="check" v-for="p in requested" :key="p"><input v-model="grants" type="checkbox" :value="p">{{labels[p]}}</label>
        </div>
        <div class="mapping" v-if="selected?.available?.capabilities?.length">
          <p>{{selected.available.capabilities.map(c=>c.name).join('、')}}</p>
          <label class="check share"><input type="checkbox" v-model="sharing">允许其他已授权的插件和客户端调用</label>
          <small>共享后，持有相应权限的调用方可启动此 Python 脚本。仅对可信插件开启。</small>
        </div>
        <p v-if="grants.includes('capability.invoke')" class="warn">此权限允许启动本库中已共享且权限匹配的插件。</p>
        <p v-if="grants.some(g=>g.endsWith('delete'))" class="warn">删除操作永久生效，删除标签还会清除关联属性值。</p>
        <template v-if="roles.length">
          <div v-if="importing" class="mapping">
            <h3>初始化文件标签</h3>
            <label v-if="repairPeers.length" class="check share">
              <input type="checkbox" v-model="repairTogether">
              同时修复以下插件的文件映射（不更改授权，也无法恢复已删除的属性值） · {{repairPeers.map(q=>q.installed?.name).join('、')}}
            </label>
            <p>索引与元信息插件共用文件属性。新建的技术属性在编辑器中只读。</p>
            <label v-if="importing.kind==='index'" class="check share"><input type="checkbox" v-model="autoStart">允许打开库时运行已勾选自动启动的配置</label>
            <label v-else class="check share"><input type="checkbox" v-model="workFields">同时创建作品引用属性</label>
            <button type="button" :disabled="loading" @click="act(bootstrap)">创建缺少的标签并映射</button>
            <p>确认结构后自动勾选所需权限，点击确认安装才会授权。</p>
          </div>
          <h3>字段映射</h3>
          <p>选择当前库中的标签。下拉列表只显示类型和数量匹配的属性，包含从父标签继承的属性。</p>
          <section class="mapping" v-for="r in roles" :key="r.key">
            <label>{{r.label}} · 标签
              <select :aria-label="r.label+'标签'" v-model="mapping[r.key].tag" @change="prune" required>
                <option value="">请选择标签</option>
                <option v-for="t in s.tree" :key="t.id" :value="t.id">{{s.path(t.id)}}</option>
              </select>
            </label>
            <template v-if="mapping[r.key].tag">
              <label v-for="f in r.fields" :key="f.key">
                <span>{{f.label}} {{f.required?'· 必填':'· 可选'}}<small>{{kinds[f.kind]}} · {{modes[f.mode]}}</small></span>
                <select :aria-label="f.label" v-model="mapping[r.key].fields[f.key]" :required="!!f.required">
                  <option value="">{{f.required?'请选择属性':'不绑定'}}</option>
                  <option v-for="p in choices(r,f)" :key="p.id" :value="p.id" :disabled="taken(r,f,p.id)">
                    {{s.path(p.owner)}} / {{p.name}}{{p.target?' → '+s.path(p.target):''}}
                  </option>
                </select>
                <small v-if="!choices(r,f).length">无兼容属性{{f.target?'，请同时核对引用目标标签':''}}</small>
              </label>
            </template>
          </section>
          <p v-if="!ready" class="warn">请完成必填映射。缺少属性时，可先到「标签管理」创建。</p>
        </template>
        <p v-if="selected?.installed">保存后会停用旧进程并撤销其凭证，请手动重新启用。</p>
        <footer><button type="button" @click="close" :disabled="loading">取消</button><button class="primary" :disabled="loading||!grants.length||!ready">{{selected?(selected.installed?'保存并停用':'确认安装'):'生成凭证'}}</button></footer>
      </form>
      <template v-else-if="dialog==='invoke'&&operation&&selected?.available">
        <h2>{{operation.name}}</h2>
        <p>{{operation.provider}} · {{s.book?.Name}}</p>
        <label v-if="operation.input!=='none'">{{inputLabels[operation.input]}}
          <input aria-label="调用参数" v-model="input" :type="operation.input==='url'?'url':'text'" maxlength="8192">
        </label>
        <PluginSettings v-if="selected.available.settings" ref="options" :schema="selected.available.settings" :plugin="selected.id" :fingerprint="selected.available.fingerprint" :manage="false"/>
        <div class="chips"><span v-for="right in selected.installed?.approved" :key="right" class="badge">{{labels[right]}}</span></div>
        <p class="warn">将以当前 Windows 用户身份运行一次 Python 脚本。请仅调用可信插件，避免在输入中填写密钥。</p>
        <footer><button :disabled="loading" @click="close">取消</button><button class="primary" :disabled="loading||operation.input!=='none'&&!input.trim()" @click="invoke">确认调用</button></footer>
      </template>
      <template v-else-if="dialog==='settings'&&selected?.available?.settings">
        <h2>{{selected.available.name}} · 设置</h2>
        <p>配置只保存在「{{s.book?.Name}}」中，保存后不会启动插件。</p>
        <PluginSettings :schema="selected.available.settings" :plugin="selected.id" :fingerprint="selected.available.fingerprint" manage @close="close"/>
      </template>
      <template v-else>
        <h2>{{dialog==='reload'?'重新加载':'启用'}} · {{selected?.installed?.name}}</h2>
        <p class="warn"><TriangleAlert/> 此插件会以当前 Windows 用户身份运行 Python 代码。API 授权只约束接口访问，脚本仍可直接访问本机文件和网络。请仅运行你信任的代码。</p>
        <PluginSettings v-if="selected?.available?.settings" ref="options" :schema="selected.available.settings" :plugin="selected.id" :fingerprint="selected.available.fingerprint" :manage="false"/>
        <p v-if="importing?.kind==='index'">自动入库关闭时，请前往任务中心确认。相同内容共用一个文件对象，异常可在文件中心处理。</p>
        <p v-else-if="importing">只补充当前库内已索引文件的元信息与预览。</p>
        <p>目标库 · {{s.book?.Name}}</p>
        <div class="chips"><span class="badge" v-for="p in selected?.installed?.approved">{{labels[p]}}</span></div>
        <footer><button @click="close" :disabled="loading">取消</button><button class="primary" @click="launch" :disabled="loading">信任并运行</button></footer>
      </template>
    </section>
  </div>
</div>
</template>

<style scoped>
.tabs{flex-wrap:wrap}.tabs button{white-space:nowrap}
.tabs,.actions,.path{display:flex;align-items:center;gap:9px;flex-wrap:wrap}
.tabs{border-bottom:1px solid var(--edge);padding-bottom:12px;margin-bottom:18px}
.tabs button{border:0;background:transparent}
.tabs .active{background:var(--soft)}
.path{background:#eaf1f0;color:#355753;border-radius:12px;padding:16px;align-items:flex-start}
.path>div{flex:1;min-width:180px}
code{display:block;overflow-wrap:anywhere;font-size:13px;padding:5px 0}
.package{margin:16px 0}
.package p,.chips,.actions{margin-top:14px}
.idle{color:var(--muted);background:#eff2f5}
.warn{color:#934c10;background:#fff5df;padding:10px 14px;border-radius:9px}
.logs{background:#182b30;color:#d7ede6;border-radius:10px;padding:15px;margin-top:14px;max-height:280px;overflow:auto;font-size:13px}
.logs small,.logs time{color:#a5bfbe;display:inline-block;margin:3px 12px 3px 0}
.bad{color:#ffb79d}
.rights{display:grid;grid-template-columns:repeat(auto-fit,minmax(145px,1fr));margin:15px 0}
.rights label{margin:7px 0}
.mapping{background:#f5f8f7;border:1px solid var(--edge);padding:0 14px;border-radius:12px;margin-top:14px}
.mapping label{display:grid;grid-template-columns:minmax(120px,1fr) minmax(0,1.6fr);align-items:center}
.mapping label>small{grid-column:1/-1}
.mapping .share{display:flex;align-items:center;gap:8px}.mapping select{min-width:0}
.bound{display:flex;flex-wrap:wrap;gap:10px;color:var(--green);font-size:13px;margin-top:12px}
.sheet footer{position:sticky;bottom:-28px;background:white;padding-bottom:12px}
@media(max-width:800px){.mapping label{grid-template-columns:minmax(0,1fr)}.sheet footer{bottom:-17px}}
</style>