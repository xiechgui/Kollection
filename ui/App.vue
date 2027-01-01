<script setup lang="ts">
import {onMounted,onUnmounted} from 'vue'
import Workflows from './Workflows.vue'
import {Workflow} from 'lucide-vue-next'
import Tasks from './Tasks.vue'
import {ListChecks,Puzzle,Boxes,Bookmark,Tags,LockKeyhole,RefreshCw,LibraryBig,X} from 'lucide-vue-next'
import {useStore} from './store'
import Plugins from './Plugins.vue'
import Library from './Library.vue'
import TagsPage from './TagsPage.vue'
import Files from './Files.vue'
import {HardDrive} from 'lucide-vue-next'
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
function interact(e:Event){if(e.isTrusted)s.activity()}
const signals=['pointerdown','keydown','input','wheel','touchmove','visibilitychange']
for(const name of signals)document.addEventListener(name,interact,{passive:true})
onUnmounted(()=>{for(const name of signals)document.removeEventListener(name,interact)})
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
      <button v-if="s.fileTags.locations" :class="{active:s.page==='files'}" @click="s.page='files'"><HardDrive/>文件中心</button>
      <button :class="{active:s.page==='plugins'}" @click="s.page='plugins'"><Puzzle/>插件管理</button>
      <button :class="{active:s.page==='workflows'}" @click="s.page='workflows'"><Workflow/>工作流</button>
      <button :class="{active:s.page==='tasks'}" @click="s.page='tasks'"><ListChecks/>任务中心</button>
    </nav>
    <div class="asideFoot"><small>v{{version}}</small><button class="plain" aria-label="刷新收藏库" @click="s.run(()=>s.update({op:'read'}))"><RefreshCw/></button></div>
  </aside>
  <main>
    <button v-if="s.stale" class="accent" @click="s.run(()=>s.update({op:'read'}))"><RefreshCw/>库有新变更，点击刷新</button>
    <TagsPage v-if="s.page==='tags'"/>
    <Files v-else-if="s.page==='files'"/>
    <Plugins v-else-if="s.page==='plugins'"/>
    <Workflows v-else-if="s.page==='workflows'"/>
    <Tasks v-else-if="s.page==='tasks'"/>
    <Items v-else/>
  </main>
</div>
<Library v-else-if="s.picker"/>
<div v-else class="gate">正在打开收藏库…</div>
<button v-if="s.idleWarning" class="notice" @click="s.activity(true)">收藏库将在一分钟内锁定，点击延长会话</button>
<div v-if="s.error" role="alert" @click="s.error=''" class="notice">{{s.error}}<X/></div>
</template>

<style>
@media(max-width:800px){
  .shell nav:has(button:nth-child(6)){display:grid;grid-template-columns:repeat(3,minmax(0,1fr))}
  .shell nav button{padding:8px 1px;gap:4px;font-size:13px;flex-direction:column}
  .shell nav small{display:none}
}
</style>
