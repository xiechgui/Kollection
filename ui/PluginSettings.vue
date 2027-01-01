<script setup lang="ts">
import {ref,computed,onMounted} from 'vue'
import {useStore} from './store'
import {RotateCcw,Copy,Trash2} from 'lucide-vue-next'

interface Field {
  key:string; label:string; help?:string
  type:'text'|'path'|'boolean'|'enum'|'integer'|'password'
  default?:string|boolean|number; options?:string[]; min?:number; max?:number; required?:boolean
}
export interface Definition {version:number;groups:{name:string;fields:Field[]}[]}
type Values=Record<string,string|number|boolean|null>
interface Profile {name:string;id:string;revision:number;values:Values;configured:string[];outdated:boolean}
const props=defineProps<{schema:Definition;plugin:string;fingerprint:string;manage:boolean;step?:{profile?:string;profileRevision?:number;stepOverrides?:Values}}>()
const emit=defineEmits<{close:[]}>()
const s=useStore(),url='plugins/'+props.plugin+'/profiles'
const list=ref<Profile[]>([]),id=ref(''),name=ref(''),draft=ref<Values>({})
const current=computed(()=>list.value.find(p=>p.id===id.value))
const busy=ref(true),error=ref(''),notice=ref('')
const fields=props.schema.groups.flatMap(g=>g.fields)
function baseline(f:Field){
  return current.value?.values[f.key]??f.default
}
function configured(f:Field){
  return current.value?.configured.includes(f.key)&&draft.value[f.key]!==null
}
function reset(defaults=false){
  draft.value={}
  for(const f of fields){
    if(f.type==='password')continue
    const v=defaults?f.default:baseline(f)
    if(v!==undefined)draft.value[f.key]=v
  }
  notice.value='';error.value=''
}
function select(next:string){
  id.value=next
  name.value=current.value?.name||''
  reset()
}
function duplicate(){
  const copy=name.value.slice(0,58)+' 副本'
  id.value='';name.value=copy
  for(const f of fields)if(f.type==='password')delete draft.value[f.key]
  notice.value='已复制普通参数。密钥需要重新填写。'
}
function values(onlyChanges:boolean){
  if(busy.value||current.value?.outdated)throw Error('请重新选择配置')
  const data:Values={}
  for(const f of fields){
    let v=draft.value[f.key]
    if(f.type==='password'){
      if(!v&&f.required&&!configured(f))throw Error('请先在插件设置中填写「'+f.label+'」')
      if(!onlyChanges&&(v||v===null))data[f.key]=v
      continue
    }
    if(typeof v==='string'&&f.type==='path')v=v.trim()
    if(v===undefined||v===''||v===null){
      if(f.required)throw Error('请填写「'+f.label+'」')
      if(f.type!=='text'&&f.type!=='path')continue
    }
    if(f.type==='integer'&&(typeof v!=='number'||!Number.isSafeInteger(v)||(f.min!=null&&v<f.min)||(f.max!=null&&v>f.max)))throw Error('请检查「'+f.label+'」的整数范围')
    if(v!==undefined&&(!onlyChanges||v!==baseline(f)))data[f.key]=v
  }
  return data
}
function launchOptions(){
  return {profile:id.value,profileRevision:current.value?.revision||0,overrides:values(true)}
}
defineExpose({launchOptions})
async function load(next=''){
  list.value=await s.request(url)
  select(list.value.some(p=>p.id===next)?next:'')
}
async function update(op:'save'|'delete'){
  if(busy.value)return
  if(op==='delete'&&!confirm('删除「'+name.value+'」及其中的密钥？已启动的任务继续使用原参数。'))return
  error.value='';notice.value=''
  try{
    const body={op,fingerprint:props.fingerprint,id:id.value,revision:current.value?.revision||0,
      name:name.value.trim(),values:op==='save'?values(false):undefined}
    busy.value=true
    const result=await s.request(url,'POST',body)
    await load(result.id)
    notice.value=op==='save'?'配置已保存，下一次运行时生效。':'配置已删除。'
  }catch(e){error.value=(e as Error).message}finally{busy.value=false}
}
onMounted(async()=>{
  try{
    await load(props.step?.profile)
    if(props.step){
      if((props.step.profile||'')!==id.value||(props.step.profileRevision||0)!==(current.value?.revision||0)){
        error.value='所选方案已变更，请重新核对本步骤的设置'
      }else Object.assign(draft.value,props.step.stepOverrides||{})
    }
  }catch(e){error.value=(e as Error).message}finally{busy.value=false}
})
</script>

