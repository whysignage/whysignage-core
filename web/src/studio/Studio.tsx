import {useState} from 'react';
import {BrandStudio} from './BrandStudio';
import {PosImport} from './PosImport';
import {ScreenCheck} from './ScreenCheck';
import {Campaign} from './Campaign';
import {Rollout} from './Rollout';
import {Schedule} from './Schedule';
import type {StudioProps} from './contracts';

const tools=[
 [BrandStudio,'Offerta e tema','Offer and theme','media.write templates.write'],
 [PosImport,'Prezzi e disponibilità','Prices and availability','menu.read'],
 [ScreenCheck,'Perché non si vede?','Why is it missing?','devices.read templates.read playlists.read media.read'],
 [Schedule,'Calendario','Calendar','templates.read templates.write devices.read'],
 [Campaign,'Obiettivi','Targets','playlists.read playlists.write media.read'],
 [Rollout,'Distribuzione graduale','Staged rollout','devices.write devices.read analytics.read templates.read playlists.read media.read']
] as const;
type Can=(permission:string)=>boolean;
export function studioTools(can:Can,easy:boolean){
 return tools.map((_,i)=>i).filter(i=>(!easy||i!==5)&&tools[i][3].split(' ').every(can)&&
   (i!==1||['menu.operate','menu.manage','templates.write'].some(can)));
}
const help=[
 ['Carica un logo e verifica i colori.|Controlla titolo e prezzo in anteprima.|Salva una copia e apri Calendario per programmarla.',
  'Load a logo and check its colours.|Preview title and price.|Save a copy and open Calendar to schedule it.'],
 ['Scegli il locale corretto.|Verifica i codici articolo e i prezzi in euro.|Conferma solo le variazioni desiderate. Il CSV non è una sincronizzazione live.',
  'Choose the correct venue.|Verify product codes and euro prices.|Confirm only intended changes. CSV import is not live sync.'],
 ['Scegli schermo e contenuto.|Simula data, ora e disponibilità della rete.|Confronta le previsioni con i passaggi registrati. Il player non conferma che il pannello sia acceso.',
  'Choose screen and media.|Simulate date, time and connectivity.|Compare predictions with logged plays. Player logs cannot verify physical panel power.'],
 ['Scegli la versione del tema salvata come template.|Scegli lo schermo e verifica la fascia UTC.|Conferma. Alla fine della fascia torna la normale programmazione.',
  'Select a saved template version.|Select the screen and check UTC times.|Confirm. Normal scheduling resumes outside this window.'],
 ['Seleziona una playlist e uno spot.|Controlla la frequenza e la durata prevista.|Crea una copia e verifica i passaggi dopo la distribuzione.',
  'Select a playlist and spot.|Check frequency and estimated duration.|Create a copy and verify plays after deployment.'],
 ['Scegli schermi pilota con un template precedente.|Distribuisci e attendi nuove prove di riproduzione.|Controlla ogni esito prima di estendere o ripristinare.',
  'Select pilot screens with a previous template.|Deploy and wait for fresh playback evidence.|Review each result before expanding or restoring.']
];
export function Studio(p:StudioProps & {can:Can}){
 const ids=studioTools(p.can,p.easy);
 const [active,open]=useState(-1), [step,next]=useState(0);
 const index=ids.includes(active)?active:ids[0];
 if(index===undefined)return null;
 const Panel=tools[index][0];
 const steps=help[index][p.it?0:1].split('|');
 return <section className="space-y-4 min-w-0" data-testid="screen-studio">
 <div className="flex flex-wrap gap-2">{ids.map(i=><button type="button" aria-pressed={i===index} key={i}
 className={'rounded-lg text-sm font-medium px-3 py-2 '+(i===index?'bg-emerald-700 text-white':'bg-slate-800 text-slate-200')}
 onClick={()=>{open(i);next(0)}}>{tools[i][p.it?1:2]}</button>)}</div>
 <details key={index} className="rounded-xl border border-slate-700 p-3 text-sm">
 <summary className="cursor-pointer font-medium">{p.it?'Guida interattiva':'Interactive guide'}</summary>
 <p className="py-3">{step+1}/3 · {steps[step]}</p>
 <button type="button" className="mr-3 underline disabled:opacity-40" disabled={!step} onClick={()=>next(step-1)}>{p.it?'Indietro':'Back'}</button>
 <button type="button" className="underline" onClick={()=>next((step+1)%3)}>{step===2?(p.it?'Ricomincia':'Restart'):(p.it?'Avanti':'Next')}</button>
 </details>
 <div className="min-w-0 rounded-xl bg-slate-900 p-4 text-slate-100 [&_select]:max-w-full [&_input]:max-w-full [&_select]:bg-slate-800 [&_input]:bg-slate-800 [&_input]:rounded-lg [&_select]:rounded-lg [&_label]:grid [&_label]:gap-1 [&_input]:p-2 [&_select]:p-2">
 <Panel {...p}/></div></section>
}
