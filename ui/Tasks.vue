<script setup lang="ts">
import {ref,computed,onMounted,onUnmounted} from 'vue'
import {ListChecks,Pause,Play,Square,RotateCcw} from 'lucide-vue-next'
import {useStore} from './store'
const s=useStore()
const states={review:'等待确认',running:'运行中',pausing:'等待暂停',paused:'已暂停',completed:'已完成',failed:'失败',cancelled:'已取消',interrupted:'意外中断'}
const stepNames:Record<string,string>={pending:'待执行',review:'待确认',skipped:'已跳过',running:'运行中',completed:'已完成',failed:'失败',cancelled:'已取消'}
interface Task{workflow?:string;trace?:{name:string;status:string;task?:string}[];capability?:string;output?:string;result?:Record<string,unknown>;scan?:{path:string;watch:boolean;progress?:{name:string;state:string;message:string}[]};id:string;plugin:string;name:string;version:string;started:string;ended?:string;status:keyof typeof states;done:number;total:number;message:string;cooperative:boolean;retryOf?:string}
const tasks=ref<Task[]>([]),busy=ref(false),tab=ref('全部')
function items(t:Task):{id:string;name:string}[]{
  const rows=t.result?.items
  if(t.output!=='items'||!Array.isArray(rows))return []
  return rows.filter(row=>row&&typeof row.id==='string'&&/^[a-zA-Z0-9]{1,128}$/.test(row.id)&&typeof row.name==='string').slice(0,50)
}
function openItem(id:string){
  void s.run(async()=>{s.page='items';await s.show(id)})
}
function active(t:Task){return ['review','running','pausing','paused'].includes(t.status)}
function failed(t:Task){return ['failed','interrupted'].includes(t.status)}
const groups=computed(()=>[
  {name:'全部',rows:tasks.value},{name:'进行中',rows:tasks.value.filter(active)},
  {name:'需处理',rows:tasks.value.filter(failed)},{name:'已结束',rows:tasks.value.filter(t=>!active(t))}
])
const rows=computed(()=>groups.value.find(g=>g.name===tab.value)!.rows)
let seq=0,timer=0
async function refresh(){
  const id=++seq
  try{const next=await s.request('tasks');if(seq===id)tasks.value=next}
  catch(e){if(id===seq)s.error=(e as Error).message}
}
async function action(t:Task,op:string,plan?:number){
  if(busy.value)return
  if(op==='retry'&&!confirm('将从头运行「'+t.name+'」，可能重复写入。仅在信任此脚本并确认可重复执行时继续。'))return
  if(op==='cancel'&&!confirm('取消「'+t.name+'」并结束进程？已经保存的更改会保留。'))return
  busy.value=true
  try{await s.request('tasks/'+t.id+'/'+op,'POST',{plan});if(op==='retry')tab.value='全部'}
  catch(e){s.error=(e as Error).message}
  finally{busy.value=false;await refresh()}
}
onMounted(()=>{void refresh();timer=window.setInterval(()=>{if(!document.hidden&&!busy.value)void refresh()},1500)})
onUnmounted(()=>{seq++;window.clearInterval(timer)})
</script>
<template>
<header>
  <div><h1>任务中心</h1><p>{{s.book?.Name}} · 保留最近 100 条历史记录</p></div>
  <button @click="s.page='plugins'">插件管理</button>
</header>
<div class="filters">
  <button v-for="g in groups" :key="g.name" :class="{active:tab===g.name}" @click="tab=g.name">{{g.name}} <small>{{g.rows.length}}</small></button>
