// Run with PLAYWRIGHT_PATH pointing to playwright-core/index.mjs when not installed locally.
import {documentHTML} from './build.mjs'
import {readFileSync,mkdirSync} from 'node:fs'
import assert from 'node:assert/strict'
const {chromium}=await import(process.env.PLAYWRIGHT_PATH || 'playwright-core')
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH})
const dir=process.env.QA_DIR||'/private/tmp/whysignage-scenes'
mkdirSync(dir,{recursive:true})
const page=await browser.newPage({viewport:{width:1080,height:356}})
const errors=[]
page.on('pageerror',err=>errors.push(String(err)))
const catalog=JSON.parse(readFileSync(new URL('catalog.json',import.meta.url)))
const html=process.env.BUILT_HTML?readFileSync(process.env.BUILT_HTML,'utf8'):documentHTML()
let payload
await page.route('**/*',route=>{
 const url=new URL(route.request().url())
 if(url.hostname==='player.test')return route.fulfill({contentType:'text/html',body:html})
 if(url.hostname==='feed.test')return route.fulfill({headers:{'Access-Control-Allow-Origin':'*'},json:payload})
 return route.abort()
})
async function load(cfg){
 const url='https://player.test/showroom.html?test='+Math.random()+'#'+encodeURIComponent(JSON.stringify(cfg))
 await page.goto(url)
 await page.evaluate(()=>document.fonts.ready)
}
const expectText=async marker=>{
 await page.waitForFunction(m=>document.querySelector('main').textContent.includes(m)&&!document.body.classList.contains('wait'),marker,{timeout:5000})
}
try{
for(const [id,spec] of Object.entries(catalog)){
 try{
 await load({id})
 await page.waitForTimeout(({retail:2500,airport:2400,ai:5100,wayfinder:3450,hours:3700,weather:3500,queue:3400,door:3200,eco:3350})[id]||650)
 const missing=await page.evaluate(()=>[...document.querySelectorAll('svg *')].flatMap(el=>[...el.attributes].map(a=>a.value.match(/^url\(#(.+)\)$/)?.[1] || (a.name==='href' && a.value.startsWith('#')?a.value.slice(1):null))).filter(key=>key&&!document.getElementById(key)))
 assert.deepEqual(missing,[])
 const boxes=await page.locator('.scene>div:visible svg:visible,#panel-rates,.board').evaluateAll(nodes=>nodes.map(el=>{const b=el.getBoundingClientRect();return [b.x,b.y,b.width,b.height].map(Math.round)}))
 assert.ok(boxes.length>=1)
 await page.screenshot({path:dir+'/'+id+'.png'})
 await load({id,panel:['rates','shape'].includes(id)?0:2})
 if(!spec.regions&&id!=='rates')assert.equal(await page.locator('.scene>div:visible').count(),1)
 payload=spec.sample
 await load({id,feed:'https://feed.test/data',interval:3,qr:spec.qr?'https://example.org/mobile':''})
 await page.waitForTimeout(250)
 const markers={rates:'1.1500',retail:'Vaso Alba',radio:'Aurora',menu:'Napoli',queue:'B 085',transit:'Roma Termini',airport:'PARIS',wayfinder:'Sala Est',door:'Orione',lead:'284',weather:'34°',hours:'Farmacia Luna',eco:'213 kWh',ai:'Vaso Bora',cap:'Esercitazione'}
 if(id==='shape')assert.equal(await page.locator('stop[offset=".42"]').first().getAttribute('stop-color'),spec.sample.color)
 else if(spec.regions){
   await expectText(spec.sample.date)
   payload={...spec.sample,date:'2027-03-26 12:00 UTC'}
   await expectText(payload.date)
 }else await expectText(markers[id])
 if(spec.qr)assert.ok(await page.locator('[data-code] path').count())
 if(id==='menu')assert.ok(!(await page.locator('main').textContent()).includes('Funghi'))
 if(id==='weather'){
   payload={snapshot:{temp_c:16,condition:'Pioggia'}}
   await expectText('16°')
   assert.equal(await page.locator('.h-cold').getAttribute('opacity'),'0')
   payload={error:'Unavailable'}
   await page.waitForSelector('body.wait',{timeout:5000})
   payload=spec.sample
   await expectText('34°')
 }
 const second={
  retail:[{price:'€ 541'},'€ 541'],radio:[{track:'Secondo brano',spot:false},'Secondo brano'],
  menu:[{items:[{name:'Ortolana',price_cents:900,available:true}]},'Ortolana'],
  queue:[{current_call:{ticket_code:'C 088',counter_name:'Desk 8'}},'C 088'],
  transit:[{snapshot:{departures:[{headsign:'Trento',departure:'14:30',platform:'5'}]}},'Trento'],
  airport:[{flights:[{city:'LONDON',scheduled_time:'17:00',gate:'C11',flight_number:'EA 222'}]},'LONDON'],
  wayfinder:[{route:1,distance:177},'177 m'],
  door:[{status:'free',room:{name:'Sala Nettuno'}},'Sala Nettuno'],
  lead:[{submissions_today:295},'295'],
  hours:[{is_open:true,local_time:'09:43',duty_venue:{venue_name:'Farmacia Tre'}},'09:43'],
  eco:[{mode:'standby',monthly:{total_kwh_saved:322}},'322 kWh'],
  ai:[{ready:false,prompt:'Disegna il fondo del mare'},'Disegna il fondo del mare'],
  cap:[{active:false},'Nessun avviso attivo'],rates:[{date:'2026-01-03',rates:{USD:'1.3050'}},'1.3050']
 }
 if(id==='shape'){
   payload={color:'#aaaaaa',speed:2}
   await page.waitForSelector('stop[stop-color="#aaaaaa"]',{state:'attached',timeout:5000})
 }else if(second[id]){
   payload=second[id][0]
   if(id==='cap')await page.getByText(second[id][1]).waitFor({timeout:5000})
   else await expectText(second[id][1])
 }
 assert.deepEqual(errors,[])
 console.log('PASS',id,JSON.stringify(boxes))
 }catch(err){console.error('FAIL',id,err.message.slice(0,240),errors.splice(0,3));process.exitCode=1}
}
}finally{await browser.close()}
