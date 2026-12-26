<script setup lang="ts">
import {ref,computed} from 'vue'
import {Plus,ArrowUp,X} from 'lucide-vue-next'
import {useStore,fresh,kinds,modes,type Item,type Field,type Value} from './store'
const s=useStore()
const props=defineProps<{original?:Item}>()
const emit=defineEmits<{close:[];saved:[id:string]}>()
const draft=ref<Item>(props.original?JSON.parse(JSON.stringify(props.original)):fresh())
if(!props.original&&s.tags.has(s.filter))draft.value.tags=[s.filter]
const available=computed(()=>s.fields(draft.value.tags))
function add(p:Field){
  const rows=draft.value.values[p.id]??=[]
  rows.push({text:'',target:'',extras:p.extras.map(()=>'')})
}
function up(rows:Value[],n:number){rows.splice(n-1,0,...rows.splice(n,1))}
function targets(p:Field){
  return s.state.items.filter(i=>i.id!==draft.value.id&&(!p.target||s.ancestors(i.tags).has(p.target)))
}
function save(){
  const item:Item=JSON.parse(JSON.stringify(draft.value))
  const loss:string[]=[]
  for(const id of Object.keys(item.values)){
    if(!available.value.some(p=>p.id===id)){
      if(item.values[id].length)loss.push(s.state.properties.find(p=>p.id===id)!.name)
      delete item.values[id]
    }else item.values[id]=item.values[id].filter(v=>v.target||v.text.trim()||v.extras.some(Boolean))
  }
  if(loss.length&&!confirm('移除标签将同时清除以下属性值：'+loss.join('、')+'。继续吗？'))return
  s.run(async()=>{
    const previous=s.index
    await s.update({op:'save',item})
    emit('saved',item.id||s.state.items.find(i=>!previous.has(i.id))!.id)
  })
}
</script>
<template>
<div class="veil">
  <form class="sheet wide" role="dialog" @submit.prevent="save">
    <h2>{{draft.id?'编辑收藏':'新建收藏'}}</h2>
    <label>名称<input type="text" v-model.trim="draft.name" required maxlength="256" autofocus placeholder="给收藏起个名字"></label>
    <h4>标签</h4>
    <div class="chips">
      <label class="tagOption" v-for="t in s.tree" :key="t.id">
        <input type="checkbox" :value="t.id" v-model="draft.tags">{{s.path(t.id)}}
      </label>
      <small v-if="!s.tree.length">可先保存，再到标签管理中创建标签。</small>
    </div>
    <div v-for="p in available" :key="p.id" class="row">
      <div class="line"><div class="grow"><b>{{p.name}}</b><small>{{s.path(p.owner)}} · {{kinds[p.kind]}} · {{modes[p.mode]}}</small></div>
        <button type="button" v-if="p.mode!=='single'||!draft.values[p.id]?.length" @click="add(p)" :aria-label="'添加'+p.name"><Plus/>填写</button>
      </div>
      <div class="value" v-for="(v,n) in draft.values[p.id]" :key="n">
        <div class="line">
          <select :aria-label="p.name" v-if="p.kind==='reference'" v-model="v.target">
            <option value="">{{targets(p).length?'选择收藏':'请先创建'+(s.path(p.target)||'其他')+'收藏'}}</option>
            <option v-for="i in targets(p)" :value="i.id">{{i.name}} · {{i.id.slice(0,6)}}</option>
          </select>
          <select :aria-label="p.name" v-else-if="p.kind==='enum'" v-model="v.text"><option value="">请选择</option><option v-for="x in p.options">{{x}}</option></select>
          <select :aria-label="p.name" v-else-if="p.kind==='boolean'" v-model="v.text"><option value="">未设置</option><option value="true">是</option><option value="false">否</option></select>
          <textarea :aria-label="p.name" v-else-if="p.kind==='long'" v-model="v.text" rows="5"></textarea>
          <input :aria-label="p.name" v-else v-model="v.text" :type="p.kind==='date'?'date':p.kind==='url'?'url':'text'" :inputmode="p.kind==='integer'?'numeric':p.kind==='decimal'?'decimal':'text'">
          <button class="plain" type="button" v-if="p.mode==='list'&&n" @click="up(draft.values[p.id],n)" aria-label="上移"><ArrowUp/></button>
          <button class="plain" type="button" @click="draft.values[p.id].splice(n,1)" aria-label="移除此值"><X/></button>
        </div>
        <div class="pair" v-if="v.target"><label v-for="(e,k) in p.extras">{{e}}<input v-model="v.extras[k]"></label></div>
      </div>
    </div>
    <footer><button type="button" @click="emit('close')">取消</button><button class="primary" :disabled="s.busy">保存收藏</button></footer>
  </form>
</div>
</template>
