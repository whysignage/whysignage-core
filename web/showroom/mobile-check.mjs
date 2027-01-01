import {mkdirSync} from 'node:fs'
import {execFileSync} from 'node:child_process'
import assert from 'node:assert/strict'
const {chromium}=await import(process.env.PLAYWRIGHT_PATH)
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH})
const base=process.argv[2],dir=process.env.QA_DIR||'/private/tmp/why-mobile-qa'
mkdirSync(dir,{recursive:true})
try{
for(const [id,path] of Object.entries({route:'/wayfinder/pwa/bldg-hq?from=kiosk&to=room&accessible=true',menu:'/menu/osteria-moderno',queue:'/queue/join/farmacia-centrale',lead:'/q/test-form',wifi:'/q/test-wifi'})){
try{
let url=base+path
const screen=await browser.newPage({viewport:{width:1080,height:1920}})
screen.setDefaultTimeout(4000);const cfg={id,panel:3,qr:url,table:'T01'}
if(id==='menu'||id==='queue')cfg.feed=base+'/api/v1/public/'+id+'/'+path.split('/').pop()+'/state'
if(id==='route')Object.assign(cfg,{id:'wayfinder',panel:1,routeLinks:[url],qr:undefined})
if(id==='wifi')Object.assign(cfg,{id:'lead',panel:1,wifi:url})
if(id==='lead'){cfg.panel=2;cfg.feed=base+'/api/v1/public/qr/test-form/state'}; if(id==='queue')cfg.panel=1
await screen.goto(base+'/showroom.html#'+encodeURIComponent(JSON.stringify(cfg)))
await screen.waitForTimeout(700)
const qr=screen.locator('[data-code]:visible').first()
await qr.screenshot({path:dir+'/scan-'+id+'.png',timeout:3000})
url=execFileSync('python3',['-c','import cv2,sys; im=cv2.imread(sys.argv[1]); print(cv2.QRCodeDetector().detectAndDecode(cv2.copyMakeBorder(im,35,35,35,35,cv2.BORDER_CONSTANT,value=(255,255,255)))[0])',dir+'/scan-'+id+'.png']).toString().trim()
if(!url.startsWith(base+path))throw Error('QR non leggibile o destinazione errata')
console.log(id,'QR decoded',new URL(url).searchParams.has('qt')?'rotating':'standard')
const p=await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true,locale:'it-IT'})
p.setDefaultTimeout(3500)
p.on('pageerror',e=>console.log(e.message.slice(0,100)))
let r=await p.goto(url)
await p.waitForTimeout(500)
console.log(id,r.status(),await p.evaluate(()=>document.body.scrollWidth))
const shot=async label=>p.screenshot({path:dir+'/mobile-'+label+'.png',fullPage:true})
await shot(id)
if(id==='route'){
assert.match(await p.innerText('#guideArrow'),/44 m/)
await p.tap('#guideNext');assert.match(await p.innerText('#guideArrow'),/26 m/)
await p.tap('#guideNext');await p.tap('#guideNext');assert.match(await p.innerText('#guideArrow'),/0 m/)
}
if(id==='menu'){
await p.selectOption('#locSel','en');await p.selectOption('#locSel','it')
await p.tap('#lblExcludeAllergens')
const filter=p.locator('#allergenBar button').first()
await filter.tap()
assert.equal(await p.locator('#allergenBar .active').count(),1)
await filter.tap()
await p.tap('#lblExcludeAllergens')
await p.locator('.add-btn').first().tap();await p.tap('#cartBar');await p.tap('#submitOrderBtn')
await p.waitForURL('**/menu/order/**')
await p.waitForFunction(()=>stream?.readyState===1)
await p.selectOption('#splitKind','equal')
await p.waitForSelector('#checkout label input[type=checkbox][value="0"]',{timeout:5000})
await p.locator('#checkout label input[value="0"]').check()
await p.locator('#checkout input[type=number]').fill('1.50')
await p.tap('#payShare')
await p.waitForSelector('#checkout input[value="0"]:disabled',{timeout:5000})
await shot('split-bill')
const second=await browser.newPage({viewport:{width:375,height:812},isMobile:true,hasTouch:true,locale:'es-ES'})
second.setDefaultTimeout(7500)
await second.goto(p.url())
await second.waitForSelector('#checkout input[value="0"]:disabled')
await second.locator('#checkout label input[value="1"]').check()
await second.tap('#payShare')
await second.waitForFunction(()=>document.querySelector('#checkout').textContent.includes('DEMO-'))
await p.waitForFunction(()=>document.querySelector('#checkout').textContent.includes('DEMO-'),null,{timeout:8000})
await second.close()
console.log('split bill synchronized on separate mobile sessions')
await p.evaluate(()=>{
  Object.defineProperty(document,'hidden',{value:true,configurable:true})
  document.dispatchEvent(new Event('visibilitychange'))
  if(stream || request) throw Error('background tracker')
  delete document.hidden
  document.dispatchEvent(new Event('visibilitychange'))
})
await p.waitForFunction(()=>stream?.readyState===1)
await p.route('**/public/menu-order/*',async route=>{
  const response=await route.fetch()
  const data=await response.json()
  assert.ok(!data.venue.static_access_token)
  data.order.status='paid'
  await route.fulfill({json:data})
})
await p.evaluate(()=>stream.dispatchEvent(new Event('error')))
await p.waitForFunction(()=>finished() && !stream && !request)
await p.evaluate(()=>{
  start()
  if (stream || request) throw Error('paid receipt restarted')
})
}
if(id==='queue'){await p.locator('.svc').first().tap();await p.tap('#takeBtn');await p.waitForURL('**/queue/ticket/**')
await p.tap('#soundBtn')
await shot('ticket')
const call=await p.request.post(base+'/api/v1/queue/counters/'+process.argv[3]+'/call-next',{headers:{Authorization:'Bearer '+process.env.WHY_TEST_TOKEN},data:{}})
assert.equal(call.status(),200)
await p.waitForSelector('#calledAlert:visible',{timeout:14000})}
if(id==='lead'){await p.fill('[name=name]','Prova');await p.fill('[name=email]','test@example.org');await p.check('[name=consent]');await p.tap('#qr-submit-btn');await p.waitForSelector('form',{state:'hidden'})}
if(id==='wifi'){
  await screen.goto(base+'/showroom.html?direct=1#'+encodeURIComponent(JSON.stringify({...cfg,directWifi:true})))
  await screen.waitForTimeout(450)
  await qr.screenshot({path:dir+'/scan-direct.png'})
  const result=execFileSync('python3',['-c','import cv2,sys; print(cv2.QRCodeDetector().detectAndDecode(cv2.imread(sys.argv[1]))[0])',dir+'/scan-direct.png']).toString()
  assert.ok(result.startsWith('WIFI:')&&result.includes('Rete Demo'))
}
await p.waitForTimeout(450);await shot(id+'-done')
assert.equal(r.status(),200);assert.equal(await p.evaluate(()=>document.body.scrollWidth),390);console.log(id,'ok')
}catch(e){console.log('FAIL',id,e.name,e.message.split('\n')[0].replace(/https?:\/\/\S+/g,'[url]'));process.exitCode=1}
}
const staff=await browser.newPage({viewport:{width:390,height:844},isMobile:true,hasTouch:true,locale:'it-IT'})
staff.setDefaultTimeout(7500)
staff.on('pageerror',err=>console.log(err.message.slice(0,100)))
await staff.goto(base+'/?staff=payments')
await staff.fill('#auth-email','admin@whysignage.com')
await staff.fill('#auth-password','supersecret123')
await staff.tap('form button[type=submit]')
await staff.waitForSelector('article')
assert.equal(await staff.evaluate(()=>localStorage.getItem('whysignage_jwt')),null)
assert.match(await staff.locator('article').first().innerText(),/DEMO/)
await staff.tap('article summary')
await staff.waitForSelector('article fieldset')
assert.equal(await staff.evaluate(()=>document.body.scrollWidth),390)
await staff.screenshot({path:dir+'/staff-checkout.png',fullPage:true})
await staff.reload()
await staff.waitForSelector('#auth-password')
assert.equal(await staff.locator('article').count(),0)
console.log('staff board login, layout and refresh lock ok')
}finally{await browser.close()}
