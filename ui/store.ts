import {starter} from './starter'
import {computed,ref,watch} from 'vue'
import {defineStore} from 'pinia'

export const kinds = {text:'文本',long:'长文本',integer:'整数',decimal:'数值',date:'日期',datetime:'日期时间',boolean:'是非',url:'网址',enum:'枚举',reference:'对象引用'}
export const modes = {single:'单值',set:'集合',list:'有序列表'}
export interface Tag {id:string; name:string; parent:string}
export interface Field {
  readOnly?:boolean; cover?:boolean
  id:string; owner:string; name:string; kind:keyof typeof kinds; mode:keyof typeof modes
  options:string[]; target:string; reverse:string; extras:string[]
}
export interface Value {text:string; target:string; extras:string[]}
export interface Item {
  id:string; name:string; cover?:string; tags:string[]; values:Record<string,Value[]>
  revision:number; updatedAt:string; createdAt:string
}
export interface Book {ID:string; Name:string; Encrypted:boolean; Hidden:boolean; Unavailable:boolean}
export interface Detail extends Item {targets:Record<string,string>; incoming:{id:string;name:string;property:string;extras:string[]}[]}
interface Snapshot {total:number; counts:Record<string,number>; revision:number; tags:Tag[]; properties:Field[]; items:Item[]}
export function blank():Snapshot {return {total:0,counts:{},revision:0,tags:[],properties:[],items:[]}}
export function fresh():Item {return {id:'',name:'',tags:[],values:{},revision:0,updatedAt:'',createdAt:''}}
const bootstrap=new URLSearchParams(location.hash.slice(1)).get('desktop')
if(bootstrap){
  sessionStorage.setItem('kollection.desktop',bootstrap)
  history.replaceState(null,'',location.pathname+location.search)
}
const messages:Record<string,string>={password:'密码错误或无法打开库',duplicate:'库名已存在',invalid:'请检查输入和密码长度',busy:'库不可用'}
export const useStore=defineStore('library',()=>{
  const state=ref(blank()),book=ref<Book>(),busy=ref(false),error=ref(''),picker=ref(false)
  const page=ref<'items'|'tags'|'plugins'|'tasks'|'workflows'|'files'>('items'),selected=ref(''),filter=ref(''),term=ref('')
  let token='',timer=0,epoch=0
  const tags=computed(()=>new Map(state.value.tags.map(t=>[t.id,t])))
  const preferred=ref(''),fileTags=ref<Record<string,string>>({})
  const views=computed(()=>{
    const root=fileTags.value.file||state.value.tags.find(t=>t.name==='文件'&&!t.parent)?.id
    const status=fileTags.value.status||state.value.properties.find(p=>p.owner===root&&p.name==='文件状态')?.id
    if(!root||!tags.value.has(root))return []
    const out=[{id:'@free',name:'未被引用的文件',condition:{tag:root,includeChildren:true,extra:{unreferenced:true} as object}}]
    if(status&&state.value.properties.some(p=>p.id===status)){
      for(const [id,name,value] of [['@lost','丢失的文件','丢失'],['@duplicates','重复文件','重复'],['@pending','待处理文件','待处理'],['@offline','离线文件','离线']]){
        out.push({id,name,condition:{tag:root,includeChildren:true,extra:{property:status,op:'eq',value}}})
      }
    }
    return out
  })
  async function setDefault(){
    const key=filter.value
    await request('preferences/view','POST',{view:key})
    preferred.value=key
  }
  const detail=ref<Detail>(),total=ref(0),next=ref(''),stale=ref(false),sort=ref('updatedAt')
  const source='web-'+crypto.randomUUID()
  let stream:AbortController|undefined, serial=0, debounce=0, detailSeq=0
  function ancestors(ids:string[]){
    const set=new Set<string>()
    for(let id of ids)while(id&&!set.has(id)){set.add(id);id=tags.value.get(id)?.parent||''}
    return set
  }
  function path(id:string){return [...ancestors([id])].reverse().map(x=>tags.value.get(x)?.name).join(' / ')}
  const tree=computed(()=>{
    const list:(Tag&{depth:number})[]=[]
    function add(id:string,depth:number){
      for(const t of state.value.tags)if(t.parent===id){list.push({...t,depth});add(t.id,depth+1)}
    }
    add('',0)
    return list
  })
  function fields(ids:string[]){
    const set=ancestors(ids)
    return state.value.properties.filter(p=>set.has(p.owner))
  }
  function display(v:Value,p:Field){
    if(v.target)return detail.value?.targets[v.target]||'找不到对象'
    return p.kind==='boolean'?(v.text==='true'?'是':'否'):v.text
  }
  const idleWarning=ref(false)
  let warnTimer=0,deadline=0,lastActivity=0
  function syncIdle(response:Response,session:string){
    if(!session||session!==token||!(book.value?.Hidden||book.value?.Encrypted))return
    const end=Number(response.headers.get('X-Idle-Until'))
    if(!end||end<=deadline)return
    deadline=end
    idleWarning.value=false
    window.clearTimeout(timer)
    window.clearTimeout(warnTimer)
    warnTimer=window.setTimeout(()=>idleWarning.value=true,Math.max(0,end-Date.now()-60000))
    timer=window.setTimeout(lock,Math.max(0,end-Date.now()))
  }
  function activity(force=false){
    if(!(book.value?.Hidden||book.value?.Encrypted)||document.hidden)return
    if(deadline&&Date.now()>=deadline){lock();return}
    if(!force&&Date.now()-lastActivity<20000)return
    lastActivity=Date.now()
    void request('activity','POST',{}).catch(()=>{lastActivity=0})
  }
  function clear(){
    window.clearTimeout(warnTimer);idleWarning.value=false;deadline=lastActivity=0
    window.clearTimeout(timer)
    epoch++;serial++;detailSeq++
    window.clearTimeout(debounce);stream?.abort()
    total.value=0;next.value='';detail.value=undefined;stale.value=false;sort.value='updatedAt'
    preferred.value='';fileTags.value={}
    token='';book.value=undefined;state.value=blank();picker.value=true
    page.value='items';selected.value='';filter.value='';term.value='';error.value=''
  }
  async function request(path:string,method='GET',data?:object,revision?:number,session=token){
    const headers:Record<string,string>={'X-Kollection-Client':source,'X-Session':session,'Content-Type':'application/json'}
    if(path.startsWith('libraries')){
      headers['X-Desktop-Key']=sessionStorage.getItem('kollection.desktop')||''
      delete headers['X-Session']
    }
    if(revision!==undefined)headers['X-Revision']=String(revision)
    const response=await fetch('/api/v1/'+path,{method,headers,keepalive:path==='lock',body:data?JSON.stringify(data):undefined})
    syncIdle(response,session)
    if(response.status===204)return
    const result=await response.json().catch(()=>({}))
    if(!response.ok){
      if(response.status===403&&result.code==='forbidden'&&path.startsWith('libraries'))throw new Error('请从拾藏托盘图标重新打开管理页')
      if(response.status===403&&session===token&&session)clear()
      if(result.code==='conflict')stale.value=true
      throw new Error(result.message||messages[result.code]||'请求失败，请检查输入')
    }
    if(session&&token!==session)throw new Error('会话已关闭')
    return result
  }
  async function attachment(path:string,file?:File,revision?:number){
    const session=token
    const headers:Record<string,string>={'X-Session':session,'X-Kollection-Client':source}
    if(file){
      headers['X-File-Name']=encodeURIComponent(file.name)
      headers['X-Revision']=String(revision)
      headers['Content-Type']='application/octet-stream'
    }
    const r=await fetch('/api/v1/resources/'+path,{method:file?'PUT':'GET',headers,body:file})
    syncIdle(r,session)
    if(!r.ok){
      const data=await r.json().catch(()=>({}))
      if(r.status===403&&session===token)clear()
      if(data.code==='conflict')stale.value=true
      throw Error(data.message||'附件操作失败')
    }
    const blob=await r.blob()
    if(session!==token)throw Error('会话已关闭')
    return blob
  }
  async function run(fn:()=>Promise<void>){
    if(busy.value)return
    busy.value=true;error.value=''
    try{await fn()}catch(e){error.value=(e as Error).message}finally{busy.value=false}
  }
  function lock(){
    const old=token
    clear()
    if(old)void request('lock','POST',undefined,undefined,old).catch(()=>{})
  }
  async function subscribe(session:string,signal:AbortSignal){
    while(!signal.aborted){
      try{
        const r=await fetch('/api/v1/events',{headers:{'X-Session':session},signal})
        if(signal.aborted)return
        if(r.status===403){clear();return}
        if(!r.ok||!r.body)throw Error()
        const reader=r.body.pipeThrough(new TextDecoderStream()).getReader()
        let buf=''
        while(!signal.aborted){
          const {value,done}=await reader.read()
          if(done||signal.aborted)break
          buf+=value
          const lines=buf.split('\n')
          buf=lines.pop()||''
          for(const line of lines)if(line.startsWith('data: ')){
            const msg=JSON.parse(line.slice(6))
            if(msg&&msg.source!==source&&msg.revision>state.value.revision)stale.value=true
          }
        }
      }catch{if(signal.aborted)return}
      await new Promise(resolve=>setTimeout(resolve,3000))
    }
  }
  function where(text:string,tag:string){
    const and:object[]=[]
    const v=views.value.find(x=>x.id===tag)?.condition
    if(v)and.push({tag:v.tag,includeChildren:true},v.extra)
    else if(tag)and.push(tag==='-'?{untagged:true}:{tag,includeChildren:true})
    if(text.trim())and.push({search:text.trim()})
    return and.length?{and}:undefined
  }
  async function browse(more=false){
    if(!token)return
    const n=++serial
    const data=await request('query','POST',{where:where(term.value,filter.value),limit:50,
      cursor:more?next.value:'',orderBy:[{field:sort.value,direction:sort.value==='name'?'asc':'desc'}],
      select:{fields:['id','name','tags','updatedAt','revision']}})
    if(n!==serial)return
    if(data.items.length){
      const covers=await request('resources/covers','POST',{items:data.items.map((i:Item)=>i.id)})
      if(n!==serial)return
      for(const i of data.items)i.cover=covers[i.id]
    }
    if(data.revision!==state.value.revision)stale.value=true
    state.value.items=more?state.value.items.concat(data.items):data.items
    next.value=data.nextCursor||'';total.value=data.total
  }
  watch([term,filter,sort],()=>{
    window.clearTimeout(debounce)
    if(!token||picker.value)return
    serial++
    next.value=''
    debounce=window.setTimeout(()=>browse().catch(e=>{error.value=e.message}),160)
  })
  async function show(id:string){
    const n=++detailSeq
    if(!id){detail.value=undefined;return}
    const item=await request('items/'+id)
    const covers=await request('resources/covers','POST',{items:[id]})
    item.cover=covers[id]
    if(n===detailSeq)detail.value=item
  }
  async function refresh(){
    const meta=await request('schema')
    if(!meta.tags.length)fileTags.value={}
    else if(!fileTags.value.file||!meta.tags.some((t:Tag)=>t.id===fileTags.value.file)||
      Object.entries(fileTags.value).some(([key,id])=>key!=='file'&&!meta.properties.some((p:Field)=>p.id===id))){
      const inv=await request('plugins')
      const mapped=inv.packages?.find((x:{installed?:{fileImport?:unknown;mapping?:unknown;needsMapping?:boolean}})=>x.installed?.fileImport&&!x.installed.needsMapping&&x.installed.mapping)?.installed?.mapping?.file
      fileTags.value=mapped?{file:mapped.tag,...mapped.fields}:{}
    }
    state.value={...meta,items:[]}
    stale.value=false
    if(!tags.value.has(selected.value))selected.value=meta.tags[0]?.id||''
    if(filter.value!=='-'&&!views.value.some(v=>v.id===filter.value)&&!tags.value.has(filter.value))filter.value=''
    await browse()
  }
  async function update(data:{op:string;id?:string;revision?:number;tag?:Tag;property?:object}){
    const rev=state.value.revision
    switch(data.op){
      case 'starter':await request('commands','POST',{atomic:true,revision:rev,operations:starter});break
      case 'tag':
        if(data.tag?.id)await request('tags/'+data.tag.id,'PATCH',{name:data.tag.name},rev)
        else await request('tags','POST',data.tag,rev)
        break
      case 'property':await request('properties','POST',data.property,rev);break
      case 'deleteTag':await request('tags/'+data.id,'DELETE',undefined,rev);break
      case 'deleteProperty':await request('properties/'+data.id,'DELETE',undefined,rev);break
      case 'deleteItem':await request('items/'+data.id,'DELETE',undefined,data.revision);break
      case 'read':await show('');break
    }
    await refresh()
  }
  async function save(item:Item){
    const {id,name,tags,values,revision}=item
    const r=await request(id?'items/'+id:'items',id?'PATCH':'POST',{name,tags,values,revision})
    try{await refresh()}catch{stale.value=true;error.value='已保存，列表需要刷新'}
    return r.results[0].id as string
  }
  async function list(reveal=false):Promise<Book[]>{return request('libraries?reveal='+reveal)}
  async function enter(b:Book,password=''){
    const result=await request('libraries/'+b.ID+'/unlock?reveal='+b.Hidden,'POST',{password})
    lock()
    token=result.Token;book.value=result.Book
    try{
      const pref=await request('preferences/view')
      preferred.value=pref.view||''
      filter.value=preferred.value
      await refresh()
    }catch(e){lock();throw e}
    picker.value=false
    page.value=state.value.tags.length||state.value.total?'items':'tags'
    stream=new AbortController()
    void subscribe(token,stream.signal)
    if(fileTags.value.file){
      try{
        const {packages}=await request('plugins')
        for(const p of packages){
          const a=p.installed
          if(a?.autoStart&&!p.running&&!a.needsMapping&&a.fingerprint===p.available?.fingerprint){
            await request('plugins/'+p.id+'/start','POST',{plan:true,fingerprint:a.fingerprint,permissions:a.approved,mapping:a.mapping})
          }
        }
      }catch{error.value='自动启动未完成，请检查索引插件授权和运行环境'}
    }
  }
  return {activity,idleWarning,views,preferred,setDefault,fileTags,state,book,busy,error,picker,page,selected,filter,term,tags,tree,detail,total,next,sort,stale,where,show,browse,save,path,ancestors,display,fields,request,attachment,refresh,run,lock,update,list,enter}
})
