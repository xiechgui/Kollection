<script setup lang="ts">
import {onMounted,onUnmounted} from 'vue'
import {Boxes,Bookmark,Tags,LockKeyhole,RefreshCw,LibraryBig,X} from 'lucide-vue-next'
import {useStore} from './store'
import Library from './Library.vue'
import TagsPage from './TagsPage.vue'
import Items from './Items.vue'
declare const __VERSION__:string
const version=__VERSION__
const s=useStore()
onMounted(()=>s.run(async()=>{
  try{
    const b=(await s.list()).find(b=>b.ID==='public'&&!b.Encrypted&&!b.Unavailable)
    if(b)await s.enter(b)
    else s.picker=true
  }catch(e){s.picker=true;throw e}
}))
function leave(){if(s.book)s.lock()}
window.addEventListener('pagehide',leave)
onUnmounted(()=>window.removeEventListener('pagehide',leave))
</script>
<template>
<div class="shell" v-if="s.book&&!s.picker">
  <aside>
    <div class="brand"><i><Boxes/></i>拾藏 <small>Kollection</small></div>
    <button class="switch" title="锁定当前会话并切换收藏库" @click="s.lock"><LibraryBig/>{{s.book.Name}}<span class="grow"></span><LockKeyhole/></button>
    <nav>
      <button :class="{active:s.page==='items'}" @click="s.page='items';s.filter='';s.term=''"><Bookmark/>全部收藏 <small>{{s.state.total}}</small></button>
      <button :class="{active:s.page==='tags'}" @click="s.page='tags'"><Tags/>标签管理 <small>{{s.state.tags.length}}</small></button>
    </nav>
    <div class="asideFoot"><small>v{{version}}</small><button class="plain" aria-label="刷新收藏库" @click="s.run(()=>s.update({op:'read'}))"><RefreshCw/></button></div>
  </aside>
  <main>
    <button v-if="s.stale" class="accent" @click="s.run(()=>s.update({op:'read'}))"><RefreshCw/>库有新变更，点击刷新</button>
    <TagsPage v-if="s.page==='tags'"/>
    <Items v-else/>
  </main>
</div>
<Library v-else-if="s.picker"/>
<div v-else class="gate">正在打开收藏库…</div>
<div v-if="s.error" role="alert" @click="s.error=''" class="notice">{{s.error}}<X/></div>
</template>
