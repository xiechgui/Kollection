import {computed,ref} from 'vue'
import {defineStore} from 'pinia'

export const kinds = {text:'文本',long:'长文本',integer:'整数',decimal:'数值',date:'日期',boolean:'是非',url:'网址',enum:'枚举',reference:'对象引用'}
export const modes = {single:'单值',set:'集合',list:'有序列表'}
export interface Tag {id:string; name:string; parent:string}
export interface Field {
  id:string; owner:string; name:string; kind:keyof typeof kinds; mode:keyof typeof modes
  options:string[]; target:string; reverse:string; extras:string[]
}
export interface Value {text:string; target:string; extras:string[]}
export interface Item {
  id:string; name:string; tags:string[]; values:Record<string,Value[]>
  revision:number; updatedAt:string; createdAt:string
}
export interface Book {ID:string; Name:string; Encrypted:boolean; Hidden:boolean; Unavailable:boolean}
interface Snapshot {revision:number; tags:Tag[]; properties:Field[]; items:Item[]}
export function blank():Snapshot {return {revision:0,tags:[],properties:[],items:[]}}
export function fresh():Item {return {id:'',name:'',tags:[],values:{},revision:0,updatedAt:'',createdAt:''}}
const messages:Record<string,string>={password:'密码错误或无法打开库',duplicate:'库名已存在',invalid:'请检查输入和密码长度',busy:'库不可用'}
export const useStore=defineStore('library',()=>{
  const state=ref(blank()),book=ref<Book>(),busy=ref(false),error=ref(''),picker=ref(false)
  const page=ref<'items'|'tags'>('items'),selected=ref(''),filter=ref(''),term=ref('')
  let token='',timer=0,epoch=0
  const tags=computed(()=>new Map(state.value.tags.map(t=>[t.id,t])))
  const index=computed(()=>new Map(state.value.items.map(i=>[i.id,i])))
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
    if(v.target)return index.value.get(v.target)?.name||'找不到对象'
    return p.kind==='boolean'?(v.text==='true'?'是':'否'):v.text
  }
  function clear(){
    window.clearTimeout(timer)
    epoch++
    token='';book.value=undefined;state.value=blank();picker.value=true
    page.value='items';selected.value='';filter.value='';term.value='';error.value=''
  }
  async function request(url:string,data:object,session=''){
    const response=await fetch(url,{method:'POST',headers:{'Content-Type':'application/json','X-Session':session},body:JSON.stringify(data)})
    if(response.status===204)return
    const result=await response.json().catch(()=>({}))
    if(!response.ok){
      if(response.status===403&&session===token&&session)clear()
      throw new Error(result.message||messages[result.code]||(response.status===403?'会话已锁定，请重新打开':'请求失败，请检查输入'))
    }
    return result
  }
  async function run(fn:()=>Promise<void>){
    if(busy.value)return
    busy.value=true;error.value=''
    try{await fn()}catch(e){error.value=(e as Error).message}finally{busy.value=false}
  }
  function lock(){
    const old=token
    clear()
    if(old)void request('/api',{op:'lock'},old).catch(()=>{})
  }
  async function update(data:object){
    const before=epoch
    const next:Snapshot=await request('/api',{revision:state.value.revision,...data},token)
    if(epoch!==before)throw new Error('会话已关闭')
    state.value=next
    if(!tags.value.has(selected.value))selected.value=next.tags[0]?.id||''
    if(filter.value!=='-'&&!tags.value.has(filter.value))filter.value=''
    window.clearTimeout(timer)
    if(book.value?.Hidden||book.value?.Encrypted)timer=window.setTimeout(lock,600000)
  }
  async function list(reveal=false):Promise<Book[]>{return request('/libraries',{Op:'list',Reveal:reveal})}
  async function enter(b:Book,password=''){
    const result=await request('/libraries',{Op:'open',ID:b.ID,Password:password,Reveal:b.Hidden})
    lock()
    token=result.Token;book.value=result.Book
    try{await update({op:'read'})}catch(e){lock();throw e}
    picker.value=false
    page.value=state.value.tags.length||state.value.items.length?'items':'tags'
  }
  return {state,book,busy,error,picker,page,selected,filter,term,tags,tree,index,path,ancestors,display,fields,request,run,lock,update,list,enter}
})
