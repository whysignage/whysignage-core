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
await page.route('**/*',route=>{
 if(route.request().url().startsWith(base+'/api/v1/public/boards/')){
   const id=new URL(route.request().url()).pathname.split('/')[5]
   return route.fulfill({headers:{'Access-Control-Allow-Origin':'*'},json:catalog[id].sample})
 }
 if(route.request().url().startsWith(base+'/api/v1/public/reference-rates/ecb'))return route.fulfill({headers:{'Access-Control-Allow-Origin':'*'},json:catalog.rates.sample})
 return route.request().url().startsWith(base+'/')?route.continue():route.abort()
})
try{
 const room=await page.request.post(base+'/api/v1/ops/rooms',{headers:{Authorization:'Bearer '+token},data:{name:'Sala Vega',slug:'sala-vega',qr_instant_book:true}})
 assert.equal(room.status(),201)
 await page.goto(base)
 await page.getByRole('button',{name:'Modelli pronti'}).first().click()
 const library=page.getByRole('button',{name:'Modelli pronti'}).last()
 const modal=page.getByRole('dialog',{name:'Modelli pronti'})
 for(const [id,spec] of Object.entries(catalog)){
  if(id!=='retail')await library.click()
  await modal.getByRole('button',{name:spec.title,exact:true}).click()
  if(id==='menu'){
    await modal.getByText('Personalizza contenuti').click()
    await modal.getByLabel('In evidenza').fill('Piadina')
    await modal.getByLabel('Includi una copia',{exact:false}).check()
  }
  if(id==='door'){
    await modal.getByText('Collega dati').click()
    await modal.getByLabel('Sorgenti WhySignage').selectOption('sala-vega')
  }
  if(id==='weather'){
    await modal.getByText('Collega dati').click()
    await modal.getByText('Usa località').click()
  }
  const frame=modal.frameLocator('iframe')
  await frame.locator('#panel-'+id).waitFor()
  if(id==='menu')await frame.getByText('Piadina').waitFor()
  if(id==='door')await frame.getByText('Sala Vega',{exact:true}).first().waitFor()
  if(id==='weather'){
    await frame.getByText('32.5°').waitFor()
    await frame.getByText(/MET Norway/).waitFor()
    await modal.getByText('Collega dati').click()
    await page.screenshot({path:dir+'/editor-weather.png'})
  }
  if(spec.regions)await frame.locator('article').first().waitFor()
  if(id==='rates')await frame.getByText('1.1500').waitFor()
  if(id==='retail')await page.waitForTimeout(2600)
  if(id==='menu')await modal.getByText('Personalizza contenuti').click()
  if(id==='retail'||id==='menu')await page.screenshot({path:dir+'/editor-'+id+'.png'})
  await modal.getByText('Crea modello',{exact:true}).click()
  await modal.waitFor({state:'hidden'})
  await page.waitForTimeout(100)
  console.log('Created',id)
 }
 const list=async key=>{
   const res=await page.request.get(base+'/api/v1/'+key,{headers:{Authorization:'Bearer '+token}})
   assert.ok(res.ok())
   return res.json()
 }
 const playlists=await list('playlists'),templates=await list('templates')
 for(const [id,spec] of Object.entries(catalog)){
   const template=templates.find(t=>t.name===spec.title)
   const pl=playlists.find(p=>p.id===template.zones[0].playlist_id)
   const item=pl.items[0]
   assert.equal(item.type,'web')
   if(id==='menu'){
     assert.ok(item.media_id)
     const zipIndex=await page.request.get(base+'/api/v1/media/html5/'+item.media_id+'/index.html',{headers:{Authorization:'Bearer '+token}})
     assert.ok(zipIndex.ok())
     await page.setContent(await zipIndex.text())
     await page.getByText('Piadina').waitFor()
   }
   await page.goto(item.url)
   await page.locator('#panel-'+id).waitFor()
   if(id==='menu')await page.getByText('Piadina').waitFor()
   if(id==='weather')await page.getByText('32.5°').waitFor()
   if(id==='door'){
     await page.getByText('Sala Vega',{exact:true}).first().waitFor()
     const result=page.waitForResponse(r=>r.url().endsWith('/sala-vega/book')&&r.request().method()==='POST')
     await page.getByText('Prenota 30 min',{exact:true}).click()
     assert.equal((await result).status(),201)
     await page.locator('.door-busy[opacity="1"]').first().waitFor()
   }
   await page.goto('about:blank')
 }
 assert.deepEqual(errors,[])
} catch(err){
 await page.screenshot({path:dir+'/blocked.png'})
 console.error(errors,(await page.locator('body').innerText()).slice(-450))
 throw err
}finally{await browser.close()}
