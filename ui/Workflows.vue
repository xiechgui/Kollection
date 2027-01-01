<script setup lang="ts">
import {ref,computed,onMounted} from 'vue'
import {Plus,Play,ArrowDown,ArrowUp,Trash2,Workflow,Copy,SlidersHorizontal,GitBranch,ChevronRight} from 'lucide-vue-next'
import {useStore} from './store'
import PluginSettings,{type Definition} from './PluginSettings.vue'

interface Provider {hosts?:string[];id:string;name:string;input:string;output:string;provider:string;plugin:string;approval:string;fingerprint:string}
interface Step {
  key:string;plugin:string;capability:string;approval:string;fingerprint:string;confirm?:boolean
  input:{source:string;field?:string;value?:string}
  when?:{source:string;field:string;op:string;value?:string}
  profile?:string;profileRevision?:number;stepOverrides?:Record<string,string|number|boolean|null>
}
interface Plan {id:string;name:string;revision:number;steps:Step[]}
const s=useStore(),busy=ref(false),ready=ref(false),plans=ref<Plan[]>([]),all=ref<Provider[]>([])
const draft=ref<Plan>(),launch=ref<Plan>(),parameter=ref(''),editStep=ref<Step>()
const forms=ref<Record<string,Definition>>({}),settings=ref<InstanceType<typeof PluginSettings>>()
const valid=computed(()=>draft.value?.steps.length&&draft.value.steps.every((step,i,rows)=>{
  const prior=rows.slice(0,i).map(row=>row.key)
  return available(step)&&([...prior,'run','fixed','none'].includes(step.input.source))&&(!step.when||prior.includes(step.when.source))
}))
async function act(fn:()=>Promise<void>){
  if(busy.value)return
  busy.value=true;s.error=''
  try{await fn()}catch(e){s.error=(e as Error).message}finally{busy.value=false}
}
async function load(){
  const [rows,providers,packages]=await Promise.all([s.request('workflows'),s.request('capabilities'),s.request('plugins')])
  plans.value=rows;all.value=providers
  forms.value={}
  for(const p of packages.packages)if(p.available?.settings)forms.value[p.id]=p.available.settings
  ready.value=true
}
onMounted(()=>act(load))
function key(p:Provider){return p.plugin+'/'+p.id}
function find(step:Step){return all.value.find(p=>p.id===step.capability&&p.plugin===step.plugin)}
function available(step:Step){
  const p=find(step)
  return p&&p.fingerprint===step.fingerprint&&p.approval===step.approval
}
function title(step:Step){return find(step)?.name||step.capability}
function change(step:Step,id:string){
  const p=all.value.find(p=>key(p)===id)
  if(!p)return
  step.plugin=p.plugin;step.capability=p.id;step.fingerprint=p.fingerprint;step.approval=p.approval
  step.input={source:p.input==='none'?'none':'run'}
  delete step.profile;delete step.profileRevision;delete step.stepOverrides
}
function add(){
  const rows=draft.value!.steps
  if(!all.value.length||rows.length>=16)return
  let n=1
  while(rows.some(row=>row.key==='s'+n))n++
  const step:Step={key:'s'+n,plugin:'',capability:'',approval:'',fingerprint:'',input:{source:'none'}}
  change(step,key(all.value[0]))
  rows.push(step)
}
function edit(p?:Plan,copy=false){
  draft.value=p?JSON.parse(JSON.stringify(p)):{id:'',name:'',revision:0,steps:[]}
  if(copy&&draft.value){draft.value.id='';draft.value.name=draft.value.name.slice(0,75)+' 副本';draft.value.revision=0}
  if(!p)add()
}
function move(i:number,to:number){
  const rows=draft.value!.steps
  const next=rows.slice()
  next.splice(to,0,next.splice(i,1)[0])
  const seen=new Set(['run','fixed','none'])
  for(const row of next){
    if(!seen.has(row.input.source)||row.when&&!seen.has(row.when.source)){
      s.error='请先修改步骤引用，来源步骤必须排在前面';return
    }
    seen.add(row.key)
  }
  draft.value!.steps=next
}
function branch(step:Step,i:number){
  step.when={source:draft.value!.steps[i-1].key,field:'total',op:'gt',value:'0'}
}
function remove(step:Step){
  const rows=draft.value!.steps
  if(rows.some(x=>x.input.source===step.key||x.when?.source===step.key)){
    s.error='后续步骤仍在引用此步骤，请先修改引用';return
  }
  draft.value!.steps=rows.filter(x=>x.key!==step.key)
}
function saveSettings(){
  try{
    const v=settings.value!.launchOptions()
    Object.assign(editStep.value!,{profile:v.profile,profileRevision:v.profileRevision,stepOverrides:v.overrides})
    editStep.value=undefined
  }catch(e){s.error=(e as Error).message}
}
function save(){
  void act(async()=>{
    if(!valid.value)throw Error('请检查能力和步骤来源')
    await s.request('workflows','POST',draft.value)
    draft.value=undefined;await load()
  })
}
function drop(p:Plan){
  if(confirm('删除工作流「'+p.name+'」？已有任务和收藏将保留。'))
    void act(async()=>{await s.request('workflows/'+p.id+'/delete','POST',{revision:p.revision});await load()})
}
function run(){
  const p=launch.value!
  void act(async()=>{
    await s.request('workflows/'+p.id+'/run','POST',{revision:p.revision,value:parameter.value})
    launch.value=undefined;parameter.value='';s.page='tasks'
  })
}
</script>

