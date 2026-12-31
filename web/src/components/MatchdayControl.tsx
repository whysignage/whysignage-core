import { useI18n } from '../i18n';
import { matchCopy } from '../matchday/copy';
import { useEffect, useRef, useState } from 'react';
import { api, matchdayApi } from '../api';
import { mountPanel } from '../matchday/panel';
import scriptMarkup from '../matchday/operator.html?raw';
import styles from '../matchday/matchday.css?raw';
import type { Device } from '../types';

const matchdayPrefix = '/api/v1/device/plugins/com.whysignage.matchday/assets/widget/index.html#';
type Summary = Awaited<ReturnType<typeof matchdayApi.list>>[number];

type StaticHtmlPolicy = { createHTML: (markup: string) => unknown };
let staticTemplatePolicy: StaticHtmlPolicy | null | undefined;
function toStaticTemplateHTML(markup: string): unknown {
  if (staticTemplatePolicy === undefined) {
    const tt = (window as unknown as {
      trustedTypes?: { createPolicy?: (name: string, rules: { createHTML: (s: string) => string }) => StaticHtmlPolicy };
    }).trustedTypes;
    try {
      staticTemplatePolicy = tt?.createPolicy
        ? tt.createPolicy('whysignage-matchday-template', { createHTML: (s) => s })
        : null;
    } catch {
      staticTemplatePolicy = null;
    }
  }
  return staticTemplatePolicy ? staticTemplatePolicy.createHTML(markup) : markup;
}

