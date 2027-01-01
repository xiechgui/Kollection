<script setup lang="ts">
import {ref,watch,onUnmounted} from 'vue'
import {useStore,type Field} from './store'
const s=useStore()
const props=defineProps<{field:Field;self:string}>()
const target=defineModel<string>({required:true})
const term=ref(''),options=ref<{id:string;name:string}[]>([]),more=ref(''),selectedName=ref('')
let serial=0,timer=0
async function search(cursor=''){
  const seq=++serial
  try{
    const result=await s.request('query','POST',{where:s.where(term.value,props.field.target),
      select:{fields:['id','name']},cursor,limit:50,orderBy:[{field:'name',direction:'asc'}]})
    if(seq!==serial)return
    options.value=(cursor?options.value.concat(result.items):result.items).filter((i:{id:string})=>i.id!==props.self)
    more.value=result.nextCursor||''
  }catch(e){s.error=(e as Error).message}
}
watch(target,id=>{selectedName.value=options.value.find(i=>i.id===id)?.name||s.detail?.targets[id]||id},{immediate:true})
watch(term,()=>{window.clearTimeout(timer);timer=window.setTimeout(()=>search(),200)})
onUnmounted(()=>{serial++;window.clearTimeout(timer)})
void search()
</script>
<template>
  <div class="grow">
    <input v-if="more||term||options.length>=50" v-model="term" placeholder="搜索可引用的收藏">
    <select :aria-label="field.name" v-model="target">
      <option value="">{{options.length?'选择收藏':'没有匹配的收藏'}}</option>
      <option v-if="target&&!options.some(i=>i.id===target)" :value="target">{{selectedName}}</option>
      <option v-for="i in options" :key="i.id" :value="i.id">{{i.name}} · {{i.id.slice(0,6)}}</option>
    </select>
    <button v-if="more" type="button" @click="search(more)">加载更多</button>
  </div>
</template>
