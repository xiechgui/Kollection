const backupKey=ref(''),backupPanel=ref(false),backupList=ref([]),snapshot=ref(''),secret=ref(''),backupMsg=ref('')
 function clearBackup(){backupPanel.value=false;backupList.value=[];backupKey.value=secret.value=snapshot.value=backupMsg.value=''}
 async function backups(op){
  const g=generation
  if(op==='restore'&&(!snapshot.value||!confirm('恢复 '+snapshot.value+' 将替换当前库，恢复前会自动备份。请先关闭其他页面。继续？')))return
  const Password=secret.value,SnapshotPassword=backupKey.value;secret.value=backupKey.value=''
  try{
   const data=await api(op,{Snapshot:snapshot.value,Password,SnapshotPassword:op==='restore'?SnapshotPassword:''})
   if(g!==generation)return
   if(op==='restore'){bookEvents?.postMessage(currentBook.value.ID);reset();await bootBooks();msg.value='已恢复，请重新打开其他标签页。';return}
   backupPanel.value=true;backupList.value=data;snapshot.value=data[0]||'';backupMsg.value=op==='backup'?'备份已保存。':''
  }catch{if(g===generation)backupMsg.value='请检查密码、备份文件及磁盘空间，或等待扫描结束。'}
 }
