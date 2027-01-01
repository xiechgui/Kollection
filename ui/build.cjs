const fs = require('node:fs')
const {execFileSync} = require('node:child_process')
async function build() {
  execFileSync(process.execPath, ['node_modules/vue-tsc/bin/vue-tsc.js','--noEmit'], {stdio:'inherit'})
  const {build} = await import('vite')
  const {default:vue} = await import('@vitejs/plugin-vue')
  await build({
    root:'ui', plugins:[vue()],
    define:{__VERSION__:JSON.stringify(fs.readFileSync('VERSION','utf8').trim())},
    build:{outDir:'../webdist',emptyOutDir:true}
  })
}
module.exports = build
if(require.main===module) build().catch(e=>{console.error(e);process.exit(1)})
