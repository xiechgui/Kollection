// Build the same offline page for Go embedding and layout checks.
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=file=>fs.readFileSync(file,'utf8')
const components=["media-tools","library-manager","batch-import","schema-manager","item-editor","item-detail","draft-list","library-backup"]
function build(){
 execFileSync(process.execPath,[require.resolve('typescript/bin/tsc'),'--strict','--skipLibCheck','--target','es2021','--module','none','--outFile','ui/client.generated.js','ui/client.ts'],{stdio:'inherit'})
 const registrations=components.map(name=>{
  const html=JSON.stringify(read('ui/'+name+'.html')).replaceAll('<','\\u003c')
  return 'app.component('+JSON.stringify(name)+',{template:'+html+',setup(){return Vue.inject("workspace")}})'
 }).join('\n')
 const expand=source=>source.replace(/@@([\w.-]+)@@/g,(_,name)=>{
  if(name==='components')return registrations
  return expand(read('ui/'+(name==='client.ts'?'client.generated.js':name)))
 })
 const page=expand(read('index.html'))
 if(page.includes('@@'))throw Error('unresolved include')
 for(const m of page.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g))new Function(m[1])
 return page
}
module.exports=build
if(require.main===module)fs.writeFileSync('ui.generated.html',build())
