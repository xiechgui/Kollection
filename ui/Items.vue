<script setup lang="ts">
import {ref,computed} from 'vue'
import {Plus,Search,Bookmark,Pencil,Trash2,X,ArrowUpRight,CornerDownRight} from 'lucide-vue-next'
import {useStore,type Item,type Field,type Value} from './store'
import Resources from './Resources.vue'
import Editor from './Editor.vue'
const s=useStore()
const editing=ref(false),original=ref<Item>()
const item=computed(()=>s.detail)
const filtered=computed(()=>s.state.items)
const incoming=computed(()=>(item.value?.incoming||[]).flatMap(link=>{
  const p=s.state.properties.find(p=>p.id===link.property)
  return p?[{p,source:link,v:{target:link.id,text:'',extras:link.extras}}]:[]
}))
function show(id:string){s.show(id).catch(e=>s.error=e.message)}
function edit(i?:Item){original.value=i;editing.value=true;s.error=''}
function remove(i:Item){
  if(confirm('永久删除「'+i.name+'」及其库内附件？此操作无法撤销。'))s.run(async()=>{
    await s.update({op:'deleteItem',id:i.id,revision:i.revision});show('')
  })
}
const copied=ref('')
async function copyPath(path:string){
  try{await navigator.clipboard.writeText(path);copied.value=path}
  catch{s.error='请手动复制上方路径'}
}
function canOpen(path:string){
  return /^[a-z]:\\/i.test(path)&&/\.(png|jpe?g|webp|gif|bmp|mp4|m4v|mkv|avi|mov|webm|wmv|flv|ts|m2ts|mpg|mpeg|mp3|flac|wav|ogg|m4a|txt|pdf)$/i.test(path)
}
function locationState(path:string){
  for(const entry of item.value?.values[s.fileTags.locations]||[]){
    try{const loc=JSON.parse(entry.text);if(loc.path===path)return loc.state}catch{}
  }
}
function openFile(path:string){
  void s.run(async()=>{await s.request('files/open','POST',{id:item.value?.id,path})})
}
function notes(p:Field,v:Value){return v.extras.map((x,k)=>x?p.extras[k]+' · '+x:'').filter(Boolean).join('  /  ')}
</script>
<template>
<header><div><h1>全部收藏</h1><p>{{s.book?.Name}} · {{s.total}} 个对象</p></div>
  <button class="primary" @click="edit()"><Plus/>新建收藏</button>
</header>
<div class="tools" style="flex-wrap:wrap">
  <div class="search" style="min-width:min(260px,100%)"><Search/><input type="search" placeholder="搜索名称、标签或属性值" v-model="s.term"></div>
  <select style="flex:1;min-width:110px" aria-label="排序" v-model="s.sort"><option value="updatedAt">最近更新</option><option value="createdAt">最近创建</option><option value="name">按名称</option></select>
  <select style="flex:1;min-width:110px" aria-label="按标签筛选" v-model="s.filter"><option value="">全部对象</option><option v-for="v in s.views" :key="v.id" :value="v.id">{{v.name}}</option><option value="-">无标签</option>
    <option v-for="t in s.tree" :value="t.id">{{s.path(t.id)}}</option>
  </select>
  <button :disabled="s.preferred===s.filter" @click="s.run(s.setDefault)">{{s.preferred===s.filter?'默认视图':'设为默认'}}</button>
</div>
<section class="panel list" v-if="filtered.length">
  <button class="record" v-for="i in filtered" :key="i.id" @click="show(i.id)">
    <img v-if="i.cover" class="cover" :src="'data:image/jpeg;base64,'+i.cover" alt="" loading="lazy"><i v-else><Bookmark/></i><div class="grow"><b>{{i.name}}</b><small>{{new Date(i.updatedAt).toLocaleDateString()}} 更新</small></div>
    <div class="chips"><span class="badge" v-for="t in i.tags" :key="t">{{s.tags.get(t)?.name}}</span></div><ArrowUpRight/>
  </button>
  <button v-if="s.next" :disabled="s.busy" @click="s.run(()=>s.browse(true))">加载更多 · {{filtered.length}} / {{s.total}}</button>
</section>
<div v-else class="welcome">
  <i><Bookmark/></i><h2>{{s.state.total?'没有匹配的收藏':'收藏你感兴趣的事物'}}</h2>
  <p>{{s.state.total?'试试其他关键词或标签。':'只填名称就能保存，以后可以随时补充标签和属性。'}}</p>
  <button v-if="s.state.total" @click="s.term='';s.filter=''">清空筛选</button>
  <button v-else @click="edit()">添加第一条收藏</button>
</div>
<Editor v-if="editing" :original="original" @close="editing=false" @saved="id=>{editing=false;show(id);s.term='';s.filter=''}"/>
<div class="veil" v-else-if="item" @click.self="show('')" @keydown.esc="show('')">
  <section class="sheet wide" role="dialog" aria-label="收藏详情">
    <div class="line"><h2 class="grow">{{item.name}}</h2><button class="plain" aria-label="关闭" @click="show('')"><X/></button></div>
    <img v-if="item.cover" class="detailCover" :src="'data:image/jpeg;base64,'+item.cover" alt="收藏封面">
    <div class="chips"><span v-for="t in item.tags" class="badge">{{s.path(t)}}</span></div>
    <template v-for="p in s.fields(item.tags)" :key="p.id">
      <div v-if="item.values[p.id]?.length&&p.id!==s.fileTags.locations&&p.id!==s.fileTags.pending" class="row">
        <small>{{s.path(p.owner)}} · {{p.name}}</small>
        <div v-for="v in item.values[p.id]">
          <button class="link" v-if="v.target" @click="show(v.target)">{{s.display(v,p)}}<ArrowUpRight/></button>
          <div class="text" v-else>{{s.display(v,p)}}</div>
          <small v-if="p.id===s.fileTags.path">{{locationState(v.text)}} </small>
          <button v-if="p.id===s.fileTags.path&&canOpen(v.text)&&locationState(v.text)==='正常'" class="link" @click="openFile(v.text)">打开此文件</button>
          <button class="link" v-if="p.id===s.fileTags.path" @click="copyPath(v.text)">{{copied===v.text?'已复制':'复制路径'}}</button>
          <small v-if="notes(p,v)">{{notes(p,v)}}</small>
        </div>
      </div>
    </template>
    <h3 v-if="incoming.length">被引用 · {{incoming.length}}</h3>
    <div class="row" v-for="link in incoming">
      <small>{{link.p.reverse||link.p.name}} · {{s.path(link.p.owner)}}</small>
      <button class="link" @click="show(link.source.id)"><CornerDownRight/>{{link.source.name}}</button>
      <small>{{notes(link.p,link.v)}}</small>
    </div>
    <Resources :key="item.id" :item="item"/>
    <footer><button class="plain danger" @click="remove(item)"><Trash2/>删除</button><button class="primary" @click="edit(item)"><Pencil/>编辑</button></footer>
  </section>
</div>
</template>

<style scoped>
.detailCover{max-width:192px;border-radius:10px;margin:8px 0}
.cover{border-radius:7px;width:46px;height:58px;object-fit:cover;flex:none}
</style>
