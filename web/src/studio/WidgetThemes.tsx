import {useState,useEffect} from 'react';
import {api} from '../api';
import {resolveEffectiveTheme,type ThemeTokens} from './brandStudioLogic';
export type Profile={base:ThemeTokens;sites:Record<string,ThemeTokens>};
export type Settings={revision:number;default?:Profile;seasonal?:Profile;start?:string;end?:string};
export function WidgetThemes({base,sites,it,easy,restore}:{base:ThemeTokens;sites:Record<string,Partial<ThemeTokens>>;it:boolean;easy:boolean;restore:(p:Profile)=>void}){
 const t=(a:string,b:string)=>it?a:b;
 const [settings,set]=useState<Settings>(),[msg,note]=useState(''),[busy,lock]=useState(false),[from,start]=useState(''),[to,end]=useState('');
 useEffect(()=>{let active=true;api.widgetThemes().then(v=>{if(active)set(v)}).catch(()=>{if(active)note(t('Tema non disponibile','Theme unavailable'))});return()=>{active=false}},[]);
 const current={base,sites:Object.fromEntries(Object.keys(sites).map(k=>[k,resolveEffectiveTheme(base,sites,k)]))};
 async function save(kind:'default'|'seasonal'|'reset'|'cancel'){
  if(!settings||busy)return;
  const next={...settings};
  if(kind==='default')next.default=current;
  if(kind==='seasonal'){
   if(!from||!to||from>=to){note(t('Verifica il periodo','Check date range'));return}
   next.seasonal=current;next.start=new Date(from).toISOString();next.end=new Date(to).toISOString();
  }
  if(kind==='cancel'||kind==='reset'){delete next.seasonal;delete next.start;delete next.end}
  if(kind==='reset')delete next.default;
  if(!confirm(t('Aggiornare i widget compatibili di tutto il workspace al prossimo caricamento?','Update compatible widgets throughout this workspace on next load?')))return;
  lock(true);
  try{set(await api.saveWidgetThemes(next));note(t('Salvato. I widget si aggiornano alla riapertura.','Saved. Reopen widgets to see the change.'))}
  catch{note(t('Controlla il contrasto, il font e la revisione. Ricarica prima di riprovare.','Check contrast, font and revision. Reload before retrying.'))}finally{lock(false)}
 }
 return <details className="p-3 text-sm border rounded-xl border-slate-700"><summary className="cursor-pointer font-semibold">{t('Tema dei plugin','Plugin theme')} · {settings?.default?t('Attivo','Enabled'):t('Originale','Original')}</summary>
 <p className="my-2">{t('Colori e font di sistema. Le sedi prevalgono sui gruppi. Gli avvisi di emergenza conservano il proprio stile.','Colours and system fonts. Locations override groups. Emergency messages retain their own styling.')}</p>
 <fieldset disabled={!settings||busy} className="grid gap-2">
 <button className="p-2 rounded-lg bg-emerald-700 text-white" onClick={()=>save('default')}>{t('Applica ai plugin','Apply to plugins')}</button>
 {settings?.default&&<button onClick={()=>restore(settings.default!)}>{t('Carica tema salvato','Load saved theme')}</button>}
 {settings?.seasonal&&<><p>{new Date(settings.start!).toLocaleString()} – {new Date(settings.end!).toLocaleString()}</p>
 <button onClick={()=>save('cancel')}>{t('Rimuovi periodo','Cancel period')}</button></>}
 {!easy&&<><label>{t('Dal · ora del browser','From · browser time')}<input type="datetime-local" value={from} onChange={e=>start(e.target.value)}/></label>
 <label>{t('Al','Until')}<input type="datetime-local" value={to} onChange={e=>end(e.target.value)}/></label>
 <button onClick={()=>save('seasonal')}>{t('Programma variante temporanea','Schedule temporary variant')}</button></>}
 <button onClick={()=>save('reset')}>{t('Ripristina tutti gli stili originali','Restore all original styles')}</button>
 </fieldset><output>{msg}</output></details>
}
