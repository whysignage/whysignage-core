import { useState, useEffect } from 'react'
import { LayoutTemplate, X } from 'lucide-react'
import { locations } from './locations'
import { api } from '../api'
import { ModalDialog } from '../components/ModalDialog'
import type { Playlist, Template, WayfinderBuildingRecord } from '../types'
import catalog from '../../showroom/catalog.json'

type SceneId = keyof typeof catalog
type Scene = {
  id: SceneId
  panel?: number
  values?: Record<string,string>
  qr?: string
  wifi?: string
  directWifi?: boolean
  image?: string
  action?: string
  feed?: string
  shareRoute?: boolean
  table?: string
  routeLinks?: string[]
  threshold?: number
  speed?: number
  color?: string
  accent?: string
  original?: string
  currencies?: string
  area?: string
  heading?: string
  building?: string
  site?: string
  originNode?: string
  accessible?: boolean
  group?: string
  writer?: string
}
type Props = {
  initialOpen?: boolean
  playlists: Playlist[]
  current?: string
  onReady: (template:Template)=>void
  onRefresh: ()=>Promise<void>
  onNotify: (msg:string)=>void
}
const ids=Object.keys(catalog) as SceneId[]
const accents:Partial<Record<SceneId,string>>={
  retail:'#ff8a63',radio:'#d9c8ff',transit:'#ffd24a',wayfinder:'#00205b',door:'#00205b',menu:'#ffb238',
  queue:'#00a39a',airport:'#ffd24a',lead:'#ff2e63',weather:'#ffd24a',hours:'#ffd24a',eco:'#ffd24a',ai:'#7a5cff'
}
const fieldLabels:Record<string,string>={
 product:'Prodotto', price:'Prezzo', headline:'Titolo', subtitle:'Sottotitolo', location:'Posizione',
 label:'Etichetta', hours:'Orario', event:'Evento', station:'Radio',track:'Brano',artist:'Artista',
 offer:'Offerta',message:'Messaggio',until:'Validità',zone:'Zona',feature:'In evidenza',badge:'Bollino',
 category:'Categoria',drinks:'Bevande',order:'Invito all’ordine',number:'Numero',desk:'Sportello',
 ticket:'Ticket',ahead:'In coda',wait:'Attesa',heading:'Titolo',clock:'Orologio',time:'Ora',
 destination:'Destinazione',platform:'Binario',status:'Stato',shuttle:'Navetta',departure:'Partenza',
 countdown:'Attesa',flight:'Volo',city:'Città',gate:'Gate',gallery:'Galleria',library:'Biblioteca',
 cafe:'Caffè',accessible:'Accessibilità',room:'Sala',title:'Riunione',next:'Successiva',nextTime:'Orario successivo',
 available:'Disponibilità',action:'Pulsante',submissions_today:'Iscritti',condition:'Condizioni',forecast:'Previsione',
 cold:'Offerta base',warm:'Offerta al caldo',closing:'Chiusura',reopening:'Riapertura',venue:'Farmacia',
 walk:'Percorso',address:'Indirizzo',weekdays:'Lun–ven',saturday:'Sabato',sunday:'Domenica',
 discount:'Sconto',sunset_local:'Tramonto',close_time:'Chiusura',prompt:'Descrizione',result:'Risultato',
 provider:'Servizio',exit:'Uscita',instructions:'Istruzioni',direction:'Direzione',item:'Voce'
}
const control='mt-1 w-full rounded-lg border border-slate-600 bg-slate-950 p-2 text-sm text-white'
const section='border-t border-slate-700 py-3 [&_summary]:cursor-pointer [&_summary]:font-semibold'
const base=window.location.origin
function readScene(url?:string):Scene|undefined{
  try {
    const address=new URL(url||'')
    if(address.pathname!=='/showroom.html')return
    const config=JSON.parse(decodeURIComponent(address.hash.slice(1)))
    if(ids.includes(config.id))return config
  } catch { return }
}
export function sceneURL(scene:Scene){
  return base+'/showroom.html#'+encodeURIComponent(JSON.stringify(scene))
}
function dimensions(scene:Scene){
  if('regions' in catalog[scene.id]||scene.id==='rates'||scene.panel===2)return [1920,1080]
  if(scene.id==='shape')return [1640,536]
  if(scene.panel)return [1080,1920]
  return [2914,960]
}
function valid(value?:string){
  if(!value)return true
  try{
    const u=new URL(value)
    return !u.username&&!u.password&&(u.protocol==='https:'||(u.protocol==='http:'&&['127.0.0.1','localhost'].includes(u.hostname)))
  }catch{return false}
}
export function SceneLibrary({initialOpen,playlists,current,onReady,onNotify,onRefresh}:Props){
  const [open,setOpen]=useState(!!initialOpen)
  const [cfg,set]=useState<Scene>({id:'retail'})
  const [name,setName]=useState('')
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  const [sources,setSources]=useState<{name:string;slug:string}[]>([])
  const [networks,setNetworks]=useState<{name:string;url:string}[]>([])
  const [buildings,setBuildings]=useState<WayfinderBuildingRecord[]>([])
  const [city,setCity]=useState('Roma')
  const [slug,setSlug]=useState('')
  const [triple,setTriple]=useState(false)
  const [offline,setOffline]=useState(false)
  const spec=catalog[cfg.id]
  const board='regions' in spec?spec:null
  const [preview,setPreview]=useState(sceneURL(cfg))
  useEffect(()=>{
    const timer=setTimeout(()=>setPreview(sceneURL(cfg)),250)
    return ()=>clearTimeout(timer)
  },[cfg])
  const [width,height]=dimensions(cfg)
  const title=name.trim()||spec.title
  const allowed=[cfg.qr,cfg.action,cfg.feed,cfg.wifi,cfg.image,...(cfg.routeLinks||[])].every(valid)
  const patch=(change:Partial<Scene>)=>set(prev=>({...prev,...change}))
  function choose(id:SceneId,existing?:Scene){
    const item=catalog[id]
    const area='regions' in item?Object.keys(item.regions)[0]:''
    setTriple(!!existing?.group)
    const next=existing?.group?{...existing,group:undefined,writer:undefined,building:existing.site,site:undefined}:existing||{id,...(id==='rates'||area?{area,feed:base+'/api/v1/public/'+item.api+encodeURIComponent(area)}:{})}
    set(next)
    setPreview(sceneURL(next))
    setName('');setError('');setSlug('');setOffline(false)
  }
  useEffect(()=>{
    if(!open)return
    let disposed=false
    setSources([])
    async function list(){
      switch(cfg.id){
        case 'weather': return (await api.listWeatherConfigs()||[]).map(s=>({slug:s.slug,name:s.name+' · '+(s.provider==='met_norway'?'MET Norway · CC BY 4.0':s.provider)}))
        case 'wayfinder': {
          const list=await api.listWayfinderBuildings()||[]
          if(!disposed)setBuildings(list)
          return list.map(b=>({slug:b.id,name:b.name}))
        }
        case 'queue': return api.listQueueLocations()
        case 'menu': return api.listMenuVenues()
        case 'airport': return api.listAirportBoards()
        case 'door': return api.listOpsRooms()
        case 'lead': {
          const list=await api.listQRCampaigns()||[]
          if(!disposed)setNetworks(list.filter(s=>s.target_type==='wifi').map(s=>({name:s.name,url:base+'/q/'+encodeURIComponent(s.short_code)})))
          return list.filter(s=>s.target_type==='form').map(s=>({name:s.name,slug:s.short_code}))
        }
        case 'eco': return (await api.listAdvEcoPower()||[]).map(s=>s.config)
        case 'hours': return api.listAdvHoursDuty()
        case 'transit': return api.listAdvTransit()
        default:return []
      }
    }
    list().then(rows=>{if(!disposed)setSources((rows||[]).map(({name,slug})=>({name,slug}))) }).catch(()=>{})
    return ()=>{disposed=true}
  },[open,cfg.id])
  const [mobileSite,setMobileSite]=useState('')
  const [linkOrigin,setOriginNode]=useState('')
  const graph=buildings.find(b=>b.id===mobileSite)?.graph
  function connect(code:string){
    setSlug(code)
    const key=encodeURIComponent(code.trim())
    if(cfg.id==='wayfinder'){
      const mobile=key?base+'/wayfinder/pwa/'+key:''
      patch({building:key,qr:mobile,action:mobile,originNode:undefined,panel:key?2:0})
      return
    }
    const url=code.trim()?base+'/api/v1/public/'+spec.api.replace('{}',key):''
    const mobile=({menu:'menu/',queue:'queue/join/',lead:'q/'} as Record<string,string>)[cfg.id]
    patch({feed:url,...(mobile?{qr:url?base+'/'+mobile+key:''}:{})})
  }
  async function addWeather(){
    const [latitude,longitude,country,timezone]=locations[city]
    setBusy(true);setError('')
    try{
      const list=await api.listWeatherConfigs()
      const found=list?.find(row=>row.provider==='met_norway'&&!row.custom_endpoint&&row.latitude===latitude&&row.longitude===longitude)
      const row=found||await api.createWeatherConfig({name:city+' · MET Norway',city,country,timezone,latitude,longitude,
        provider:'met_norway',units:'metric',cache_ttl_sec:10800})
      if(!found)setSources(prev=>[...prev,{slug:row.slug,name:row.name}])
      connect(row.slug)
    }catch(e){setError(e instanceof Error?e.message:'Località non disponibile')}
    finally{setBusy(false)}
  }
  const site=buildings.find(b=>b.id===cfg.building)?.graph
  const originNode=cfg.originNode||site?.nodes.find(n=>n.kind==='kiosk')?.id||site?.nodes[0]?.id
  const groupReady=!triple||!cfg.building||!!(originNode&&site?.pois?.length)
  async function create(){
    setBusy(true);setError('')
    let playlist:Playlist|undefined
    try {
      if(triple){
        const group=cfg.id==='wayfinder'?await api.createScreenGroup():undefined
        let first:Template|undefined
        for(const panel of [1,2,3]){
          const scene:Scene={...cfg,panel}
          if(group)Object.assign(scene,{group:group.group,writer:panel===1?group.writer:undefined,
            site:cfg.building,building:undefined,originNode,feed:undefined,action:undefined})
          const [w,h]=dimensions(scene)
          const label=title+' · '+['','Sinistro','Centrale','Destro'][panel]
          const interactive=group?panel===1:!!cfg.action||cfg.id==='door'
          playlist=await api.createPlaylist({name:label,sync_enabled:false,epoch_anchor_ms:Date.now(),items:[
            {id:'scene-'+cfg.id+'-'+panel,type:'web',url:sceneURL(scene),order:0,duration_ms:60000,infinite:true,interactive_override:interactive}]})
          if(!playlist.id)throw Error('Playlist in attesa di approvazione.')
          const template=await api.createTemplate({name:label,width:w,height:h,zones:[
            {id:'zone-main',name:label,x:0,y:0,w:1,h:1,z_index:1,audio_enabled:false,volume:80,interactive,playlist_id:playlist.id}]})
          if(!template.id)throw Error('Modello in attesa di approvazione.')
          first??=template
        }
        if(first)onReady(first)
        setOpen(false)
        onNotify('Tre modelli creati. Assegna Sinistro, Centrale e Destro ai rispettivi schermi.')
        return
      }
      let media_id:string|undefined
      if(offline && !cfg.feed && !cfg.image && !cfg.action){
        const res=await fetch('/showroom.html')
        const html=await res.text()
        if(!res.ok||!html.includes('const art='))throw Error('Modello HTML5 non disponibile')
        const bundle=html.replace('location.hash.slice(1)',()=>JSON.stringify(encodeURIComponent(JSON.stringify(cfg))))
        const {zipSync,strToU8}=await import('fflate')
        const bytes=zipSync({'index.html':strToU8(bundle)})
        const uploaded=await api.uploadHTML5Zip(new File([new Uint8Array(bytes)],cfg.id+'.zip',{type:'application/zip'}))
        media_id=uploaded.asset.id
      }
      const interactive=!!cfg.action||cfg.id==='wayfinder'||cfg.id==='door'
      playlist=await api.createPlaylist({name:title,sync_enabled:false,epoch_anchor_ms:Date.now(),
        items:[cfg.id==='wayfinder'&&cfg.building?
          {id:'scene-wayfinder',type:'wayfinder',wayfinder_building_id:cfg.building,order:0,duration_ms:60000,infinite:true,interactive_override:true}:
          {id:'scene-'+cfg.id,type:'web',url:sceneURL(cfg),media_id,order:0,duration_ms:60000,infinite:true,interactive_override:interactive}]})
      if(!playlist.id)throw Error('Playlist non ancora disponibile. Controlla le approvazioni.')
      const template=await api.createTemplate({name:title,width,height,zones:[{id:'zone-main',name:title,
        x:0,y:0,w:1,h:1,z_index:1,audio_enabled:false,volume:80,interactive,playlist_id:playlist.id}]})
      if(!template.id)throw Error('Modello in attesa di approvazione.')
      onReady(template)
      setOpen(false)
      onNotify('Modello e playlist creati. Scegli gli schermi per pubblicare.')
    }catch(e){
      setError((e instanceof Error?e.message:'Creazione non riuscita')+(playlist?.id?' La playlist è disponibile nella libreria.':''))
    }finally{
      setBusy(false)
      await onRefresh().catch(()=>onNotify('Aggiorna la libreria per vedere le modifiche.'))
    }
  }
  const linkField=(key:'qr'|'wifi'|'action'|'feed'|'image',label:string)=><label className="block mt-2">{label}
    <input type="url" className={control} placeholder="https://" value={cfg[key]||''} onChange={e=>patch({[key]:e.target.value.trim()})}/></label>
  return <>
    <button type="button" className="flex items-center gap-2 rounded-lg bg-indigo-600 px-3 py-2 text-sm font-semibold text-white hover:bg-indigo-500"
      onClick={()=>{
        const currentScene=readScene(playlists.find(p=>p.id===current)?.items[0]?.url)
        choose(currentScene?.id||'retail',currentScene)
        setOpen(true)
      }}><LayoutTemplate size={17}/> Modelli pronti</button>
    {open&&<ModalDialog ariaLabel="Modelli pronti" onClose={busy?undefined:()=>setOpen(false)}>
      <div className="flex max-h-[92dvh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 text-slate-100 shadow-xl">
        <header className="flex items-center justify-between border-b border-slate-700 px-5 py-4">
          <h2 className="text-xl font-bold">Modelli pronti</h2>
          <button type="button" aria-label="Chiudi" disabled={busy} onClick={()=>setOpen(false)}><X/></button>
        </header>
        <div className="grid min-h-0 grid-rows-[auto_minmax(0,1fr)] overflow-auto md:grid-rows-1 md:grid-cols-[200px_1fr]">
          <nav aria-label="Scene" className="flex gap-1 overflow-auto bg-slate-950 p-3 md:flex-col">
            {ids.map(id=><button type="button" key={id} disabled={busy} aria-pressed={cfg.id===id} onClick={()=>choose(id)}
              className={'shrink-0 rounded-lg px-3 py-2 text-left text-sm '+(cfg.id===id?'bg-indigo-600 text-white':'hover:bg-slate-800')}>{catalog[id].title}</button>)}
          </nav>
          <div key={cfg.id} className="min-w-0 overflow-auto p-4 text-sm md:p-6">
            <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
              <strong className="text-lg">{spec.title}</strong>
              <span className="text-xs text-slate-300">{cfg.feed||cfg.building?'Sorgente impostata':'Dati di esempio'} · {width} × {height}</span>
            </div>
            <div className="flex w-full justify-center overflow-hidden rounded-lg bg-black">
              {allowed&&<iframe sandbox="allow-scripts allow-forms" key={preview} src={cfg.building?base+'/wayfinder/pwa/'+encodeURIComponent(cfg.building):preview.replace('showroom.html#','showroom.html?preview=1#')} title="Anteprima scena"
                style={{width:'100%',aspectRatio:width+'/'+height,maxHeight:'42vh',border:0}}/>}
            </div>
            <div className="my-4 grid gap-3 sm:grid-cols-2">
              <label>Nome del modello<input className={control} value={name} placeholder={spec.title} onChange={e=>setName(e.target.value)}/></label>
              {!board&&!['rates','shape'].includes(cfg.id)&&<label>Schermo<select className={control} value={triple?4:cfg.panel||0} onChange={e=>{setTriple(e.target.value==='4');patch({panel:e.target.value==='4'?0:Number(e.target.value)})}}>
                <option value="0">Scena completa</option><option value="4">Tre schermi · 9:16 + 16:9 + 9:16</option><option value="2">Centrale · 16:9</option>
                <option value="1">Sinistro · 9:16</option><option value="3">Destro · 9:16</option>
              </select></label>}
            </div>
            {triple&&cfg.id==='wayfinder'&&<div className="mb-3 grid gap-2">
              <strong>Coordinamento WhySignage</strong>
              <label>Planimetria<select className={control} value={cfg.building||''} onChange={e=>connect(e.target.value)}>
                <option value="">Percorsi di esempio</option>
                {buildings.map(b=><option key={b.id} value={b.id}>{b.name}</option>)}
              </select></label>
              {site&&<><label>Partenza<select className={control} value={originNode} onChange={e=>patch({originNode:e.target.value})}>
                {site.nodes.map(n=><option key={n.id} value={n.id}>{n.label||n.id}</option>)}
              </select></label>
              <label><input type="checkbox" checked={cfg.accessible!==false} onChange={e=>patch({accessible:e.target.checked})}/> Percorsi accessibili</label></>}
              <p>La scelta sul totem sinistro aggiorna mappa e guida. Dopo due minuti torna la prima destinazione. Ogni creazione genera un gruppo separato.</p>
              {!groupReady&&<p>Aggiungi una partenza e una destinazione in Wayfinder.</p>}
            </div>}
            {cfg.id==='cap'&&<p className="mb-3 text-amber-300">Per gli avvisi prioritari usa il modulo Emergenze. Questo layout da solo non interrompe le altre playlist.</p>}
            {cfg.id==='rates'&&<label>Valute per 1 euro · fino a sei codici<input className={control} value={cfg.currencies??'USD GBP CHF JPY CAD AUD'} onChange={e=>patch({currencies:e.target.value})}/></label>}
            {board&&<div className="mb-3 grid gap-3 sm:grid-cols-2">
              {Object.keys(board.regions).length>1&&<label>Località o area
                <select className={control} value={cfg.area} onChange={e=>patch({area:e.target.value,feed:base+'/api/v1/public/'+board.api+encodeURIComponent(e.target.value)})}>
                  {Object.entries(board.regions).map(([key,title])=><option key={key} value={key}>{title}</option>)}
                </select>
              </label>}
              <label>Titolo sullo schermo<input className={control} maxLength={38} value={cfg.heading??spec.title} onChange={e=>patch({heading:e.target.value})}/></label>
              <label>Colore principale<input type="color" className="block" value={cfg.accent||board.color} onChange={e=>patch({accent:e.target.value})}/></label>
              <p className="text-xs self-end">{board.credit}</p>
            </div>}
            <details hidden={!!board||!!cfg.building||cfg.id==='rates'} className={section} key={cfg.id+'-fields'}><summary>Personalizza contenuti</summary>
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                {Object.entries(spec.fields).map(([key,f])=><label key={key}>{fieldLabels[key.replace(/\d+$/,'')]||key} {key.match(/\d+$/)?.[0]}
                  <input className={control} maxLength={150} value={cfg.values?.[key]??f.value} onChange={e=>patch({values:{...cfg.values,[key]:e.target.value}})}/></label>)}
                {cfg.id==='weather'&&<label>Soglia °C<input type="number" className={control} value={cfg.threshold??28} onChange={e=>patch({threshold:Number(e.target.value)})}/></label>}
                {cfg.id==='shape'&&<label>Colore<input type="color" className="block" value={cfg.color||'#ff2e63'} onChange={e=>patch({color:e.target.value})}/></label>}
                {accents[cfg.id]&&<label>Colore principale<input type="color" className="block" value={cfg.accent||accents[cfg.id]} onChange={e=>patch({original:accents[cfg.id],accent:e.target.value})}/></label>}
                {!['rates','transit','cap'].includes(cfg.id)&&<label>Velocità · {cfg.speed||1}×<input type="range" className="block w-full" min=".25" max="3" step=".25" value={cfg.speed||1} onChange={e=>patch({speed:Number(e.target.value)})}/></label>}
              </div>
              {cfg.id==='menu'&&<>
                <label>Tavolo per il QR del menu<input className={control} placeholder="Es. T01" maxLength={16} value={cfg.table||''} onChange={e=>patch({table:e.target.value.trim()})}/></label>
                {linkField('image','Foto del piatto del giorno')}
              </>}
              {cfg.id==='wayfinder'&&<details><summary>Percorso sul telefono per destinazione</summary>
                {buildings.length>0&&<>
                  <label>Edificio per i QR<select className={control} value={mobileSite} onChange={e=>{
                    setMobileSite(e.target.value)
                    const nodes=buildings.find(b=>b.id===e.target.value)?.graph?.nodes||[]
                    setOriginNode((nodes.find(n=>n.kind==='kiosk')||nodes[0])?.id||'')
                  }}><option value="">Link manuali</option>{buildings.map(b=><option key={b.id} value={b.id}>{b.name}</option>)}</select></label>
                  {graph&&<label>Partenza<select className={control} value={linkOrigin} onChange={e=>setOriginNode(e.target.value)}>
                    {graph.nodes.map(n=><option key={n.id} value={n.id}>{n.label||n.id}</option>)}
                  </select></label>}
                  <p className="text-xs">Scegli una destinazione per generare il link senza gradini dalla partenza selezionata. Il disegno sul totem resta illustrativo.</p>
                </>}
                {['destination','gallery','library','cafe'].map((key,i)=><label key={key} className="block mt-2">
                  {cfg.values?.[key]||['Auditorium','Galleria','Biblioteca','Caffè'][i]}
                  {graph&&linkOrigin&&<select className={control} value="" onChange={e=>{
                    const poi=graph.pois.find(p=>p.id===e.target.value)
                    if(!poi)return
                    const url=base+'/wayfinder/pwa/'+encodeURIComponent(mobileSite)+'?'+new URLSearchParams({from:linkOrigin,to:poi.node_id,accessible:'true'})
                    patch({routeLinks:Array.from({length:4},(_,j)=>j===i?url:cfg.routeLinks?.[j]||''),values:{...cfg.values,[key]:poi.name}})
                  }}><option value="">Genera link per…</option>{graph.pois.map(p=><option key={p.id} value={p.id}>{p.name}</option>)}</select>}
                  <input type="url" className={control} placeholder="URL del percorso mobile" value={cfg.routeLinks?.[i]||''} onChange={e=>{
                    const routeLinks=Array.from({length:4},(_,j)=>j===i?e.target.value.trim():cfg.routeLinks?.[j]||'')
                    patch({routeLinks})
                  }}/>
                </label>)}
              </details>}
              {spec.qr&&linkField('qr','QR · '+spec.qr)}
              {cfg.id==='lead'&&<>
                {!!networks.length&&<label>Rete ospiti<select className={control} value={cfg.wifi||''} onChange={e=>patch({wifi:e.target.value,directWifi:false})}>
                  <option value="">Portale personalizzato</option>
                  {networks.map(n=><option key={n.url} value={n.url}>{n.name}</option>)}
                </select></label>}
                {linkField('wifi','QR · Portale Wi-Fi')}
                {networks.some(n=>n.url===cfg.wifi)&&<label><input type="checkbox" checked={!!cfg.directWifi} onChange={e=>patch({directWifi:e.target.checked})}/> QR di connessione diretta (le credenziali saranno leggibili da chiunque inquadri il codice)</label>}
              </>}
              {cfg.id==='ai'&&linkField('image','Immagine generata · URL pubblico')}
              {linkField('action','Pagina da aprire al tocco')}
            </details>
            <details hidden={!!board||(triple&&cfg.id==='wayfinder')} className={section} key={cfg.id+'-sources'}><summary>Collega dati</summary>
              {cfg.id==='rates'&&<button type="button" className="mt-3 text-indigo-300" onClick={()=>choose('rates')}>Banca centrale europea · senza chiave</button>}
              {sources.length>0&&<label className="block mt-3">Sorgenti WhySignage
                <select className={control} value={slug} onChange={e=>connect(e.target.value)}><option value="">Scegli una sorgente</option>
                  {sources.map(s=><option key={s.slug} value={s.slug}>{s.name}</option>)}
                </select></label>}
              {cfg.id==='wayfinder'&&<p className="mt-2">Seleziona un edificio per usare la mappa interattiva nativa e il suo percorso mobile al posto della planimetria di esempio.</p>}
              {cfg.id==='weather'&&<div className="my-3">
                <label>MET Norway · CC BY 4.0 · senza chiave
                  <select className={control} value={city} onChange={e=>setCity(e.target.value)}>
                    {Object.keys(locations).map(city=><option key={city}>{city}</option>)}
                  </select>
                </label>
                <button type="button" className="my-2 rounded-lg bg-indigo-600 px-3 py-2 text-white" disabled={busy} onClick={addWeather}>Usa località</button>
                <p className="text-xs">Riutilizza la sorgente o la crea in Meteo Pro. Per altre località puoi inserire le coordinate in Meteo Pro.</p>
              </div>}
              {spec.api.includes('{}')&&<label className="block mt-3">Codice pubblico del plugin WhySignage<input className={control} value={slug} onChange={e=>connect(e.target.value)}/></label>}
              {!cfg.building&&linkField('feed','URL pubblico JSON')}
              {cfg.id==='wayfinder'&&!cfg.building&&cfg.feed&&<label className="block my-3">
                <input type="checkbox" checked={!!cfg.shareRoute} onChange={e=>patch({shareRoute:e.target.checked})}/> Condividi la destinazione tra schermi
                <span className="block text-xs">Attiva sui tre pannelli con lo stesso URL. Il servizio deve ricevere la scelta via POST JSON e restituire il percorso via GET (route da 0 a 3).</span>
              </label>}
              <p className="my-2 text-xs text-slate-300">Usa un indirizzo HTTPS raggiungibile dagli schermi, senza credenziali, con accesso CORS pubblico. I valori ricevuti prevalgono sui testi personalizzati.</p>
              <details><summary className="cursor-pointer">Esempio dei dati</summary><pre className="overflow-auto p-2 text-xs">{JSON.stringify(spec.sample,null,2)}</pre></details>
            </details>
            {!triple&&!cfg.feed&&!cfg.image&&!cfg.action&&<label className="flex gap-2 border-t border-slate-700 py-3"><input type="checkbox" checked={offline} onChange={e=>setOffline(e.target.checked)}/> Includi una copia HTML5 per il player nativo offline</label>}
          </div>
        </div>
        <footer className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-700 p-4">
          <span className="text-sm" role="status">{!allowed?'Usa URL HTTPS validi.':error||(triple?'Tre layout separati con le rispettive playlist.':'Verrà creata una nuova copia con la sua playlist.')}</span>
          <button type="button" disabled={busy||!allowed||!groupReady} onClick={create} className="rounded-lg bg-indigo-600 px-5 py-2 font-semibold text-white disabled:opacity-50">{busy?'Creazione…':triple?'Crea tre modelli':'Crea modello'}</button>
        </footer>
      </div>
    </ModalDialog>}
  </>
}