<template>
<div class="flows">
  <header>
    <div><h1>{{draft?(draft.id?'编辑工作流':'新建工作流'):'工作流'}}</h1><p>{{s.book?.Name}} · 按顺序调用插件，结果可传给后续步骤。</p></div>
    <button v-if="!draft" class="primary" :disabled="!all.length||busy" @click="edit()"><Plus/>新建工作流</button>
    <button v-else :disabled="busy" @click="draft=undefined">取消</button>
  </header>
  <template v-if="!draft&&ready">
    <section v-if="!plans.length" class="panel empty">
      <Workflow/><h2>{{all.length?'从第一个步骤开始':'还没有可用能力'}}</h2>
      <p>{{all.length?'例如，先搜索收藏，再根据匹配数量决定是否执行下一步。':'安装「收藏统计」等提供单次能力的插件后，即可创建工作流。'}}</p>
      <button v-if="!all.length" @click="s.page='plugins'">前往插件管理</button>
    </section>
    <article class="panel" v-for="p in plans" :key="p.id">
      <div class="line wrap"><h2 class="grow">{{p.name}}</h2><span class="badge">{{p.steps.length}} 步</span></div>
      <div class="line wrap route">
        <template v-for="(step,i) in p.steps" :key="step.key">
          <ChevronRight v-if="i"/><span><GitBranch v-if="step.when"/>{{title(step)}}</span>
        </template>
      </div>
      <p class="warn" v-if="p.steps.some(x=>!available(x))">插件或授权已变更，请编辑并重新选择能力。</p>
      <div class="line wrap">
        <button class="primary" :disabled="busy||p.steps.some(x=>!available(x))" @click="parameter='';launch=p"><Play/>运行</button>
        <button @click="edit(p)">编辑</button><button @click="edit(p,true)"><Copy/>复制</button>
        <button class="plain danger" :disabled="busy" @click="drop(p)">删除</button>
      </div>
    </article>
  </template>
  <form v-if="draft" @submit.prevent="save">
    <label>工作流名称<input required maxlength="80" v-model.trim="draft.name" placeholder="例如，查重后检查字段"></label>
    <div class="steps">
      <article v-for="(step,i) in draft.steps" :key="step.key" class="panel node" :data-step="i+1">
        <div class="line wrap">
          <b class="num">{{i+1}}</b><b class="grow">{{title(step)}}</b>
          <button type="button" class="plain" aria-label="上移" :disabled="i===0" @click="move(i,i-1)"><ArrowUp/></button>
          <button type="button" class="plain" aria-label="下移" :disabled="i===draft.steps.length-1" @click="move(i,i+1)"><ArrowDown/></button>
          <button type="button" class="plain danger" aria-label="移除步骤" @click="remove(step)"><Trash2/></button>
        </div>
        <label>插件能力
          <select aria-label="插件能力" required :value="available(step)?step.plugin+'/'+step.capability:''" @change="change(step,($event.target as HTMLSelectElement).value)">
            <option value="" disabled>授权已变化，请重新选择</option>
            <option v-for="p in all" :key="key(p)" :value="key(p)">{{p.provider}} · {{p.name}}</option>
          </select>
        </label>
        <div class="grid" v-if="step.input.source!=='none'">
          <label>输入来源
            <select aria-label="输入来源" :value="step.input.source" @change="step.input={source:($event.target as HTMLSelectElement).value}">
              <option value="run">运行时输入</option><option value="fixed">固定值</option>
              <option v-for="(prev,j) in draft.steps.slice(0,i)" :key="prev.key" :value="prev.key">{{j+1}} · {{title(prev)}}</option>
            </select>
          </label>
          <label v-if="step.input.source==='fixed'">固定值<input required v-model="step.input.value"></label>
          <label v-else-if="step.input.source!=='run'">结果字段<input required v-model.trim="step.input.field" placeholder="items.0.name"></label>
        </div>
        <small>输出类型 · {{find(step)?.output}} {{find(step)?.hosts?.join('、')}}</small>
        <div v-if="step.when" class="branch">
          <div class="line"><GitBranch/><b class="grow">满足条件才执行</b>
            <button type="button" class="plain" @click="delete step.when">移除条件</button></div>
          <div class="grid">
            <label>来源步骤<select v-model="step.when.source" aria-label="来源步骤">
              <option v-for="(prev,j) in draft.steps.slice(0,i)" :key="prev.key" :value="prev.key">{{j+1}} · {{title(prev)}}</option>
            </select></label>
            <label>条件字段<input required v-model.trim="step.when.field" placeholder="total"></label>
            <label>判断方式<select v-model="step.when.op" aria-label="判断方式">
              <option value="gt">大于</option><option value="lt">小于</option><option value="eq">等于</option><option value="ne">不等于</option>
              <option value="exists">存在</option><option value="missing">不存在</option>
            </select></label>
            <label v-if="!['exists','missing'].includes(step.when.op)">比较值<input v-model="step.when.value"></label>
          </div>
          <small>条件不满足时跳过本步。用 items.0.name 读取第一条结果的名称。</small>
        </div>
        <div class="line wrap">
          <button v-if="i&&!step.when" type="button" class="plain" @click="branch(step,i)"><GitBranch/>添加条件</button>
          <button v-if="forms[step.plugin]&&available(step)" type="button" @click="editStep=step"><SlidersHorizontal/>步骤参数</button>
          <label class="check"><input type="checkbox" v-model="step.confirm">执行前确认</label>
        </div>
      </article>
    </div>
    <footer class="wrap">
      <button type="button" :disabled="!all.length||draft.steps.length>=16" @click="add"><Plus/>添加步骤</button>
      <button class="primary" :disabled="busy||!valid">保存工作流</button>
    </footer>
  </form>
  <div class="veil" v-if="editStep">
    <section class="sheet" role="dialog">
      <h2>{{title(editStep)}} · 步骤参数</h2>
      <PluginSettings ref="settings" :plugin="editStep.plugin" :fingerprint="editStep.fingerprint" :schema="forms[editStep.plugin]" :step="editStep" :manage="false"/>
      <footer><button @click="editStep=undefined">取消</button><button class="primary" @click="saveSettings">应用参数</button></footer>
    </section>
  </div>
  <div class="veil" v-if="launch">
    <form role="dialog" class="sheet" @submit.prevent="run">
      <h2>运行 · {{launch.name}}</h2>
      <ol><li v-for="step in launch.steps" :key="step.key">{{find(step)?.provider}} · {{title(step)}} {{step.when?'（有条件）':''}}{{step.confirm?'（需确认）':''}}</li></ol>
      <label v-if="launch.steps.some(x=>x.input.source==='run')">运行输入<input required v-model.trim="parameter" maxlength="8192"></label>
      <p>将按顺序运行已授权的本机脚本。请核对插件和参数。任务中心会保留各步输出，取消不会撤销已写入的数据。</p>
      <footer><button type="button" :disabled="busy" @click="launch=undefined">取消</button><button class="primary" :disabled="busy">确认运行</button></footer>
    </form>
  </div>
