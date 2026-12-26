const ext=globalThis.browser||chrome
const el=k=>document.getElementById(k)
let token='',current='',base=''
function status(s,ready=false){
 el('state').textContent=s
 el('save').disabled=!ready
 el('download').disabled=!ready||!/^https:/.test(current)||!/\.(jpg|jpeg|png|gif|mp4|webm|mp3|ogg|flac|wav|pdf|epub|txt)$/i.test(new URL(current).pathname)
}
async function call(Op,args={}){
 const r=await fetch(base+'/capture',{method:'POST',credentials:'omit',redirect:'error',headers:{'Content-Type':'application/json',...(Op==='pair'?{}:{Authorization:'Bearer '+token})},body:JSON.stringify({Op,...args})})
 if(!r.ok)throw Error(r.status===403?'请重新配对。':'请求失败，请检查链接或在客户端查看任务。')
 return r.json()
}
async function lookup(){
 status('正在查重…')
 if(!current)return status('请打开一个 HTTP 或 HTTPS 网页。')
 if(!token){el('setup').open=true;return status('请先连接本机 Kollection。')}
 const r=await call('lookup',{URL:current})
 status(r.trash?'普通库回收站中已有此项':r.exists?'普通库已收藏':'尚未收藏 · 仅支持直接文件下载',!r.exists)
}
function safe(fn){return async()=>{try{await fn()}catch(e){status(e instanceof TypeError?'无法连接，请确认客户端和端口。':e.message);el('setup').open=true}}}
el('pair').onclick=safe(async()=>{
 const port=+el('port').value
 if(!Number.isInteger(port)||port<1||port>65535)return status('端口无效')
 base='http://127.0.0.1:'+port
 token=(await call('pair',{Code:el('code').value.trim()})).token
 el('code').value='';await ext.storage.local.set({port,token});el('setup').open=false;await lookup()
})
el('clear').onclick=safe(async()=>{token='';await ext.storage.local.clear();await lookup()})
for(const op of ['save','download'])el(op).onclick=safe(async()=>{
 status('正在提交…')
 const r=await call(op,{URL:current,Title:el('title').value})
 status(r.queued?'已加入队列，进度见客户端插件页。':r.exists?'普通库中已有此项':'已收藏到普通库')
})
safe(async()=>{
 const config=await ext.storage.local.get(['token','port'])
 token=config.token||'';el('port').value=config.port||5279;base='http://127.0.0.1:'+Number(el('port').value)
 const [tab]=await ext.tabs.query({currentWindow:true,active:true})
 if(/^https?:\/\//i.test(tab?.url||'')){current=tab.url;el('title').value=(tab.title||'').slice(0,240)}
 await lookup()
})()
