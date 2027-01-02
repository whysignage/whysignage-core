import {useState} from 'react';
import {api} from '../api';
import type {StudioProps} from './contracts';

export function Schedule({templates,devices,schedules,refresh,it,easy}:StudioProps){
 const [template,setTemplate]=useState(''),[target,setTarget]=useState(''),[busy,lock]=useState(false),[msg,note]=useState('');
 const t=(a:string,b:string)=>it?a:b;
 const selected=templates.find(x=>x.id===template);
 const eligible=devices.filter(x=>x.pairing_status==='approved'&&!x.assignment_locked);
 const screen=eligible.find(x=>x.id===target);
 const rules=schedules.filter(s=>s.enabled&&(!s.target_device_ids?.length||s.target_device_ids.includes(target)));
 return <form className="grid gap-3 text-sm" onSubmit={async e=>{
   e.preventDefault(); if(busy||!selected||!screen)return;
   const data=new FormData(e.currentTarget);
   const get=(k:string)=>String(data.get(k)||'');
   const start=get('start'),end=get('end'),from=get('from'),to=get('to');
   if(start>end||from>=to){note(t('Controlla date e orari. Usa un intervallo nello stesso giorno.','Check dates and use a same-day time window.'));return}
   if(!confirm([selected.name,screen.name,start+' – '+end,from+' – '+to+' UTC'].join('\n')))return;
   lock(true);note('');
   try{
    const [ds,ts,ss]=await Promise.all([api.listDevices(),api.listTemplates(),api.listTemplateSchedules()]);
    if(!ds.some(x=>x.id===target&&!x.assignment_locked&&x.pairing_status==='approved')||
      !ts.some(x=>x.id===template&&x.updated_at===selected.updated_at)||
      ss.some(x=>x.enabled&&(!x.target_device_ids?.length||x.target_device_ids.includes(target))&&
      (!x.start_date||x.start_date<=end)&&(!x.end_date||x.end_date>=start)&&
      (x.time_mode==='local'||!x.start_hhmm||!x.end_hhmm||x.start_hhmm>=x.end_hhmm||x.start_hhmm<to&&x.end_hhmm>from)))
       throw Error(t('Dati cambiati o possibile conflitto. Controlla la programmazione.','Data changed or possible conflict. Check the schedule.'));
    await api.createTemplateSchedule({name:selected.name,template_id:template,target_device_ids:[target],enabled:true,start_date:start,end_date:end,start_hhmm:from,end_hhmm:to,time_mode:'utc',priority:10});
    note(t('Programmazione creata','Schedule created'));await refresh();
   }catch(err){note(String(err))}finally{lock(false)}
 }}>
 <fieldset disabled={busy} className="grid gap-3 sm:grid-cols-2 min-w-0">
 <label>Template<select required value={template} onChange={e=>setTemplate(e.target.value)}><option value="">—</option>{templates.map(x=><option key={x.id} value={x.id}>{x.name}</option>)}</select></label>
 <label>{t('Schermo','Screen')}<select required value={target} onChange={e=>setTarget(e.target.value)}><option value="">—</option>{eligible.map(x=><option key={x.id} value={x.id}>{x.name}</option>)}</select></label>
 <label>{t('Dal','From')}<input type="date" name="start" required/></label><label>{t('Al','Until')}<input type="date" name="end" required/></label>
 <label>{t('Inizio','Start')} UTC<input name="from" type="time" required defaultValue="10:00"/></label><label>{t('Fine','End')} UTC<input name="to" type="time" required defaultValue="14:00"/></label>
 </fieldset>
 {!easy&&rules.map(r=><p key={r.id}>{r.name} · {r.start_hhmm}–{r.end_hhmm} {r.time_mode}</p>)}
 <button disabled={busy} className="rounded-lg bg-emerald-700 text-white p-3">{t('Programma il template','Schedule template')}</button><output>{msg}</output></form>
}