export function MatchdayControl() {
  const { locale } = useI18n();
  const { tr } = matchCopy(locale);
  const panel = useRef<HTMLDivElement>(null);
  const [games,setGames] = useState<Summary[]>([]);
  const [devices,setDevices] = useState<Device[]>([]);
  const [game,setGame] = useState('');
  const [device,setDevice] = useState('');
  const [error,setError] = useState('');
  const [message,setMessage] = useState('');
  const [busy,setBusy] = useState(false);
  useEffect(()=>{
    let disposed = false;
    Promise.all([matchdayApi.list(),api.listDevices()]).then(([g,d])=>{
      if(disposed)return;
      setGames(g);setDevices(d.filter(x=>x.pairing_status==='approved'));setGame(g[0]?.id||'');
    }).catch((e: Error)=>{if(!disposed)setError(e.message);});
    return ()=>{disposed=true;};
  },[]);
  useEffect(()=>{
    const node=panel.current;
    if(!node||!game)return;
    const shadow=node.shadowRoot??node.attachShadow({mode:'open'});
    const style=document.createElement('style');style.textContent=styles;
    const template=document.createElement('template');template.innerHTML=toStaticTemplateHTML(scriptMarkup) as string;
    const operator=document.createElement('div');operator.className='operator';operator.append(template.content.cloneNode(true));
    matchCopy(locale).localize(operator);
    shadow.replaceChildren(style,operator);
    const images = new Map<string,string>();
    let closed = false;
    async function withLogos(result: import('../matchday/panel').Frame) {
      const t=result.state.theme as Record<string,unknown>;
      const ids=['homeLogo','awayLogo','sponsorLogo'].map(slot=>t[slot]).filter((id):id is string=>typeof id==='string'&&/^\d{1,15}-[0-9a-f]{32}\.png$/.test(id));
      for(const [id,url] of images) if(!ids.includes(id)){URL.revokeObjectURL(url);images.delete(id);}
      await Promise.all([...new Set(ids)].map(async id=>{
        if(images.has(id))return;
        try{
          const blob=await matchdayApi.logo(game,id);
          if(!closed&&!images.has(id))images.set(id,URL.createObjectURL(blob));
        }catch{/* The board remains useful if one image is unavailable. */}
      }));
      return result;
    }
    const mounted=mountPanel(shadow,{
      tr,
      read:()=>matchdayApi.read(game).then(withLogos),
      command:(revision,cmd)=>(cmd.type==='graphics' ? matchdayApi.graphics(game,revision,cmd.theme,cmd.uploads)
        :matchdayApi.command(game,revision,cmd)).then(withLogos),
      logo:id=>images.get(id)||'',
    });
    return ()=>{closed=true;mounted.stop();shadow.replaceChildren();for(const url of images.values())URL.revokeObjectURL(url);};

  },[game,locale]);
  async function create() {
    setBusy(true);setError('');setMessage('');
    try{
      const r=await matchdayApi.create();
      setGames(await matchdayApi.list());setGame(r.id);
    }catch(e){ setError((e as Error).message); }
    finally{setBusy(false);}
  }
  async function assign(enable:boolean) {
    if(!game||!device)return;
    setBusy(true);setError('');setMessage('');
    try{
      await matchdayApi.assignment(game,device,enable);
      setMessage(tr(enable?'Schermo assegnato alla partita.':'Assegnazione revocata.'));
    }catch(e){setError((e as Error).message);}
    finally{setBusy(false);}
  }
  async function createPlaylist() {
    if (!game) return;
    setBusy(true);setError('');setMessage('');
    try {
      const currentGame=games.find(g=>g.id===game);
      const name='Matchday · '+(currentGame?.event||currentGame?.sport||'Tabellone')+' · '+game.slice(-5);
      const marker=matchdayPrefix+game;
      const existing=(await api.listPlaylists()).find(p=>p.name===name&&p.items.length===1&&p.items[0].url===marker);
      const playlist=existing??await api.createPlaylist({name,sync_enabled:false,items:[{
        id:'matchday-board',type:'web',url:marker,infinite:true,duration_ms:10000,order:0,
      }]});
      setMessage(playlist.name+' · '+tr('Playlist pronta. Aggiungila a una zona dello schermo e pubblica il layout.'));
    }catch(e){ setError((e as Error).message); }
    finally{setBusy(false);}
  }
  return <section aria-label="Matchday" className="space-y-3 rounded-xl border border-slate-700 p-4">
    <h2 className="text-xl font-semibold">Matchday</h2>
    <p className="text-sm">{tr("Il tabellone è supportato da WhySignage Web Player. La regia e i dati della partita rimangono nel tuo Core.")}</p>
    <div className="flex flex-wrap items-end gap-3">
      <label className="grid gap-1">{tr("Partita")}
        <select value={game} onChange={e=>{setGame(e.target.value);setMessage('');}} className="rounded border border-slate-600 bg-slate-900 p-2">
          <option value="">{tr("Seleziona")}</option>
          {games.map(g=><option key={g.id} value={g.id}>{g.event||g.sport} · {g.id.slice(-5)}</option>)}
        </select>
      </label>
      <button disabled={busy} onClick={()=>void create()} className="rounded bg-sky-700 px-3 py-2">{tr("Crea partita")}</button>
      {game && <>
        <label className="grid gap-1">{tr("Schermo")}
          <select value={device} onChange={e=>{setDevice(e.target.value);setMessage('');}} className="rounded border border-slate-600 bg-slate-900 p-2">
            <option value="">{tr("Seleziona")}</option>
            {devices.map(d=><option key={d.id} value={d.id}>{d.name||d.hostname||d.id}</option>)}
          </select>
        </label>
        <button disabled={busy||!device} onClick={()=>void assign(true)} className="rounded bg-sky-700 px-3 py-2">{tr("Assegna")}</button>
        <button disabled={busy||!device} onClick={()=>void assign(false)} className="rounded border border-slate-600 px-3 py-2">{tr("Revoca")}</button>
      </>}
    </div>
    {game && <div className="space-y-2">
      <button disabled={busy} onClick={()=>void createPlaylist()} className="rounded border border-slate-600 px-3 py-2">{tr("Crea playlist del tabellone")}</button>
      <details className="text-sm">
        <summary>{tr("Aggiungi il tabellone a una playlist esistente")}</summary>
        <label className="grid gap-1">{tr("Elemento Web nella playlist del player")}
          <input readOnly value={matchdayPrefix+game} onFocus={e=>e.currentTarget.select()} className="w-full rounded border border-slate-600 bg-slate-900 p-2"/>
        </label>
      </details>
    </div>}
    {error&&<p role="alert" className="text-red-300">{error}</p>}
    {message&&<p role="status">{message}</p>}
    {game&&<div ref={panel}/>}
  </section>;
}