</div>
</template>
<style scoped>
.flows{max-width:860px;margin:auto}
.empty{text-align:center;padding:60px 20px}
.empty>svg{width:38px;height:38px;color:var(--green);margin-bottom:16px}
.empty p{margin:12px auto 20px}
article{margin:16px 0}
.route{margin:18px 0;color:var(--green)}
.route span,.num{display:inline-flex;align-items:center;gap:6px;padding:6px 10px;border-radius:8px;background:var(--soft);font-size:13px}
.num{background:var(--green);color:white;justify-content:center;width:30px;height:30px;border-radius:50%}
.steps{padding-left:24px;border-left:2px solid #c8dfda;margin-left:12px}
.node{position:relative}
.node:before{content:"";position:absolute;top:38px;width:24px;height:2px;left:-25px;background:#c8dfda}
.grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 16px}
.grid label{margin:7px 0}
.branch{background:#f2f7f5;border:1px solid #d6e9e2;border-radius:12px;padding:12px 16px;margin-top:15px}
.warn{color:#96461c}
.grow,select{min-width:0;overflow-wrap:anywhere}
.flows>form>footer{background:#f6f7f8;position:sticky;bottom:0;padding:14px 0}
@media(max-width:650px){.grid{grid-template-columns:minmax(0,1fr)}.steps{padding:0;border:0;margin:0}.node:before{display:none}.node .line{gap:4px}}
</style>