</div>
<p v-if="tasks.some(active)">离开此页不会影响任务。锁定或关闭启动任务的会话会取消任务。</p>
<div class="panel empty" v-if="!rows.length"><ListChecks/><h3>{{tasks.length?'没有符合条件的任务':'还没有任务'}}</h3><p v-if="!tasks.length">在插件管理中启用插件，即可在这里查看进度。</p></div>
<article :data-workflow="t.workflow" :id="'task-'+t.id" v-for="t in rows" :key="t.id" class="panel">
  <div class="title"><b>{{t.name}}</b><small>v{{t.version}} {{t.retryOf?'· 重试':''}}</small><span class="grow"></span>
    <span class="badge" :class="{failed:failed(t),quiet:!active(t)&&!failed(t)}">{{states[t.status]}}</span></div>
  <ol v-if="t.workflow" class="trace">
    <li v-for="(step,i) in t.trace" :key="i">
      <a v-if="step.task&&rows.some(row=>row.id===step.task)" :href="'#task-'+step.task">{{i+1}} · {{step.name}}</a>
      <span v-else>{{i+1}} · {{step.name}}</span>
      <small>{{t.status==='interrupted'&&step.status==='running'?'已中断':stepNames[step.status]}}</small>
    </li>
  </ol>
  <small v-if="t.capability">{{t.capability}} · {{t.output}}</small>
  <section class="outcome" v-if="t.result">
    <b v-if="typeof t.result.total==='number'">共 {{t.result.total}} 条</b>
    <button class="plain" v-for="row in items(t)" :key="row.id" @click="openItem(row.id)">{{row.name}}</button>
    <details :open="!items(t).length&&typeof t.result.total!=='number'"><summary>查看返回数据</summary><pre>{{JSON.stringify(t.result,null,2)}}</pre></details>
  </section>
  <small v-if="t.scan">{{t.scan.path}} {{t.scan.watch?' · 持续检查':''}}</small>
  <ol v-if="t.scan?.progress" class="trace">
        <li v-for="(job,i) in t.scan.progress" :key="i">
          <b>{{job.name}}</b> · {{stepNames[job.state]||'已确认'}} · {{job.message}}
          <button v-if="job.state==='review'&&t.status==='running'" :disabled="busy" @click="action(t,'confirm-plan',i+1)">确认此方案</button>
        </li>
      </ol>
      <p v-if="t.message">{{t.message}}</p>
  <div v-if="t.total" class="meter"><progress :value="t.done" :max="t.total"></progress><small>{{t.done}} / {{t.total}}</small></div>
  <small v-else-if="t.done">已处理 {{t.done}} 项</small>
  <div class="controls">
    <small class="grow">{{new Date(t.started).toLocaleString('zh-CN')}}<template v-if="t.ended"> · 耗时 {{Math.max(1,Math.round((Date.parse(t.ended)-Date.parse(t.started))/1000))}} 秒</template></small>
    <template v-if="active(t)">
      <button v-if="t.status==='review'" class="primary" :disabled="busy" @click="action(t,'confirm')">{{t.workflow?'确认执行':'确认导入'}}</button>
      <button v-else-if="t.status!=='running'" :disabled="busy" @click="action(t,'resume')"><Play/>继续</button>
      <button v-else-if="t.cooperative" :disabled="busy" @click="action(t,'pause')"><Pause/>{{t.workflow?'本步结束后暂停':'暂停'}}</button>
      <button class="danger" :disabled="busy" @click="action(t,'cancel')"><Square/>取消任务</button>
    </template>
    <button v-else-if="t.workflow" @click="s.page='workflows'">返回工作流</button>
    <button v-else-if="t.status==='completed'&&t.scan" @click="s.run(async()=>{s.term='';s.filter='';await s.refresh();s.page='items'})">查看收藏</button>
    <button v-else-if="t.capability&&t.status!=='completed'" @click="s.page='plugins'">返回插件管理</button>
    <button v-else-if="t.status!=='completed'" :disabled="busy" @click="action(t,'retry')"><RotateCcw/>重新运行</button>
  </div>
</article>
</template>
<style scoped>
.trace{background:var(--soft);border-radius:10px;padding:12px 16px;margin:14px 0}
.trace li{display:flex;justify-content:space-between;gap:10px;align-items:center;font-size:14px;margin:5px 0}
.trace a{color:var(--green)}.trace small{flex:none}
article:target{outline:2px solid var(--green);scroll-margin:20px}
.outcome{background:#f4f8f7;padding:14px;border-radius:10px;margin-top:12px;display:grid;gap:6px;grid-template-columns:minmax(0,1fr)}
.outcome button{justify-content:flex-start;text-align:left;white-space:normal;overflow-wrap:anywhere}
.outcome summary{cursor:pointer;font-size:13px;color:var(--green)}
.outcome pre{font-size:12px;white-space:pre-wrap;max-height:260px;overflow:auto}
.filters,.controls,.title,.meter{display:flex;gap:9px;align-items:center;flex-wrap:wrap}
.filters{gap:4px;margin-bottom:18px}.filters button{border:0;padding:7px 9px;background:none}
.filters .active{background:var(--soft);color:var(--green)}
article,.empty{margin-top:12px;overflow-wrap:anywhere}.empty{text-align:center;padding:58px 10px}
.empty svg{width:36px;height:36px;color:var(--green)}
.controls,.meter,article p{margin-top:14px}.controls{border-top:1px solid var(--edge);padding-top:12px}
progress{flex:1;min-width:0;height:10px;accent-color:var(--green)}
.failed{background:#ffede8;color:#a93e22}.quiet{background:#eff2f5;color:var(--muted)}
</style>