<template>
<div class="settings">
  <label>配置方案
    <select aria-label="配置方案" :disabled="busy" :value="id" @change="select(($event.target as HTMLSelectElement).value)">
      <option value="">{{manage?'＋ 新建配置':'使用插件默认值'}}</option>
      <option v-for="p in list" :key="p.id" :value="p.id" :disabled="!manage&&p.outdated">{{p.name}}{{p.outdated?'（声明已变更）':''}}</option>
    </select>
  </label>
  <p v-if="!manage">{{step?'仅覆盖此步骤的参数，不会修改原配置。':'以下修改仅用于本次运行。'}}</p>
  <p v-if="current?.outdated" role="alert">插件的设置声明已变更。请新建配置，或删除这份旧配置。</p>
  <form v-if="manage" id="profile-form" @submit.prevent="update('save')">
    <label v-if="!current?.outdated">配置名称<input aria-label="配置名称" v-model.trim="name" placeholder="例如，每周归档" maxlength="64" required></label>
  </form>
  <template v-if="!current?.outdated&&!busy">
    <section v-for="group in schema.groups" :key="group.name">
      <h3>{{group.name}}</h3>
      <div v-for="f in group.fields" :key="f.key" class="setting">
        <label v-if="f.type==='boolean'" class="check">
          <input type="checkbox" v-model="draft[f.key]">{{f.label}}
        </label>
        <template v-else-if="f.type==='password'">
          <label v-if="manage">{{f.label}}
            <input type="password" :aria-label="f.label" autocomplete="new-password" v-model="draft[f.key]" :placeholder="configured(f)?'已设置，留空保留':'输入密钥'">
          </label>
          <span v-else>{{f.label}} · {{configured(f)?'已设置':'未设置'}}</span>
          <button v-if="manage&&configured(f)" type="button" class="plain danger" @click="draft[f.key]=null">清除密钥</button>
          <small v-if="manage">密钥由当前 Windows 账户保护，运行时会提供给此插件。</small>
        </template>
        <label v-else>{{f.label}}{{f.required?' *':''}}
          <select v-if="f.type==='enum'" :aria-label="f.label" v-model="draft[f.key]">
            <option :value="undefined" disabled>请选择</option>
            <option v-for="o in f.options" :key="o">{{o}}</option>
          </select>
          <input v-else-if="f.type==='integer'" :aria-label="f.label" v-model.number="draft[f.key]" type="number" :min="f.min" :max="f.max" step="1">
          <input v-else :aria-label="f.label" v-model="draft[f.key]" :placeholder="f.type==='path'?'D:/收藏/…':''">
        </label>
        <small v-if="f.help">{{f.help}}</small>
      </div>
    </section>
    <div class="tools">
      <button type="button" class="plain" @click="reset(manage)"><RotateCcw/>{{manage?'恢复默认参数':'撤销本次修改'}}</button>
      <button v-if="manage&&current" type="button" class="plain" @click="duplicate"><Copy/>另存为</button>
    </div>
  </template>
  <p v-if="error" role="alert">{{error}}</p>
  <p v-if="notice" role="status">{{notice}}</p>
  <footer v-if="manage">
    <button v-if="current" class="plain danger" :disabled="busy" @click="update('delete')"><Trash2/>删除</button>
    <button :disabled="busy" @click="emit('close')">关闭</button>
    <button v-if="!current?.outdated" class="primary" form="profile-form" :disabled="busy">保存配置</button>
  </footer>
</div>
</template>

<style scoped>
.settings section{background:#f5f8f7;border:1px solid var(--edge);border-radius:12px;padding:16px;margin:14px 0}
.setting{margin-top:13px}
.setting label{margin:0}
.settings small{display:block;line-height:1.6;margin-top:5px}
h3{font-size:14px;margin:0;color:var(--green)}
.tools,footer{display:flex;gap:6px;flex-wrap:wrap}
.tools button{font-size:13px;padding:6px}
[role=alert]{color:#9c321b}
[role=status]{color:var(--green)}
footer{position:sticky;bottom:-28px;background:white;padding:12px 0}
footer .danger{margin-right:auto}
@media(max-width:800px){footer{bottom:-17px}}
</style>