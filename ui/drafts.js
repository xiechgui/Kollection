const draftList=ref([]),draftID=ref(''),draftHint=ref('')
 let docKey='',draftTimer,draftQueue=Promise.resolve(),lastPing=0,dirtyText=false
 function startDraft(){
  clearTimeout(draftTimer);dirtyText=false;draftHint.value=''
  docKey=crypto.randomUUID().replaceAll('-','')
 }
 function resetDrafts(){
  clearTimeout(draftTimer);docKey='';draftList.value=[];draftID.value=draftHint.value='';dirtyText=false;lastPing=0
 }
 async function listDrafts(){
  if(remote||!token.value)return
  const g=generation
  try{
   const data=await api('drafts')
   if(g===generation&&Array.isArray(data)){draftList.value=data;draftID.value=data[0]?.ID||''}
  }catch{if(g===generation)msg.value='无法读取草稿列表。'}
 }
 function scheduleDraft(){
  if(!edit.value||!docKey)return
  dirtyText=true;draftHint.value='正在保存文字草稿…'
  clearTimeout(draftTimer);draftTimer=setTimeout(writeDraft,550)
 }
 function writeDraft(){
  clearTimeout(draftTimer)
  if(!dirtyText||!edit.value||!docKey)return draftQueue
  dirtyText=false
  const Key=docKey,t=token.value
  const Value=JSON.stringify({Item:draft.value,URL:urlDraft.value,Cast:cast.value,Preset:preset.value})
  draftQueue=draftQueue.then(()=>api('draftWrite',{Key,Value},t)).then(()=>{
   if(Key===docKey&&!dirtyText)draftHint.value='文字草稿已保存 · 新附件需重新选择'
  }).catch(()=>{if(Key===docKey){dirtyText=true;draftHint.value='草稿保存失败，请及时手动保存。'}})
  return draftQueue
 }
 function finishDraft(){
  clearTimeout(draftTimer)
  const Key=docKey,t=token.value,g=generation
  docKey='';dirtyText=false;draftHint.value=''
  if(Key&&t)draftQueue=draftQueue.then(()=>api('draftDelete',{Key},t)).then(()=>{if(g===generation)return listDrafts()}).catch(()=>{if(g===generation)msg.value='草稿清理失败，可在列表中手动删除。'})
 }
 async function recoverDraft(){
  const Key=draftID.value,g=generation
  try{
   const saved=JSON.parse(await api('draftRead',{Key}))
   if(g!==generation||edit.value)return
   const d=saved.Item
   delete d.Private // pre-0.19 drafts
   begin(d);docKey=Key;before.value=null;autoType=false
   urlDraft.value=saved.URL||'';cast.value=saved.Cast||'';preset.value=saved.Preset||'通用'
   draftHint.value='已恢复文字草稿 · 请重新选择未保存的附件'
  }catch{if(g===generation)msg.value='草稿读取失败。'}
 }
 async function removeDraft(){
  if(!confirm('永久删除这份草稿？'))return
  const g=generation
  try{await api('draftDelete',{Key:draftID.value});if(g===generation)listDrafts()}catch{if(g===generation)msg.value='删除失败。'}
 }
 function userActivity(){
  if(!protectedBook.value||!token.value)return
  arm()
  if(Date.now()-lastPing<30000)return
  lastPing=Date.now()
  const g=generation
  api('keepAlive').catch(e=>{if(g===generation&&e.status===403)lock()})
 }
 for(const type of ['input','keydown','pointerdown','wheel'])addEventListener(type,userActivity,{passive:true})
 document.addEventListener('visibilitychange',()=>{if(document.hidden)writeDraft()})
