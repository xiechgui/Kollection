<script setup lang="ts">
import {ref,onMounted} from 'vue'
import {useStore,type Book} from './store'
import {LockKeyhole,EyeOff,LibraryBig,Plus,Settings2} from 'lucide-vue-next'
const s=useStore()
const books=ref<Book[]>([]),reveal=ref(false),edit=ref<Book>(),mode=ref('list')
const password=ref(''),name=ref(''),hidden=ref(false),encrypted=ref(false)
async function reload(){books.value=await s.list(reveal.value);mode.value='list';password.value=''}
onMounted(()=>reload().catch(e=>{s.error=e.message}))
function form(b?:Book,action='edit'){
  edit.value=b;mode.value=action;name.value=b?.Name||'';hidden.value=!!b?.Hidden
  encrypted.value=!!b?.Encrypted;password.value='';s.error=''
}
function submit(){
  s.run(async()=>{
    const b=edit.value
    if(mode.value==='open'&&b)return s.enter(b,password.value)
    if(mode.value==='convert'&&b){
      await s.request('libraries/'+b.ID+'/encryption?reveal=true','PUT',{encrypted:!b.Encrypted,password:password.value})
    }else{
      const result=await s.request(b?'libraries/'+b.ID+'?reveal=true':'libraries',b?'PUT':'POST',{name:name.value,hidden:hidden.value,encrypted:encrypted.value,password:encrypted.value?password.value:''})
      if(!b)return s.enter(result,password.value)
    }
    await reload()
  })
}
</script>
<template>
<section class="gate">
  <div class="sheet">
    <div class="line"><LibraryBig class="accent"/><h2>收藏库</h2><span class="grow"></span>
    <button v-if="mode==='list'" class="primary" @click="form()"><Plus/>新建库</button></div>
    <template v-if="mode==='list'">
      <div class="line row" v-for="b in books" :key="b.ID">
        <button class="grow plain" :disabled="b.Unavailable" @click="b.Encrypted?form(b,'open'):s.run(()=>s.enter(b))">
          <LockKeyhole v-if="b.Encrypted"/><EyeOff v-if="b.Hidden"/>{{b.Name}} {{b.Unavailable?'不可用':''}}
        </button>
        <button aria-label="设置库" :disabled="b.Unavailable" @click="form(b)"><Settings2/></button>
      </div>
      <label class="check"><input type="checkbox" v-model="reveal" @change="s.run(reload)">显示隐藏库</label>
    </template>
    <form v-else @submit.prevent="submit">
      <h3>{{mode==='open'?'解锁 '+edit?.Name:mode==='convert'?(encrypted?'关闭加密':'开启加密'):edit?'库设置':'新建库'}}</h3>
      <template v-if="mode==='edit'">
        <label>库名<input v-model.trim="name" maxlength="50" required></label>
        <label class="check"><input type="checkbox" v-model="hidden">隐藏库（仅从默认列表隐藏）</label>
        <label class="check" v-if="!edit"><input type="checkbox" v-model="encrypted">加密库</label>
        <button v-else type="button" @click="form(edit,'convert')">{{encrypted?'关闭加密':'开启加密'}}</button>
      </template>
      <label v-if="encrypted||mode==='convert'">{{edit&&encrypted?'当前密码':'设置密码，至少 12 个字符'}}
        <input type="password" required v-model="password" autocomplete="off">
      </label>
      <p v-if="mode==='convert'">仅转换当前数据库，操作后原会话失效。库名仍可见，请保管好密码。</p>
      <footer><button type="button" @click="mode='list';password='';s.error=''">返回</button><button class="primary" :disabled="s.busy">确定</button></footer>
    </form>
  </div>
</section>
</template>
