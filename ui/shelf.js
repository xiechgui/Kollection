const oldKey=ref(''),books=ref([]),currentBook=ref(null),bookMode=ref('list'),bookDraft=ref({}),bookError=ref(''),bookBusy=ref(false),reveal=ref(false),repeatKey=ref('')
 const bookName=Vue.computed(()=>currentBook.value?.Name||'选择收藏库')
 const protectedBook=Vue.computed(()=>currentBook.value?.Hidden||currentBook.value?.Encrypted)
 const canPair=Vue.computed(()=>currentBook.value?.ID==='public'&&!protectedBook.value)
 const newKey=Vue.computed(()=>bookDraft.value.Encrypted&&['create','encrypt','rekey'].includes(bookMode.value))
 function bookForm(mode,b={}){
  bookMode.value=mode;bookDraft.value={Name:'',Encrypted:false,Hidden:false,...b}
  if(mode==='encrypt')bookDraft.value.Encrypted=!b.Encrypted
  oldKey.value=pw.value=repeatKey.value=bookError.value=''
  Vue.nextTick(()=>document.querySelector('.libraryDialog form input:not([type=checkbox])')?.focus())
 }
 function changeEncryption(rekey){
  const b=books.value.find(x=>x.ID===bookDraft.value.ID)
  if(!b||b.Name!==bookDraft.value.Name||b.Hidden!==bookDraft.value.Hidden||b.Startup!==bookDraft.value.Startup||b.Archived!==bookDraft.value.Archived){
   bookError.value='请先保存库名称和隐藏设置，再单独调整加密。';return
  }
  bookForm(rekey?'rekey':'encrypt',b)
 }
 function clearBooks(){books.value=[];reveal.value=bookBusy.value=false;bookForm('list')}
 function dismissAuth(){
  if(bookBusy.value)return
  if(bookMode.value!=='list'){bookForm('list');return}
  if(token.value){clearBooks();auth.value=false}
 }
 function bookShortcut(){
  if(protectedBook.value){lock();return}
  if(auth.value)dismissAuth()
  else if(!edit.value&&!detail.value&&!studio.value&&!manager.value&&!intake.value)showBooks(!remote)
 }
 const library=requestLibrary
 async function bookAction(fn){
  if(bookBusy.value)return
  const g=generation
  bookBusy.value=true;bookError.value=''
  try{await fn(g)}catch(e){
   if(g===generation){
    bookError.value=({busy:'请等待后台任务结束后重试。',password:'密码不正确，请重新输入。',duplicate:'此库名已使用，请换一个名称。'})[e.message]||'操作失败，请刷新列表，检查密码和可用磁盘空间。'
    auth.value=true
   }
  }finally{if(g===generation)bookBusy.value=false}
 }
 function showBooks(all=false){
  if(bookBusy.value)return
  menu.value=false;clearBooks();auth.value=true;reveal.value=all
  return bookAction(async g=>{
   const list=await library('list',{Reveal:all})
   if(g===generation)books.value=list
  })
 }
 async function enterBook(g,b,Password,guide=false){
  const {Token,Book}=await library('open',{ID:b.ID,Password,Reveal:b.Hidden})
  if(g!==generation){api('lock',{},Token).catch(()=>{});return}
  const t=token.value
  reset()
  if(t)api('lock',{},t).catch(()=>{})
  currentBook.value=Book;token.value=Token;arm()
  await Promise.all([refresh(),loadHomeTemplates(guide&&!remote),listDrafts()])
 }
 function bootBooks(guide=false){
  return bookAction(async g=>{
   const list=await library('list')
   if(g!==generation)return
   const home=startupLibrary(list)
   if(home)await enterBook(g,home,'',guide)
   else{books.value=list;auth.value=true}
  })
 }
 function chooseBook(b){
  if(b.ID===currentBook.value?.ID)return dismissAuth()
  if(b.Encrypted)return bookForm('open',b)
  return bookAction(g=>enterBook(g,b,''))
 }
 const bookEvents=window.BroadcastChannel?new BroadcastChannel('kollection-library-settings'):null
 if(bookEvents)bookEvents.onmessage=e=>{
  if(e.data===currentBook.value?.ID){reset();bootBooks()}
 }
 function saveBook(){
  const mode=bookMode.value,{ID,Name,Encrypted,Hidden,Startup,Archived}=bookDraft.value,OldPassword=oldKey.value
  const Password=Encrypted||mode==='encrypt'?pw.value:''
  if(newKey.value&&Array.from(Password).length<12){bookError.value='密码至少需要 12 个字符。';return}
  if(newKey.value&&Password!==repeatKey.value){bookError.value='两次输入的密码不一致。';return}
  if(mode==='edit'&&Archived&&!books.value.find(b=>b.ID===ID)?.Archived&&!confirm('归档后将退出并隐藏该库，保留所有文件。继续？'))return
  oldKey.value=pw.value=repeatKey.value=''
  return bookAction(async g=>{
   if(mode==='open')return enterBook(g,{ID,Hidden},Password)
   const b=await library(mode==='rekey'?'encrypt':mode,{ID,Name,Hidden,Startup,Archived,Encrypted,Password,OldPassword,Reveal:reveal.value})
   if(g!==generation)return
   if(mode==='create'){bookForm('list');return enterBook(g,b,Password)}
   bookEvents?.postMessage(ID)
   if(ID===currentBook.value?.ID)reset()
   else bookBusy.value=false
   await showBooks()
  })
 }
 function lock(){
  const t=token.value,flushed=writeDraft()
  reset();if(t)flushed.finally(()=>api('lock',{},t).catch(()=>{}))
  bootBooks()
 }
