// Configuration is data only. Only the bundled, trusted artwork is parsed as HTML.
(() => {
  const root = document.querySelector('main'), notice = document.querySelector('output')
  const offline = (label='Dati non disponibili') => {
    document.body.classList.add('wait')
    notice.textContent=label
    notice.hidden=false
  }
  let cfg
  try { cfg=JSON.parse(decodeURIComponent(location.hash.slice(1))) } catch { return offline('Seleziona un modello in WhySignage') }
  if (!cfg || !Object.hasOwn(art,cfg.id)) return offline()
  const nativeGroup=cfg.id==='wayfinder' && !!cfg.group
  if(nativeGroup && cfg.site){
    offline('Connessione…')
    const start=()=>buildingScreen(cfg,root,offline).catch(()=>{offline();setTimeout(start,5000)})
    start()
    return
  }
  const id=cfg.id, spec=catalog[id], connected=nativeGroup||!!cfg.feed
  const safeURL = value => {
    if (!value) return ''
    const url=new URL(value)
    if (url.username || url.password || !(url.protocol==='https:' ||
      (url.protocol==='http:' && ['localhost','127.0.0.1'].includes(url.hostname)))) throw Error('URL non valido')
    return url.href
  }
  root.innerHTML=art[id]
  const scene=root.firstElementChild
  const all=selector=>Array.from(scene.querySelectorAll(selector))
  const texts=all('text')

  const panels=all(':scope > div')
  if (!spec.regions && cfg.panel && id!=='shape'){
    scene.classList.add('single')
    all(':scope > div > svg').forEach(svg=>svg.setAttribute('preserveAspectRatio','xMidYMid meet'))
    panels.forEach((p,i)=>{p.hidden=i+1!==cfg.panel})
  }
  if (id==='cap' && !connected) {
    const badge=document.createElement('div')
    badge.className='badge'
    badge.textContent='ESERCITAZIONE'
    document.body.append(badge)
  }
  const set=(i,value)=>{
    if (texts[i] && ['number','string'].includes(typeof value)) texts[i].textContent=String(value).slice(0,200)
  }
  const put=(name,value)=>spec.fields[name]?.indexes.forEach(i=>set(i,value))
  const applyFields=data=>{
    for (const key of Object.keys(spec.fields)) put(key,data[key])
  }
  const custom=cfg.values || {}
  if(/^#[a-f0-9]{6}$/i.test(cfg.accent)&&/^#[a-f0-9]{6}$/i.test(cfg.original)){
    const target=cfg.original
    for(const element of document.querySelectorAll('svg *')){
      for(const attr of ['fill','stroke','stop-color']){
        if(element.getAttribute(attr)===target)element.setAttribute(attr,cfg.accent)
      }
    }
  }
  const widths=new Map()
  function fit(){
    for(const [el,w] of widths){
      el.removeAttribute('textLength')
      if(w>0 && el.getComputedTextLength()>w){
        el.setAttribute('lengthAdjust','spacingAndGlyphs')
        el.setAttribute('textLength',w)
      }
    }
  }
  for(const el of texts){
    const w=el.getComputedTextLength()
    const svg=el.ownerSVGElement
    const x=Number(el.getAttribute('x'))
    const anchor=el.getAttribute('text-anchor')
    const room=anchor==='middle'?2*Math.min(x,svg.viewBox.baseVal.width-x):anchor==='end'?x:svg.viewBox.baseVal.width-x
    if(w>0)widths.set(el,Math.max(w,Math.min(w*1.35,room-36)))
  }
  if(id==='lead')widths.set(texts[7],436)
  document.fonts.ready.then(fit)
  let state={}, fixedTime, started=performance.now(), choice=null
  const shared=nativeGroup || id==='wayfinder' && connected && cfg.shareRoute===true
  let sending=false
  function frame(now){
    const t=Math.max(0,now-started)*Math.max(.25,Math.min(3,Number(cfg.speed)||1))
    let ms=fixedTime ?? t
    if (id==='wayfinder' && (choice!=null || state.route!=null))
      ms=6000*(choice ?? (Number.isInteger(state.route) && state.route>=0 && state.route<4 ? state.route : 0))+Math.min(5300,t+1400)
    if (id!=='airport' || !state.flights) DRAW[id]?.(ms)
    if (id==='weather') {
      const temp=state.snapshot?.temp_c ?? state.temperature
      const threshold=Number(cfg.threshold ?? 28)
      const n=temp ?? Math.floor(26+3*ease(part(t%6000/1000,.4,2.6)))
      if (temp!=null || threshold!==28) {
        set(1,n+'°')
        const h=Math.min(500,Math.max(0,(n-20)*43.75))
        const merc=scene.querySelector('.h-merc')
        merc.setAttribute('y',830-h)
        merc.setAttribute('height',h)
        const hot=n>threshold
        all('.h-warm').forEach(el=>el.setAttribute('opacity',+!hot))
        all('.h-cold').forEach(el=>el.setAttribute('opacity',+hot))
        scene.querySelector('.h-on').setAttribute('opacity',+hot)
        fade(all('.h-st'),+hot)
      }
    }
    if (id==='eco' && state.mode) {
      const m=state.monthly || {}
      set(5,state.local_time || new Date().toLocaleTimeString('it',{hour:'2-digit',minute:'2-digit',timeZone:state.timezone||'UTC'}))
      set(14,(state.target_brightness_pct ?? '—')+'%')
      set(17,(m.total_kwh_saved ?? '—')+' kWh')
      set(18,'€ '+(m.total_eur_saved ?? '—'))
      set(19,(m.total_co2_kg_saved ?? '—')+' kg CO₂')
    }
    if(id==='hours' && state.local_time) set(7,state.local_time)
    if(id==='wayfinder' && state.distance!=null) set(22,state.distance+' m')
    if(fixedTime==null || id==='wayfinder') raf=requestAnimationFrame(frame)
  }
  let raf
  function drawQR(rect,link,official){
    if (!rect) return
    const box=rect.getBBox()
    let overlay=rect.parentNode.querySelector('[data-code]')
    if(!overlay){
      overlay=document.createElementNS(rect.namespaceURI,'g')
      overlay.dataset.code='qr'
      rect.parentNode.append(overlay)
    }
    overlay.replaceChildren()
    const svg=(tag,attrs)=>{
      const el=document.createElementNS(rect.namespaceURI,tag)
      for(const [k,v] of Object.entries(attrs)) el.setAttribute(k,v)
      overlay.append(el)
      return el
    }
    svg('rect',{x:box.x,y:box.y,width:box.width,height:box.height,fill:'white'})
    if(official){
      svg('image',{x:box.x,y:box.y,width:box.width,height:box.width,href:official})
      return
    }
    if (!link) return
    const qr=qrcode(0,'M')
    qr.addData(safeURL(link))
    qr.make()
    const n=qr.getModuleCount(),unit=box.width/(n+8)
    let path=''
    for(let y=0;y<n;y++) for(let x=0;x<n;x++) if(qr.isDark(y,x))path+='M'+x+' '+y+'h1v1h-1z'
    svg('path',{d:path,fill:'#071123',transform:'translate('+(box.x+unit*4)+' '+(box.y+unit*4)+') scale('+unit+')'})
  }
  // Use the plugin QR, including table binding and rotating access codes.
  const screenKey='scene-'+Math.random().toString(36).slice(2)
  function pluginQR(){
    if(!connected || !['menu','queue','lead'].includes(id))return
    const feed=new URL(safeURL(cfg.feed))
    if(feed.origin!==location.origin || !new RegExp('^/api/v1/public/'+(id==='lead'?'qr':id)+'/[^/]+/state$').test(feed.pathname))return
    const slug=feed.pathname.split('/')[5]
    if(cfg.qr && cfg.qr!==feed.origin+({menu:'/menu/',queue:'/queue/join/',lead:'/q/'})[id]+slug)return
    const url=new URL('qr.svg',feed)
    url.searchParams.set('screen_id',screenKey)
    if(id==='menu'&&cfg.table)url.searchParams.set('table',cfg.table)
    url.searchParams.set('t',Date.now())
    return url.href
  }
  function bindQR(data){
    const official=pluginQR()
    const size={wayfinder:141,menu:560,queue:520,lead:400,hours:345}[id]
    const link=(id==="wayfinder" && cfg.routeLinks?.[choice??data.route??0]) || cfg.qr || data.navigation_urls?.google_maps || data.short_url
    if(size && (link || connected || cfg.routeLinks?.some(Boolean))) drawQR(scene.querySelector('rect[width="'+size+'"]'),link,official)
    if(id==='menu' && (link || connected)) drawQR(scene.querySelector('rect[width="120"]'),link,official)
    if(id==='lead' && (cfg.wifi || connected)){
      const wifi=cfg.wifi&&new URL(safeURL(cfg.wifi))
      const code=wifi&&wifi.origin===location.origin&&wifi.pathname.match(/^\/q\/([^/]+)$/)?.[1]
      const direct=cfg.directWifi&&code?wifi.origin+'/api/v1/public/qr/'+code+'/qr.svg?kind=wifi':null
      drawQR(scene.querySelector('rect[width="500"]'),cfg.wifi,direct)
    }
  }
  function flights(rows){
    const cells=all('.fl')
    const col=(s,n)=>String(s||'').toUpperCase().slice(0,n).padEnd(n)
    for(let i=0;i<6;i++){
      const r=rows[i]||{}
      const row=col(r.estimated_time||r.scheduled_time,5)+col(r.city,7)+col(r.flight_number,6)+col(r.gate,3)
      for(let j=0;j<21;j++)cells[i*21+j].textContent=row[j]
      set([31,53,75,98,120,142][i],r.status||'')
    }
    const first=rows[0]||{}
    for(const [key,value] of Object.entries({city:first.city,flight:first.flight_number,gate:first.gate,status:first.status}))put(key,value||'—')
    fade(all('.f-st'),0)
  }
  function apply(data){
    if(!data || typeof data!=='object' || Array.isArray(data) || data.error)throw Error('Dati non validi')
    if(shared){
      if(!Number.isInteger(data.route)||data.route<0||data.route>3)throw Error()
      if(sending)return
      if(JSON.stringify(state)===JSON.stringify(data) && !document.body.classList.contains('wait'))return
    }
    cancelAnimationFrame(raf)
    state=data
    fixedTime=undefined
    if(id==='door' && connected){
      set(20,data.room?.qr_instant_book?'Prenota 30 min':'Disponibile')
      set(1,data.room?.name||'—')
      set(10,new Date().toLocaleTimeString('it',{hour:'2-digit',minute:'2-digit'}))
      for(const i of [4,5,6,7,8,9,24,25,26,27,28,29])set(i,'')
    }
    if(connected && id==='lead'){
      // The form belongs on the visitor's phone. Do not populate sample personal details.
      set(9,'')
      set(11,'')
    }
    applyFields(custom)
    applyFields(data)
    if(spec.regions){drawBoard(scene,spec,cfg,connected?data:spec.sample,connected);fixedTime=0}
    if(id==='rates'){
      const source=connected?data:spec.sample
      if(!source.date || !source.rates)throw Error()
      scene.querySelector('time').textContent=connected?source.date:'ESEMPIO'
      const list=scene.querySelector('section')
      list.replaceChildren()
      for(const code of (cfg.currencies||'USD GBP CHF JPY CAD AUD').toUpperCase().split(/[, ]+/).slice(0,6)){
        if(!/^[A-Z]{3}$/.test(code))continue
        const row=document.createElement('article')
        const amount=document.createElement('b')
        amount.textContent=source.rates[code]||'—'
        row.append(code,amount)
        list.append(row)
      }
    }
    if (id==='shape') {
      const color=data.color || cfg.color
      if(/^#[a-f0-9]{6}$/i.test(color))all('stop[offset=".42"]').forEach(el=>el.setAttribute('stop-color',color))
      for(const a of document.getAnimations())a.playbackRate=Math.max(.25,Math.min(3,Number(data.speed||cfg.speed)||1))
    }
    if(id==='weather'){
      if(cfg.threshold!=null){
        const y=Math.min(810,Math.max(345,830-(cfg.threshold-20)*43.75))
        scene.querySelector('.h-merc').nextElementSibling.setAttribute('d','M-40 '+y+'H40')
        texts[10].setAttribute('y',y+13)
      }
      set(10,(cfg.threshold??28)+'°')
      set(14,(cfg.threshold??28)+' °C')
      if(cfg.threshold!=null)set(8,'Solo sopra i '+cfg.threshold+' °C')
      if(data.snapshot){
        const tomorrow=data.snapshot.daily?.[1]
        const sun=scene.querySelector('.h-sun')
        const condition=data.snapshot.condition
        const symbols={rain:'☂',snow:'❄',storm:'ϟ',wind:'≋',fog:'≋',cloudy:'☁',partly_cloudy:'⛅'}
        let icon=scene.querySelector('.weather-icon')
        if(!icon){
          icon=document.createElementNS(sun.namespaceURI,'text')
          icon.setAttribute('class','weather-icon')
          icon.setAttribute('text-anchor','middle')
          icon.setAttribute('font-size','370')
          icon.setAttribute('fill','white')
          icon.setAttribute('y','105')
          sun.parentNode.append(icon)
        }
        icon.textContent=symbols[condition]||''
        sun.style.visibility=icon.textContent?'hidden':'visible'
        texts[4].previousElementSibling.style.visibility=tomorrow?.condition==='clear'?'visible':'hidden'
        set(4,tomorrow?.temp_max_c!=null?tomorrow.temp_max_c+'°':custom.forecast||'—')
        const names={clear:'Sereno',partly_cloudy:'Poco nuvoloso',cloudy:'Nuvoloso',rain:'Pioggia',storm:'Temporale',snow:'Neve',fog:'Nebbia',wind:'Vento'}
        put('condition',names[data.snapshot.condition]||data.snapshot.condition||'')
        let credit=scene.querySelector('.credit')
        if(!credit){credit=document.createElement('aside');credit.className='credit';scene.append(credit)}
        credit.textContent=data.snapshot.provider==='met_norway'?'MET Norway · api.met.no · CC BY 4.0 · grafica adattata':data.snapshot.attribution||''
      }
      if(connected && !Number.isFinite(data.snapshot?.temp_c??data.temperature))throw Error()
    }
    if(id==='door' && data.status){
      fixedTime=data.status==='busy'?5200:0
      put('room',data.room?.name || data.room)
      put('title',data.current_event?.title || '—')
      put('next',data.next_event?.title || '—')
      const range=ev=>ev?.start_utc && ev?.end_utc?[ev.start_utc,ev.end_utc].map(s=>new Date(s).toLocaleTimeString('it',{hour:'2-digit',minute:'2-digit'})).join('–'):''
      put('time',range(data.current_event))
      put('nextTime',range(data.next_event))
      put('available',data.next_event?range(data.next_event):'')
    }
    if(id==='hours' && typeof data.is_open==='boolean'){
      fixedTime=data.is_open?0:4500
      put('venue',data.duty_venue?.venue_name || data.venue || '—')
      put('address',data.duty_venue?.address || data.address || '')
      put('walk',data.walk || custom.walk || '')
    }
    if(id==='eco' && data.mode)fixedTime=({standby:5500,dimmed:3200,active:0})[data.mode]??0
    if(id==='radio' && data.spot!=null)fixedTime=data.spot?3400:1000
    if(id==='radio')set(19,texts[10].textContent+' · '+texts[11].textContent)
    if(id==='ai' && (data.image||cfg.image)){
      const src=safeURL(data.image||cfg.image)
      all('.i-show').forEach((el,i)=>{
        const group=el.firstElementChild
        let photo=group.querySelector('image')
        if(!photo){
          photo=document.createElementNS(group.namespaceURI,'image')
          photo.setAttribute('width',i?996:900)
          photo.setAttribute('height',i?560:1600)
          photo.setAttribute('preserveAspectRatio','xMidYMid slice')
          group.append(photo)
        }
        photo.setAttribute('href',src)
      })
    }
    if(id==='ai' && data.ready!=null)fixedTime=data.ready?5600:2400
    if(id==='lead' && connected){
      if(data.active===false || data.target_type && data.target_type!=='form')throw Error()
      fixedTime=0
      put('headline',data.display_title || data.name)
      put('label',data.daily_count_label)
      put('submissions_today',data.submissions_today??'—')
    }
    if(id==='menu'){
      const dish=data.items?.find(x=>x.available!==false)
      const illustration=panels[0].querySelector('svg > g')
      const url=cfg.image||dish?.image_url||(dish?.image_media_id&&cfg.feed&&new URL('media/'+encodeURIComponent(dish.image_media_id),cfg.feed).href)
      let photo=panels[0].querySelector('image[data-dish]')
      if(url){
        if(!photo){
          photo=document.createElementNS(illustration.namespaceURI,'image')
          photo.dataset.dish='1'
          for(const [k,v] of Object.entries({x:90,y:450,width:720,height:620,preserveAspectRatio:'xMidYMid meet'}))photo.setAttribute(k,v)
          illustration.after(photo)
        }
        try{photo.setAttribute('href',safeURL(new URL(url,location.href).href))}catch{photo.remove()}
      }else photo?.remove()
      illustration.style.display=url||connected?'none':''
    }
    if(id==='menu' && data.items){
      fixedTime=0
      put('category',data.categories?.[0]?.name||custom.category||'Menu')
      put('drinks',data.categories?.[1]?.name||custom.drinks||'')
      const items=data.items.filter(x=>x.available!==false)
      for(let i=0;i<8;i++){
        const item=items[i]
        set(6+2*i,item?.name||'')
        set(7+2*i,item?new Intl.NumberFormat('it',{style:'currency',currency:data.venue?.currency||'EUR'}).format((item.promo_price_cents||item.price_cents)/100):'')
      }
      put('feature',items[0]?.name||'—')
      put('price',texts[7].textContent)
    }
    if(id==='queue' && connected){
      fixedTime=1300
      put('number',data.current_call?.ticket_code||data.number||'—')
      put('desk',data.current_call?.counter_name||data.desk||'')
      for(let i=0;i<5;i++){
        set(10+2*i,data.recent_calls?.[i]?.ticket_code||'')
        set(11+2*i,data.recent_calls?.[i]?.counter_name||'')
      }
      put('ticket',data.ticket||'—')
      put('ahead',data.ahead??data.total_waiting??'—')
      put('wait',data.wait||'—')
    }
    if(id==='transit' && data.snapshot){
      const rows=data.snapshot.departures||[]
      ;[7,10,14,17].forEach((index,i)=>{
        const r=rows[i]
        set(index,r?.departure||'')
        set(index+1,r?.headsign||'')
        set(index+2,r?.platform || r?.stop_name || '')
      })
      set(1,texts[9].textContent)
      set(21,texts[7].textContent)
      set(3,data.clock||new Date().toLocaleTimeString('it',{hour:'2-digit',minute:'2-digit'}))
      set(13,rows[1]?.delay_minutes?'+'+rows[1].delay_minutes+' min':'')
    }
    if(id==='airport' && data.flights){
      put('departure',data.departure||custom.departure||'—')
      put('countdown',data.countdown||custom.countdown||'')
      flights(data.flights)
    }
    if(id==='wayfinder' && data.route!=null && !Number.isInteger(data.route))throw Error()
    if(id==='cap' && connected && (data.active!==true || !data.headline || !data.instructions))return offline('Nessun avviso attivo')
    document.body.classList.remove('wait')
    notice.hidden=true
    bindQR(data)
    started=performance.now()
    frame(started)
    fit()
  }
  if(id==='wayfinder'){
    if(cfg.routeLinks?.some(Boolean)&&!connected)choice=0
    for(let i=0;i<4;i++){
      const choose=async()=>{
        if(!shared){choice=i;started=performance.now();bindQR(state);return}
        if(sending||cfg.panel>1||location.search.includes('preview=1'))return
        sending=true
        const controller=new AbortController()
        const timeout=setTimeout(()=>controller.abort(),5000)
        try{
          if(nativeGroup)return await screenGroup(cfg).write(i)
          const reply=await fetch(safeURL(cfg.feed),{method:'POST',headers:{'Content-Type':'application/json'},
            credentials:'omit',redirect:'error',signal:controller.signal,body:JSON.stringify({route:i})})
          if(!reply.ok)throw Error()
        }catch{offline('Scelta non inviata')}
        finally{clearTimeout(timeout);sending=false}
      }
      for(const el of [texts[i+1],all('.way-pick')[i]])if(el){el.style.cursor='pointer';el.onclick=choose}
    }
  }
  if(id==='door' && connected && !cfg.action){
    const button=texts[20]
    const controls=[button,button.previousElementSibling]
    let pending=false
    const book=async()=>{
      if(pending||state.status!=='free'||!state.room?.qr_instant_book)return
      if(location.search.includes('preview')){
        notice.textContent='Anteprima · prenotazione disattivata'
        notice.hidden=false
        return
      }
      const target=new URL(safeURL(cfg.feed))
      if(target.origin!==location.origin||!/^\/api\/v1\/public\/ops\/rooms\/[^/]+\/state$/.test(target.pathname))return
      target.pathname=target.pathname.replace(/state$/,'book')
      pending=true
      try{
        const result=await fetch(target,{method:'POST',credentials:'omit',redirect:'error',
          headers:{'Content-Type':'application/json'},
          body:JSON.stringify({duration_min:30,qr_token:state.qr_token||'',title:custom.title||'Riunione veloce'})})
        if(!result.ok)throw Error()
        const event=await result.json()
        apply({...state,status:'busy',current_event:event})
      }catch{
        notice.textContent='Prenotazione non riuscita. Controlla la disponibilità.'
        notice.hidden=false
      }finally{pending=false}
    }
    for(const el of controls){
      el.onclick=book
      el.style.cursor='pointer'
    }
  }
  if(cfg.action){
    const url=safeURL(cfg.action)
    scene.style.cursor='pointer'
    scene.onclick=()=>{
      const page=document.createElement('iframe'), close=document.createElement('button')
      page.sandbox='allow-scripts allow-forms'
      page.src=url
      close.textContent='×  Chiudi'
      close.onclick=()=>{page.remove();close.remove()}
      document.body.append(page,close)
    }
  }
  async function poll(){
    const controller=new AbortController()
    const timeout=setTimeout(()=>controller.abort(),8000)
    try{
      if(nativeGroup)return apply(await screenGroup(cfg).read())
      const response=await fetch(safeURL(cfg.feed),{credentials:'omit',cache:'no-store',signal:controller.signal,redirect:'error'})
      if(!response.ok)throw Error()
      const data=await response.json()
      if(!data || !Object.keys(spec.sample).some(k=>Object.hasOwn(data,k)) &&
        !Object.keys(spec.fields).some(k=>Object.hasOwn(data,k)) && !(id==='queue' && data.location) && !(id==='lead' && data.target_type))throw Error()
      apply(data)
    }catch{offline()}
    finally{clearTimeout(timeout);setTimeout(poll,shared?1000:Math.max(3,Number(cfg.interval)||(spec.regions?300:15))*1000)}
  }
  if(connected){offline('Connessione…');poll()}
  else apply({})
})()
