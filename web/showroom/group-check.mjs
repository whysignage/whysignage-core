import {mkdirSync,readFileSync} from 'node:fs'
import assert from 'node:assert/strict'
const {chromium}=await import(process.env.PLAYWRIGHT_PATH || 'playwright-core')
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH})
const dir=process.env.QA_DIR||'/private/tmp/whysignage-scenes'
mkdirSync(dir,{recursive:true})
const page=await browser.newPage({viewport:{width:1440,height:940},locale:'it-IT'})
page.setDefaultTimeout(5000)
const errors=[]
page.on('pageerror',err=>errors.push(String(err)))
const base=process.env.WHY_URL
const catalog=JSON.parse(readFileSync(new URL('catalog.json',import.meta.url)))
const token=process.env.WHY_TEST_TOKEN
await page.addInitScript(value=>{if(window===window.top && location.pathname==='/')localStorage.setItem('whysignage_jwt',value)},token)
try{
 await page.goto(base)
 await page.getByRole('button',{name:'Modelli pronti'}).first().click()
 const modal=page.getByRole('dialog',{name:'Modelli pronti'})
 await modal.getByRole('button',{name:catalog.wayfinder.title,exact:true}).click()
 await modal.getByLabel('Schermo',{exact:false}).first().selectOption('4')
 await modal.locator('select').filter({has:page.locator('option[value="villa"]')}).first().selectOption('villa')
 await modal.getByRole('button',{name:'Crea tre modelli'}).click()
 await modal.waitFor({state:'hidden',timeout:12000})
 const headers={Authorization:'Bearer '+token}
 const playlists=await (await page.request.get(base+'/api/v1/playlists',{headers})).json()
 const screens=[]
 for(const [i,name] of ['Sinistro','Centrale','Destro'].entries()){
   const item=playlists.find(p=>p.name==='Percorsi · '+name).items[0]
   const cfg=JSON.parse(decodeURIComponent(new URL(item.url).hash.slice(1)))
   assert.equal(!!cfg.writer,i===0)
   const p=await browser.newPage({viewport:i===1?{width:1920,height:1080}:{width:1080,height:1920}})
   p.setDefaultTimeout(7500)
   await p.goto(item.url)
   await p.locator('[data-destination="hall"]').waitFor()
   screens.push(p)
 }
 await screens[0].getByRole('button',{name:'Portico est'}).click()
 for(const [i,p] of screens.entries()){
   await p.locator('[data-destination="east"]').waitFor()
   await p.screenshot({path:dir+'/villa-'+(i+1)+'.png'})
 }
 await screens[0].getByAltText('Percorso sul telefono').screenshot({path:dir+'/villa-qr.png'})
 assert.equal(await screens[1].locator('svg image').count(),1)
 assert.equal(await screens[1].locator('figure svg line').count(),4)
 assert.match(await screens[2].innerText('strong'),/24 m/)
 assert.deepEqual(errors,[])
} catch(err){
 await page.screenshot({path:dir+'/group-failure.png'})
 throw err
} finally {await browser.close()}
