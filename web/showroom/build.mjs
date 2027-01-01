// The same document runs in preview, web players and portable HTML5 bundles.
import { readFileSync } from 'node:fs'
const read = file => readFileSync(new URL(file, import.meta.url), 'utf8')
export function documentHTML() {
  const font = readFileSync(new URL('./archivo-latin-standard-normal.woff2', import.meta.url)).toString('base64')
  const sources = ['../node_modules/qrcode-generator/dist/qrcode.js','motion.js','boards.js','group.js','display.js'].map(read)
  return `<!doctype html><html lang="it"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="referrer" content="no-referrer"><title>WhySignage · Scene</title>
<style>@font-face{font-family:Archivo;font-weight:100 900;src:url(data:font/woff2;base64,${font})}${read('style.css')}</style>
<body><!--${[read('LICENSE'),read('OFL-Archivo.txt')].join('\n').replaceAll('--','—')}-->${read('defs.svg')}<main></main><output hidden></output><script>
const art=${read('art.json').replaceAll('<','\\u003c')};
const catalog=${read('catalog.json').replaceAll('<','\\u003c')};
${sources.join('\n;\n')}
</script></body></html>`
}
export default function showroom(){
  return {
    name:'whysignage-showroom',
    configureServer(server){
      server.middlewares.use('/showroom.html',(_,res)=>{
        res.setHeader('Content-Type','text/html; charset=utf-8')
        res.end(documentHTML())
      })
    },
    generateBundle(){this.emitFile({type:'asset',fileName:'showroom.html',source:documentHTML()})}
  }
}
