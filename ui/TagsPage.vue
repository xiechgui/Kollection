<script setup lang="ts">
import {ref,computed} from 'vue'
import {Plus,Hash,ArrowUpRight,Pencil,Trash2,Tags,BookOpen,ChevronRight} from 'lucide-vue-next'
import {kinds,modes,useStore,type Field} from './store'
const s=useStore()
const current=computed(()=>s.tags.get(s.selected))
const visible=computed(()=>s.fields([s.selected]))
const count=computed(()=>s.state.counts[s.selected]||0)
const readOnly=ref(false),cover=ref(false)
const mode=ref(''),name=ref(''),parent=ref(''),kind=ref<Field['kind']>('text'),multiple=ref<Field['mode']>('single')
const options=ref(''),target=ref(''),reverse=ref(''),extras=ref('')
function open(action:string){
  readOnly.value=false;cover.value=false
  mode.value=action;name.value=action==='rename'?current.value!.name:''
  parent.value=action==='child'?s.selected:action==='rename'?current.value!.parent:''
  kind.value='text';multiple.value='single';options.value='';target.value='';reverse.value='';extras.value=''
  s.error=''
}
const split=(val:string)=>val.split(/[,，\n]/).map(x=>x.trim()).filter(Boolean)
function submit(){
  s.run(async()=>{
    if(mode.value==='prop'){
      const ref=kind.value==='reference'
      await s.update({op:'property',property:{readOnly:readOnly.value,cover:ref&&cover.value,owner:s.selected,name:name.value,mode:multiple.value,kind:kind.value,
        options:kind.value==='enum'?split(options.value):[],target:ref?target.value:'',reverse:ref?reverse.value:'',extras:ref?split(extras.value):[]}})
    }else{
      const rename=mode.value==='rename'
      await s.update({op:'tag',tag:{id:rename?s.selected:'',parent:parent.value,name:name.value}})
      if(!rename)s.selected=s.state.tags.at(-1)!.id
    }
    mode.value=''
  })
}
function remove(p?:Field){
  const affected=s.state.counts[p?.id||s.selected]||0
  if(confirm('永久删除「'+(p||current.value)!.name+'」？涉及 '+affected+' 个收藏。所属数据和失去继承的值将被移除，收藏本身保留。'))
    s.run(()=>s.update({op:p?'deleteProperty':'deleteTag',id:p?.id||s.selected}))
}
</script>
<template>
<header><div><h1>标签管理</h1><p>用标签组织收藏，为每个标签定义专属属性。</p></div>
<button class="primary" @click="open('tag')"><Plus/>新建标签</button></header>
<div v-if="!current" class="welcome">
  <div class="art"><i><Tags/></i><i><BookOpen/></i><i><Hash/></i></div>
  <h2>从第一个标签开始</h2>
  <p>可以先建「图书」，再为它添加作者、出版日期等属性。<br>也可以启用示例标签包，随时修改。</p>
  <div class="line center"><button class="primary" @click="open('tag')">自己创建</button>
  <button @click="s.run(()=>s.update({op:'starter'}))">启用示例标签包</button></div>
  <small>示例包含作品、图书、人物和笔记，不会添加收藏。</small>
  <button class="plain accent" @click="s.page='items'">直接收藏，稍后设置 <ArrowUpRight/></button>
</div>
<div v-else class="columns">
  <section class="panel tree">
    <h4>标签树 · {{s.tree.length}}</h4>
    <button v-for="t in s.tree" :key="t.id" :class="{active:t.id===s.selected}" :style="{paddingLeft:12+Math.min(6,t.depth)*16+'px'}" @click="s.selected=t.id">
      <ChevronRight v-if="t.depth"/><Hash v-else/>{{t.name}}</button>
  </section>
  <section class="panel">
    <div class="line wrap"><h2>{{current.name}}</h2><button class="plain" aria-label="重命名标签" @click="open('rename')"><Pencil/></button>
      <span class="grow"></span><button @click="open('child')"><Plus/>子标签</button><button aria-label="删除标签" class="plain danger" @click="remove()"><Trash2/></button>
    </div>
    <button class="plain muted" @click="s.filter=s.selected;s.term='';s.page='items'">{{s.path(s.selected)}} · {{count}} 个收藏 <ArrowUpRight/></button>
    <div class="line split"><h3>属性</h3><button @click="open('prop')"><Plus/>添加属性</button></div>
    <div v-for="p in visible" :key="p.id" class="line row wrap">
      <div class="grow"><b>{{p.name}}</b><small v-if="p.owner!==s.selected">继承自 {{s.path(p.owner)}}</small>
      <small v-if="p.kind==='reference'">→ {{s.path(p.target)||'任意收藏'}} {{p.reverse?' · '+p.reverse:''}} {{p.extras.join('、')}}</small>
      <small v-if="p.kind==='enum'">{{p.options.join('、')}}</small></div>
      <small v-if="p.readOnly">只读</small><small v-if="p.cover">封面来源</small><span class="badge">{{kinds[p.kind]}}</span><small>{{modes[p.mode]}}</small>
      <button v-if="p.owner===s.selected" class="plain danger" aria-label="删除属性" @click="remove(p)"><Trash2/></button>
    </div>
    <p v-if="!visible.length">这个标签还没有属性，也可以直接用于分类。</p>
  </section>
</div>
<div v-if="mode" class="veil" @keydown.esc="mode=''">
  <form class="sheet" role="dialog" @submit.prevent="submit">
    <h2>{{mode==='prop'?'添加属性 · '+current?.name:mode==='rename'?'重命名标签':'新建标签'}}</h2>
    <label>{{mode==='prop'?'属性名称':'标签名称'}}<input required v-model.trim="name" maxlength="256" autofocus></label>
    <template v-if="mode==='prop'">
      <div class="pair"><label>数据类型<select v-model="kind"><option v-for="(label,id) in kinds" :value="id">{{label}}</option></select></label>
      <label>数量<select v-model="multiple"><option v-for="(label,id) in modes" :value="id">{{label}}</option></select></label></div>
      <label class="check"><input type="checkbox" v-model="readOnly">网页只读，由插件维护</label>
      <label v-if="kind==='enum'">选项（逗号分隔）<input v-model="options" required></label>
      <template v-if="kind==='reference'">
        <label class="check"><input type="checkbox" v-model="cover">使用引用对象的缩略图作为封面</label>
        <label>限定目标标签<select v-model="target"><option value="">任意收藏</option><option v-for="t in s.tree" :value="t.id">{{s.path(t.id)}}</option></select></label>
        <label>反向显示名称<input v-model="reverse" placeholder="例如：创作的作品"></label>
        <label>附加文本字段（逗号分隔）<input v-model="extras" placeholder="例如：署名、分工"></label>
      </template>
    </template>
    <label v-else-if="mode!=='rename'">父标签<select v-model="parent"><option value="">无</option><option v-for="t in s.tree" :value="t.id">{{s.path(t.id)}}</option></select></label>
    <footer><button type="button" @click="mode=''">取消</button><button class="primary" :disabled="s.busy">保存</button></footer>
  </form>
</div>
</template>
