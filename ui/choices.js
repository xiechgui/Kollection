const studio=ref(false),firstSetup=ref(false),tplTab=ref('预置'),tplSearch=ref(''),enabledTypes=ref([]),homeState=ref(null),dataDir=ref('')
let choiceNo=0
const activeGroups=Vue.computed(()=>Object.fromEntries(Object.entries(typeGroups).map(([group,keys])=>[group,keys.filter(k=>enabledTypes.value.includes(k))]).filter(([,keys])=>keys.length)))
const quickTemplates=Vue.computed(()=>{
 const s=homeState.value
 if(!s)return []
 return [...s.Custom.map(b=>({value:'custom-'+b.ID,name:b.Name})),...s.Enabled.map(k=>({value:k,name:k}))].slice(0,6)
})
const presetCards=Object.entries(typeGroups).flatMap(([Group,keys])=>keys.filter(k=>k!=='通用').map(Name=>({
 Name,Group,Tags:blueprints[Name][0],Layout:['笔记','写作'].includes(Name)?'正文':'标准',Roles:[],
 Fields:blueprints[Name][1].split(' ').map(name=>({Name:name,Kind:name.endsWith('日期')?'日期':'文本',Value:''}))
})))
const studioCards=Vue.computed(()=>{
 const q=tplSearch.value.toLowerCase()
 return (tplTab.value==='预置'?presetCards:designs.value).filter(b=>[b.Name,b.Tags,...b.Fields.map(f=>f.Name),...b.Roles].join(' ').toLowerCase().includes(q))
})
function tidyTemplate(b){return {...b,Roles:b.Roles||[],Fields:b.Fields||[]}}
function useChoices(data){
 if(typeof data.Media==="boolean")mediaEnabled.value=data.Media
 const s={Enabled:(data.Enabled||[]).filter(k=>presetCards.some(c=>c.Name===k)),Custom:(data.Custom||[]).map(tidyTemplate),First:!!data.First}
 if(data.DataDir)dataDir.value=data.BackupDir||data.DataDir+'\\backups'
 homeState.value=s
 enabledTypes.value=[...s.Enabled];designs.value=[...s.Custom]
}
function resetChoices(){
 choiceNo++;studio.value=false;firstSetup.value=false;tplSearch.value='';homeState.value=null;enabledTypes.value=[];designs.value=[]
}
async function loadHomeTemplates(guide=false){
 if(remote)return
 const n=++choiceNo,g=generation
 try{
  const data=await api('templateState',{})
  if(g!==generation||n!==choiceNo||edit.value||studio.value||!data)return
  useChoices(data)
  if(guide&&data.First&&!auth.value&&!manager.value&&!intake.value&&!detail.value)openStudio(true)
 }catch{if(g===generation&&n===choiceNo)msg.value='读取模板失败，可在侧栏重新打开模板管理。'}
}
function openStudio(initial=false){
 if(remote||designBusy.value)return
 menu.value=false;tplSearch.value='';designError.value=''
 if(!edit.value)draft.value={}
 firstSetup.value=initial;studio.value=true
 tplTab.value=initial||!designs.value.length?'预置':'自定义'
 if(!initial)loadDesigns(draft.value)
 Vue.nextTick(()=>document.querySelector('.studioHead button')?.focus({preventScroll:true}))
}
async function writeChoice(op,Key='',Replace=false){
 if(designBusy.value)return false
 const d=draft.value,n=++choiceNo
 designBusy.value=true;designError.value=''
 try{
  const data=await api(op,{Key,Replace})
  if(n!==choiceNo||d!==draft.value)return false
  useChoices(data);arm();return true
 }catch{if(d===draft.value)designError.value='设置没有保存，请重试。';return false}
 finally{if(d===draft.value)designBusy.value=false}
}
async function togglePreset(k){
 if(await writeChoice('setPreset',k,!enabledTypes.value.includes(k))){
  if(edit.value&&preset.value===k&&!enabledTypes.value.includes(k))preset.value='通用'
 }
}
async function finishStudio(){
 if(designBusy.value)return
 if(firstSetup.value&&!await writeChoice('finishSetup'))return
 studio.value=false;firstSetup.value=false;tplSearch.value='';designError.value=''
 if(!edit.value)draft.value={}
}
function copyPreset(b){manageDesign({...b,Name:b.Name+' · 副本'})}
function manageDesign(b){
 if(designBusy.value)return
 designError.value=''
 design.value=b?{...JSON.parse(JSON.stringify(b)),RoleText:b.Roles.join(' ')}:{Name:'',Tags:'',Fields:[],Layout:'标准',RoleText:''}
 Vue.nextTick(()=>{document.querySelector('.editor')?.scrollTo(0,0);document.querySelector('.templatePanel input')?.focus()})
}
async function loadDesigns(d,selected=''){
 const n=++choiceNo
 try{
  const data=await api('templateState',{})
  if(n!==choiceNo||d!==draft.value||!data)return
  useChoices(data)
  if(d.Display)customID.value=designs.value.find(b=>b.Name===d.Display.Name)?.ID||0
  if(selected){selectDesign(selected);return}
  if(edit.value&&!d.Display&&autoType&&parsed.value)sourceChanged()
 }catch{if(d===draft.value){designError.value=msg.value='模板读取失败，请重新打开。'}}
}
function selectDesign(value){
 if(!value.startsWith('custom-'))return switchType(value)
 const b=designs.value.find(x=>x.ID===Number(value.slice(7)))
 if(!b)return
 switchType('通用')
 const d=draft.value
 customID.value=b.ID
 const tags=d.Tags.split(/\s+/).filter(Boolean)
 autoTag=b.Tags.split(/\s+/).filter(t=>t&&!tags.includes(t)).join(' ')
 d.Tags=[...tags,autoTag].filter(Boolean).join(' ')
 d.Display={Name:b.Name,Layout:b.Layout,Roles:[...b.Roles]}
 for(const f of b.Fields)if(!d.Fields.some(x=>x.Name===f.Name))d.Fields.push({...f,optional:true,Value:f.Kind==='布尔'?'否':''})
 role.value=b.Roles[0]||''
}
async function changeDesign(remove){
 const d=draft.value,b=design.value
 if(!b||designBusy.value)return
 if(remove&&!confirm('删除模板「'+b.Name+'」？已保存的条目保持不变。'))return
 designBusy.value=true;designError.value=''
 try{
  const Template={...b,Roles:[...new Set(b.RoleText.split(/[\s,，、]+/).filter(Boolean))]}
  const res=await api(remove?'removeTemplate':'saveTemplate',{Template})
  if(d!==draft.value)return
  designs.value=designs.value.filter(x=>x.ID!==res.ID)
  if(remove){
   if(customID.value===res.ID)customID.value=0
   design.value=null
  }else{
   designs.value.push(tidyTemplate(res))
   if(edit.value){
    selectDesign('custom-'+res.ID)
    readCatalog(d);studio.value=false
   }else tplTab.value='自定义'
   design.value=null
  }
  tplSearch.value=''
  homeState.value={Custom:[...designs.value],Enabled:[...enabledTypes.value]}
  arm()
 }catch{if(d===draft.value)designError.value='操作失败，请检查默认标签、重名或属性类型冲突。'}
 finally{if(d===draft.value)designBusy.value=false}
}
const emptyCatalog=()=>({Paths:[],Props:[],Relations:[]})
const blankRule=()=>({Name:'',Kind:'文本',Mode:'单值',Position:0,Initial:'',Section:'',Caption:'',Choices:'',Required:false,Role:'',TargetTag:'',Inverse:'',Multiple:false})
const manager=ref(false),schemaData=ref(emptyCatalog()),ownerPath=ref(''),ownerRole=ref(''),ruleTab=ref('属性'),config=ref(blankRule()),ruleMessage=ref(''),ruleBusy=ref(false)
