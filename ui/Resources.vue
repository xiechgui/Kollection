<script setup lang="ts">
import {ref,onMounted,onUnmounted} from 'vue'
import {Paperclip,Link2,Folder,Image,Download,Copy,Trash2,Pencil,ExternalLink,X} from 'lucide-vue-next'
import {useStore,type Item} from './store'
const s=useStore()
const props=defineProps<{item:Item}>()
interface Resource{id:string;name:string;kind:'local'|'web'|'attachment';locator:string;mime:string;size:number;image:boolean;cover:boolean}
const resources=ref<Resource[]>([]),ready=ref(false),fileInput=ref<HTMLInputElement>()
const mode=ref(''),name=ref(''),locator=ref(''),copied=ref('')
const preview=ref<Resource>(),objectURL=ref(''),content=ref('')
let live=true,serial=0
function reset(){
  serial++
  if(objectURL.value)URL.revokeObjectURL(objectURL.value)
  objectURL.value='';content.value='';preview.value=undefined
}
async function list(){
  const data=await s.request('resources/'+props.item.id)
  if(!live)return
  resources.value=data.resources
  ready.value=data.revision===props.item.revision
  if(!ready.value)s.stale=true
}
onMounted(()=>{list().catch(e=>{if(live)s.error=e.message})})
onUnmounted(()=>{live=false;reset()})
function form(kind=''){mode.value=mode.value===kind?'':kind;name.value='';locator.value=''}
function mutate(action:()=>Promise<unknown>){
  if(!ready.value)return
  void s.run(async()=>{
    const id=props.item.id
    await action()
    form();reset();ready.value=false
    if(live&&s.detail?.id===id){await s.show(id);await list()}
    await s.refresh()
  })
}
function link(){
  mutate(()=>s.request('resources/'+props.item.id,'POST',{kind:mode.value,name:name.value,locator:locator.value},props.item.revision))
}
function upload(){
  const file=fileInput.value?.files?.[0]
  if(!file)return
  fileInput.value!.value=''
  if(!file.size||file.size>16*1024*1024){s.error='请选择非空且不超过 16 MiB 的文件。大文件建议记录本地路径。';return}
  mutate(()=>s.attachment(props.item.id,file,props.item.revision))
}
function patch(r:Resource,data:object){
  mutate(()=>s.request('resources/'+props.item.id+'/'+r.id,'PATCH',data,props.item.revision))
}
function rename(r:Resource){
  const name=prompt('资源名称',r.name)?.trim()
  if(name&&name!==r.name)patch(r,{name})
}
function remove(r:Resource){
  if(confirm(r.kind==='attachment'?'永久删除库中的附件「'+r.name+'」？':'移除「'+r.name+'」记录？原文件和网页不受影响。'))
    mutate(()=>s.request('resources/'+props.item.id+'/'+r.id,'DELETE',undefined,props.item.revision))
}
function viewable(r:Resource){return r.image||/^(video\/|audio\/|text\/plain|image\/webp)/.test(r.mime)}
async function view(r:Resource,save=false){
  if(!save){reset();preview.value=r}
  const n=serial
  try{
    const blob=await s.attachment(r.id+'/content')
    if(!live||n!==serial)return
    if(save){
      const a=document.createElement('a')
      a.download=r.name;a.href=URL.createObjectURL(blob);a.click()
      setTimeout(()=>URL.revokeObjectURL(a.href),1000)
    }else if(r.mime.startsWith('text/')){
      const text=await blob.slice(0,131072).text()
      if(n===serial)content.value=text+(blob.size>131072?'\n… 仅显示前 128 KiB':'')
    }else objectURL.value=URL.createObjectURL(blob)
  }catch(e){if(live&&n===serial){reset();s.error=(e as Error).message}}
}
async function copy(r:Resource){
  try{await navigator.clipboard.writeText(r.locator);copied.value=r.id}
  catch{s.error='无法访问剪贴板，请手动复制路径'}
}
</script>
<template>
<section class="assets">
  <div class="bar">
    <h3 class="grow">资源 <small>{{resources.length}}</small></h3>
    <button :disabled="!ready||s.busy" @click="form('local')"><Folder/>本地路径</button>
    <button :disabled="!ready||s.busy" @click="form('web')"><Link2/>网页</button>
    <button :disabled="!ready||s.busy" @click="fileInput?.click()"><Paperclip/>添加附件</button>
    <input ref="fileInput" hidden type="file" aria-label="选择附件" @change="upload">
  </div>
  <small>路径和网址只保存地址。附件随库保存，单个最大 16 MiB。JPG、PNG、GIF 图片可设为封面。</small>
  <form v-if="mode" @submit.prevent="link">
    <label>{{mode==='local'?'文件绝对路径':'网页地址'}}<input required v-model="locator" :type="mode==='local'?'text':'url'" :placeholder="mode==='local'?'D:/收藏/文件名':'https://'" maxlength="8192"></label>
    <label>资源名称（可选）<input v-model="name" maxlength="255"></label>
    <div class="bar"><button type="button" @click="form()">取消</button><button class="primary" :disabled="s.busy||!ready">保存资源</button></div>
  </form>
  <article v-for="r in resources" :key="r.id">
    <div class="bar">
      <span class="badge">{{r.cover?'封面':r.kind==='web'?'网页':r.kind==='local'?'本地':'附件'}}</span>
      <b class="grow">{{r.name}}</b><small v-if="r.size">{{(r.size/1024).toFixed(1)}} KiB</small>
    </div>
    <small v-if="r.locator">{{r.locator}}</small>
    <div class="bar buttons">
      <a v-if="r.kind==='web'" :href="r.locator" rel="noopener noreferrer" target="_blank" class="accent">打开网页 <ExternalLink/></a>
      <button v-if="r.kind==='local'" class="link" @click="copy(r)"><Copy/>{{copied===r.id?'已复制':'复制路径'}}</button>
      <template v-if="r.kind==='attachment'">
        <button v-if="viewable(r)" class="link" @click="view(r)">预览</button>
        <button class="link" @click="view(r,true)"><Download/>下载</button>
        <button class="link" v-if="r.image" :disabled="s.busy||!ready" @click="patch(r,{cover:!r.cover})"><Image/>{{r.cover?'取消封面':'设为封面'}}</button>
      </template>
      <span class="grow"></span>
      <button class="plain" aria-label="重命名资源" :disabled="s.busy||!ready" @click="rename(r)"><Pencil/></button>
      <button class="plain danger" aria-label="移除资源" :disabled="s.busy||!ready" @click="remove(r)"><Trash2/></button>
    </div>
    <div class="preview" v-if="preview?.id===r.id">
      <button class="plain" aria-label="关闭预览" @click="reset"><X/></button>
      <pre v-if="content">{{content}}</pre>
      <template v-else-if="objectURL">
        <audio v-if="r.mime.startsWith('audio/')" controls :src="objectURL"/>
        <video v-else-if="r.mime.startsWith('video/')" controls :src="objectURL"/>
        <img v-else :src="objectURL" :alt="r.name">
      </template>
      <small v-else>正在读取…</small>
    </div>
  </article>
</section>
</template>
<style scoped>
.assets{margin-top:22px;border-top:1px solid var(--edge);padding-top:14px}
.bar{display:flex;align-items:center;gap:7px;flex-wrap:wrap;margin:7px 0}
h3{margin:0}h3 small{display:inline}
.bar button{font-size:13px;padding:6px 8px}
.bar input[hidden]{display:none}
form,article{margin-top:13px;padding:10px 14px;background:#f5f8f8;border-radius:12px}
.bar b{overflow-wrap:anywhere;min-width:100px}.buttons{margin-bottom:0;gap:3px}
a{font-size:13px;text-decoration:none;display:inline-flex;align-items:center;gap:5px}
.preview{position:relative;background:white;padding:34px 8px 10px;border-radius:10px}
.preview button{position:absolute;right:3px;top:2px}
img,video,audio{display:block;max-width:100%;max-height:45vh;margin:auto}
pre{white-space:pre-wrap;overflow-wrap:anywhere;max-height:40vh;overflow:auto}
</style>
