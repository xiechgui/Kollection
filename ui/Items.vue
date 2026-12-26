<script setup lang="ts">
import {ref,computed} from 'vue'
import {Plus,Search,Bookmark,Pencil,Trash2,X,ArrowUpRight,CornerDownRight} from 'lucide-vue-next'
import {useStore,type Item,type Field,type Value} from './store'
import Editor from './Editor.vue'
const s=useStore()
const editing=ref(false),focus=ref(''),original=ref<Item>()
const item=computed(()=>s.index.get(focus.value))
const filtered=computed(()=>s.state.items.filter(i=>{
  if(s.filter==='-'?i.tags.length:s.filter&&!s.ancestors(i.tags).has(s.filter))return false
  const q=s.term.trim().toLowerCase()
  return !q||i.name.toLowerCase().includes(q)||i.tags.some(t=>s.path(t).toLowerCase().includes(q))||
    Object.values(i.values).flat().some(v=>[v.text,s.index.get(v.target)?.name,...v.extras].some(x=>x?.toLowerCase().includes(q)))
}))
const incoming=computed(()=>{
  const links:{p:Field;source:Item;v:Value}[]=[]
  if(item.value)for(const source of s.state.items){
    for(const p of s.state.properties)if(p.kind==='reference')
      for(const v of source.values[p.id]||[])if(v.target===focus.value)links.push({p,source,v})
  }
  return links
})
function edit(i?:Item){original.value=i;editing.value=true;s.error=''}
function remove(i:Item){
  if(confirm('永久删除「'+i.name+'」？此操作无法撤销。'))s.run(async()=>{
    await s.update({op:'deleteItem',id:i.id});focus.value=''
  })
}
function notes(p:Field,v:Value){return v.extras.map((x,k)=>x?p.extras[k]+' · '+x:'').filter(Boolean).join('  /  ')}
</script>
<template>
<header><div><h1>全部收藏</h1><p>{{s.book?.Name}} · {{filtered.length}} 个对象</p></div>
  <button class="primary" @click="edit()"><Plus/>新建收藏</button>
</header>
<div class="tools">
  <div class="search"><Search/><input type="search" placeholder="搜索名称、标签或属性值" v-model="s.term"></div>
  <select aria-label="按标签筛选" v-model="s.filter"><option value="">全部标签</option><option value="-">无标签</option>
    <option v-for="t in s.tree" :value="t.id">{{s.path(t.id)}}</option>
  </select>
</div>
<section class="panel list" v-if="filtered.length">
  <button class="record" v-for="i in filtered" :key="i.id" @click="focus=i.id">
    <i><Bookmark/></i><div class="grow"><b>{{i.name}}</b><small>{{new Date(i.updatedAt).toLocaleDateString()}} 更新</small></div>
    <div class="chips"><span class="badge" v-for="t in i.tags" :key="t">{{s.tags.get(t)?.name}}</span></div><ArrowUpRight/>
  </button>
</section>
<div v-else class="welcome">
  <i><Bookmark/></i><h2>{{s.state.items.length?'没有匹配的收藏':'收藏你感兴趣的事物'}}</h2>
  <p>{{s.state.items.length?'试试其他关键词或标签。':'只填名称就能保存，以后可以随时补充标签和属性。'}}</p>
  <button v-if="s.state.items.length" @click="s.term='';s.filter=''">清空筛选</button>
  <button v-else @click="edit()">添加第一条收藏</button>
</div>
<Editor v-if="editing" :original="original" @close="editing=false" @saved="id=>{editing=false;focus=id;s.term='';s.filter=''}"/>
<div class="veil" v-else-if="item" @click.self="focus=''" @keydown.esc="focus=''">
  <section class="sheet wide" role="dialog" aria-label="收藏详情">
    <div class="line"><h2 class="grow">{{item.name}}</h2><button class="plain" aria-label="关闭" @click="focus=''"><X/></button></div>
    <div class="chips"><span v-for="t in item.tags" class="badge">{{s.path(t)}}</span></div>
    <template v-for="p in s.fields(item.tags)" :key="p.id">
      <div v-if="item.values[p.id]?.length" class="row">
        <small>{{s.path(p.owner)}} · {{p.name}}</small>
        <div v-for="v in item.values[p.id]">
          <button class="link" v-if="v.target" @click="focus=v.target">{{s.display(v,p)}}<ArrowUpRight/></button>
          <div class="text" v-else>{{s.display(v,p)}}</div>
          <small v-if="notes(p,v)">{{notes(p,v)}}</small>
        </div>
      </div>
    </template>
    <h3 v-if="incoming.length">被引用 · {{incoming.length}}</h3>
    <div class="row" v-for="link in incoming">
      <small>{{link.p.reverse||link.p.name}} · {{s.path(link.p.owner)}}</small>
      <button class="link" @click="focus=link.source.id"><CornerDownRight/>{{link.source.name}}</button>
      <small>{{notes(link.p,link.v)}}</small>
    </div>
    <footer><button class="plain danger" @click="remove(item)"><Trash2/>删除</button><button class="primary" @click="edit(item)"><Pencil/>编辑</button></footer>
  </section>
</div>
</template>
