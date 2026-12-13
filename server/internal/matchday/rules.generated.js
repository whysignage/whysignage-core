// Generated from MIT WhySignage SDK Matchday at c2983871f4da50844256e15338edd6ddc7bf82c5.
// Do not edit by hand; see bundle.mjs.
(() => {
'use strict';
const m=Object.create(null);
const structuredClone=(value)=>JSON.parse(JSON.stringify(value));
m["baseball"]=(()=>{
const atBat = b => b.half==='top'?'away':'home';
function createBaseball(innings=9){
  return {innings,inning:1,half:'top',balls:0,strikes:0,outs:0,
    bases:[false,false,false],inningsRuns:[{home:null,away:0}],runs:{home:0,away:0},phase:'ready',winner:null};
}
function finish(b){
  b.phase='final';b.winner=b.runs.home>b.runs.away?'home':'away';return b;
}
function baseballChange(before, action, assert){
  const b=structuredClone(before), batting=atBat(b);
  b.phase='live';
  if(action.type==='ball'){
    assert(b.balls<4,'Conferma il nuovo battitore prima di continuare.');
    b.balls++;
  }else if(action.type==='strike'){
    assert(b.strikes<3,'Conferma l’esito prima di continuare.');
    b.strikes++;
  }else if(action.type==='foul'){
    if(b.strikes<2)b.strikes++;
  }else if(action.type==='batter'){
    b.balls=b.strikes=0;
  }else if(action.type==='base'){
    assert([1,2,3].includes(action.base),'Base non valida.');
    b.bases[action.base-1]=!b.bases[action.base-1];
  }else if(action.type==='run'){
    assert(b.runs[batting]<999,'Punteggio massimo raggiunto.');
    b.runs[batting]++;b.inningsRuns[b.inning-1][batting]++;
    if(b.half==='bottom'&&b.inning>=b.innings&&b.runs.home>b.runs.away)return finish(b);
  }else if(action.type==='out'){
    b.outs++;b.balls=b.strikes=0;
    if(b.outs===3){
      b.phase='break';b.outs=0;b.bases.fill(false);
      if(b.half==='top'){
        if(b.inning>=b.innings&&b.runs.home>b.runs.away)return finish(b);
        b.half='bottom';b.inningsRuns[b.inning-1].home=0;
      }else{
        if(b.inning>=b.innings&&b.runs.home!==b.runs.away)return finish(b);
        assert(b.inning<99,'Numero massimo di inning raggiunto.');
        b.half='top';b.inning++;b.inningsRuns.push({home:null,away:0});
      }
    }
  }else if(action.type==='toggle')b.phase=before.phase==='live'?'break':'live';
  return b;
}

return {atBat,createBaseball,baseballChange};
})();
m["field-sports"]=(()=>{
const rugbyPoints=Object.freeze({try:5,conversion:2,penaltyTry:7,penaltyGoal:3,drop:3});
const elapsedSport=sport=>sport==='football'||sport==='rugby';
const expiryMap=(arr,remaining)=>arr.map(p=>({...p,ms:remaining-p.threshold})).filter(p=>p.ms>0);
const shiftPenalties=(arr,current,next)=>arr.filter(p=>p.threshold<current).map(p=>({...p,threshold:p.threshold+next-current}));

return {rugbyPoints,elapsedSport,expiryMap,shiftPenalties};
})();
m["football"]=(()=>{
const rival=side=>side==='home'?'away':'home';
const shootout=first=>({next:first,home:[],away:[],winner:null});
function shoot(s,side,scored){
  const next=structuredClone(s);
  next[side].push(scored);
  next.next=rival(side);
  const a=next.home.filter(Boolean).length,b=next.away.filter(Boolean).length;
  const h=next.home.length,v=next.away.length;
  if (h<=5&&v<=5){
    if(a>b+5-v)next.winner='home';
    if(b>a+5-h)next.winner='away';
  } else if(h===v&&a!==b)next.winner=a>b?'home':'away';
  if(next.winner)next.next=null;
  return next;
}

return {shootout,shoot};
})();
m["volleyball"]=(()=>{
const pair=()=>({home:0,away:0});
function createVolley(bestOf=5){
  return {bestOf,points:pair(),sets:pair(),timeouts:pair(),history:[],phase:'ready',winner:null};
}
function volleyTarget(v){return v.sets.home+v.sets.away===v.bestOf-1?15:25;}
function volleyChange(v,side,type){
  const next=structuredClone(v),other=side==='home'?'away':'home';
  if(type==='timeout'){
    next.timeouts[side]++;
    next.phase='break';
    return next;
  }
  next.phase='live';
  if(++next.points[side]>=volleyTarget(v)&&next.points[side]-next.points[other]>=2){
    next.history.push({...next.points});
    next.sets[side]++;
    next.points=pair();
    next.timeouts=pair();
    if(next.sets[side]>next.bestOf/2){next.phase='final';next.winner=side;}
    else next.phase='break';
  }
  return next;
}

return {createVolley,volleyTarget,volleyChange};
})();
m["racket"]=(()=>{
const racketSport = sport => sport==='tennis'||sport==='padel';
const pair=()=>({home:0,away:0});
function createRacket({bestOf=3,deuce='advantage',deciding='regular'}={}){
  return {bestOf,deuce,deciding,games:pair(),points:pair(),sets:pair(),history:[],deuces:0,phase:'ready',winner:null};
}
const rival = side => side==='home'?'away':'home';
function tieTarget(r){
  if(r.phase==='final')return 0;
  const deciding=r.sets.home+r.sets.away===r.bestOf-1;
  if(deciding&&r.deciding==='match10')return 10;
  if(r.games.home===6&&r.games.away===6)return deciding&&r.deciding==='final10'?10:7;
  return 0;
}
function racketPoint(r,side){
  const out=structuredClone(r),other=rival(side),target=tieTarget(r);
  out.phase='live';
  const p=out.points;
  p[side]++;
  if(target){
    if(p[side]>=target&&p[side]-p[other]>=2){
      const matchTie=r.sets.home+r.sets.away===r.bestOf-1&&r.deciding==='match10';
      if(!matchTie)out.games[side]++;
      return finishSet(out,side,{...p},matchTie);
    }
    return out;
  }
  if(p.home===p.away&&p.home>=3)out.deuces=Math.min(3,r.deuces+1);
  const decider=(r.deuce==='golden'&&r.deuces>=1)||(r.deuce==='star'&&r.deuces>=3);
  if(p[side]>=4&&(p[side]-p[other]>=2||decider)){
    out.games[side]++;out.deuces=0;out.points=pair();
    if(out.games[side]>=6&&out.games[side]-out.games[other]>=2)return finishSet(out,side,null,false);
  } else if(p.home===p.away&&p.home>3){
    out.points={home:3,away:3}; // A deuce cycle has no effect on future advantage scoring.
  }
  return out;
}
function finishSet(out,side,tie,matchTie){
  out.history.push({games:{...out.games},tie,matchTie});out.sets[side]++;
  out.games=pair();out.points=pair();out.deuces=0;
  if(out.sets[side]>out.bestOf/2){out.winner=side;out.phase='final';}
  else out.phase='break';
  return out;
}
function racketView(r) {
  const tie=tieTarget(r), points=pair();
  for(const s of ['home','away']){
    if(tie)points[s]=r.points[s];
    else if(r.points[s]>=3&&r.points[rival(s)]>=3)points[s]=r.points[s]>r.points[rival(s)]?'AD':40;
    else points[s]=[0,15,30,40][Math.min(3,r.points[s])];
  }
  const decider=!tie&&r.points.home===3&&r.points.away===3;
  const call=decider&&r.deuce==='golden'?'PUNTO D’ORO':decider&&r.deuce==='star'&&r.deuces===3?'STAR POINT':null;
  return {...r,points,tie,call};
}

return {racketSport,createRacket,tieTarget,racketPoint,racketView};
})();
m["rally"]=(()=>{
const pair=()=>({home:0,away:0});
const rival=side=>side==='home'?'away':'home';
const rallySport = sport => sport==='tabletennis'||sport==='badminton';
function createRally(sport,{bestOf=3,target=21,first='home'}={}){
  return {sport,bestOf,target:sport==='tabletennis'?11:target,first,server:first,
    points:pair(),games:pair(),history:[],phase:'ready',winner:null};
}
function rallyPoint(r,side) {
  const next=structuredClone(r),other=rival(side);
  next.phase='live';
  const p=++next.points[side],o=next.points[other];
  const cap=next.sport==='badminton'?(next.target===21?30:21):Infinity;
  if((p>=next.target&&p-o>=2)||p>=cap){
    next.history.push({...next.points});next.games[side]++;
    next.phase='break';next.points=pair();
    next.first=next.sport==='tabletennis'?rival(r.first):side;
    next.server=next.first;
    if(next.games[side]>next.bestOf/2){next.phase='final';next.winner=side;}
  }else if(next.sport==='badminton'){
    next.server=side;
  }else{
    const total=p+o;
    next.server=(total>=20?(total-20)%2:Math.floor(total/2)%2)?rival(next.first):next.first;
  }
  return next;
}

return {rallySport,createRally,rallyPoint};
})();
m["gridiron"]=(()=>{
const gridPoints=Object.freeze({touchdown:6,fieldGoal:3,safety:2,extra:1,two:2,defensiveTwo:2});
const emptyDrive=()=>({team:null,down:null,distance:null});
const gridState=()=>({drive:emptyDrive(),tryTeam:null});

return {gridPoints,emptyDrive,gridState};
})();
m["match"]=(()=>{
const {rallySport,createRally,rallyPoint}=m["rally"];
const {gridPoints,emptyDrive,gridState}=m["gridiron"];
const {atBat,baseballChange,createBaseball}=m["baseball"];
const {elapsedSport,rugbyPoints,expiryMap,shiftPenalties}=m["field-sports"];
const {shootout,shoot}=m["football"];
const {createVolley,volleyTarget,volleyChange}=m["volleyball"];
const {racketSport,createRacket,racketPoint,racketView}=m["racket"];
const rules = Object.freeze({
  basket: Object.freeze({ periods: 4, minutes: 10, extraMinutes: 5, label: 'QUARTO', short: 'Q', values: [1, 2, 3], shot: true }),
  futsal: Object.freeze({ periods: 2, minutes: 20, extraMinutes: 5, label: 'TEMPO', short: 'T', values: [1], shot: false }),
  football: Object.freeze({periods:2,minutes:45,extraMinutes:15,values:[1]}),
  handball: Object.freeze({periods:2,minutes:30,extraMinutes:5,values:[1]}),
  rugby: Object.freeze({periods:2,minutes:40,extraMinutes:10,values:[]}),
  hockey: Object.freeze({periods:3,minutes:20,extraMinutes:5,values:[1]}),
  gridiron: Object.freeze({periods:4,minutes:15,extraMinutes:10,values:[]}),
  waterpolo: Object.freeze({periods:4,minutes:8,extraMinutes:3,values:[1],shot:true})
});
const theme = { layout:'arena', bg:'#10182a', accent:'#e1fd57', fg:'#ffffff', homeColor:'#63caf7', awayColor:'#ff9474',
  homeName:'Casa', awayName:'Ospiti', event:'Campo centrale', homeLogo:null, awayLogo:null, sponsorLogo:null,
  sponsor:'', sponsorMode:'breaks' };
const duration = (sport,min)=> (min+(elapsedSport(sport)?30:0))*60000;
const timer = ms => ({ ms, end:null });
const remaining = (c, now) => c.end === null ? c.ms : Math.max(0,c.end-now);
const pause = (c,n) => timer(remaining(c,n));
const run = (c,n) => ({ms:c.ms,end:n+c.ms});
const side = () => ({ score:0, fouls:0, timeouts:0 });
function fresh(sport='basket', minutes=rules[sport]?.minutes||0, format) {
  if(racketSport(sport))return {version:1,sport,racket:createRacket(format),theme:{...theme},undo:null,rev:0};
  if(sport==='volleyball')return {version:1,sport,volley:createVolley(format?.bestOf),theme:{...theme},undo:null,rev:0};
  if(rallySport(sport))return {version:1,sport,rally:createRally(sport,format),theme:{...theme},undo:null,rev:0};
  if(sport==='baseball')return {version:1,sport,baseball:createBaseball(format?.innings),theme:{...theme},undo:null,rev:0};
  const s={version:1,sport,minutes,phase:'ready',period:1,clock:timer(duration(sport,minutes)),
    shot:timer(24000),home:side(),away:side(),theme:{...theme},undo:null,rev:0};
  if(sport==='football')Object.assign(s,{added:0,shootout:null,home:{...s.home,yellow:0,red:0},away:{...s.away,yellow:0,red:0}});
  if(sport==='handball'||sport==='rugby'||sport==='waterpolo')s.suspensions={home:[],away:[]};
  if(sport==='rugby'){
    s.rugby={conversion:null,tries:{home:0,away:0}};
    Object.assign(s.home,{yellow:0,red:0});Object.assign(s.away,{yellow:0,red:0});
  }
  if(sport==='hockey')s.penalties={home:[],away:[]};
  if(sport==='gridiron'){s.grid=gridState();s.shot=timer(0);}
  if(sport==='waterpolo'){
    s.water={full:format?.full??28,short:format?.short??18,exclusion:format?.exclusion??18};
    s.shot=timer(s.water.full*1000);
  }
  return s;
}
class Invalid extends Error {}
const reject = (message) => { throw new Invalid(message); };
const int = (v,lo,hi) => { if (!Number.isInteger(v) || v<lo || v>hi) reject('Valore non valido.'); return v; };
const text = (v,n,req=false) => {
  if(typeof v!=='string') reject('Testo non valido.');
  const s=v.trim();
  if ([...s].length>n || (req && !s) || /[\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/u.test(s)) reject('Testo non valido.');
  return s;
};
const of = (v, a) => { if (!a.includes(v)) reject('Scelta non valida.'); return v; };
const hex = v => { if(typeof v!=='string'||!/^#[0-9a-f]{6}$/i.test(v)) reject('Colore non valido.'); return v; };
const lum = c => [1,3,5].map(i=>parseInt(c.slice(i,i+2),16)/255).map(v=>v<=0.04045?v/12.92:((v+0.055)/1.055)**2.4)
  .reduce((a,v,i)=>a+v*[.2126,.7152,.0722][i],0);
const ratio = (a,b) => (Math.max(lum(a),lum(b))+.05)/(Math.min(lum(a),lum(b))+.05);
function normalize(s,n) {
  if(!s.racket && !s.volley && !s.baseball && !s.rally && s.phase==='live' && !remaining(s.clock,n)) {
    const next=structuredClone(s);
    next.phase='break'; next.clock=timer(0);next.shot=pause(next.shot,next.grid?s.clock.end:n);
    return next;
  }
  return s;
}
function visual(s,n) {
  s=normalize(s,n);
  const {undo,clock,shot,...visible}=s;
  if(s.racket)return {...visible,racket:racketView(s.racket),phase:s.racket.phase,canUndo:!!undo};
  if(s.rally)return {...visible,phase:s.rally.phase,canUndo:!!undo};
  if(s.volley)return {...visible,volley:{...s.volley,target:volleyTarget(s.volley)},phase:s.volley.phase,canUndo:!!undo};
  if(s.baseball)return {...visible,baseball:{...s.baseball,batting:atBat(s.baseball)},phase:s.baseball.phase,canUndo:!!undo};
  const remainingMs=remaining(clock,n);
  const timedElapsed=elapsedSport(s.sport)?{elapsedMs:duration(s.sport,s.period<=2?s.minutes:rules[s.sport].extraMinutes)-remainingMs}:null;
  const penalties=s.penalties?{penalties:{home:expiryMap(s.penalties.home,remainingMs),away:expiryMap(s.penalties.away,remainingMs)}}:null;
  const suspensions=s.suspensions?{suspensions:Object.fromEntries(Object.entries(s.suspensions).map(([k,arr])=>[k,arr.map(threshold=>remainingMs-threshold).filter(ms=>ms>0).sort((a,b)=>a-b)]))}:null;
  return {...visible,...timedElapsed,...(s.sport==='football'?{footballMs:timedElapsed.elapsedMs}:null),...penalties,...suspensions,canUndo:!!undo,clockMs:remainingMs,shotMs:remaining(shot,n),
    running:clock.end!==null,shotRunning:shot.end!==null&&remaining(shot,n)>0};
}
function transition(old,c,n) {
  const s=structuredClone(normalize(old,n));
  const spec=rules[s.sport];
  if (!c || typeof c !=='object' || Array.isArray(c)) reject('Comando non valido.');
  const phase=s.racket?.phase||s.volley?.phase||s.baseball?.phase||s.rally?.phase||s.phase;
  const stopped = () => { if (phase==='live') reject('Metti prima in pausa il cronometro.'); };
  const playable = () => { if (phase==='final') reject('La partita è terminata.'); };
  if (c.type==='theme') {
    const t=c.theme;
    if(!t || typeof t!=='object' || Array.isArray(t)) reject('Grafica non valida.');
    const result={...s.theme,layout:of(t.layout,['arena','clean','compact']),
      bg:hex(t.bg),fg:hex(t.fg),accent:hex(t.accent),homeColor:hex(t.homeColor),awayColor:hex(t.awayColor),
      homeName:text(t.homeName,22,true),awayName:text(t.awayName,22,true),event:text(t.event,42),
      sponsor:text(t.sponsor,42),sponsorMode:of(t.sponsorMode,['always','breaks','off'])};
    for (const k of ['fg','accent','homeColor','awayColor']) if (ratio(result[k],result.bg)<4.5) reject('Aumenta il contrasto tra colori e sfondo.');
    s.theme=result;
  } else if (c.type==='logo') {
    const field=of(c.field,['homeLogo','awayLogo','sponsorLogo']);
    if(c.id!==null && (typeof c.id!=='string'||!/^\d{1,15}-[0-9a-f]{32}\.png$/.test(c.id))) reject('Logo non valido.');
    s.theme[field]=c.id;
  } else if (c.type==='new') {
    stopped();
    if(phase==='shootout')reject('Concludi prima i rigori.');
    if(phase!=='ready' && c.confirm!==true) reject('Conferma la nuova partita.');
    const sport=of(c.sport,['basket','futsal','tennis','padel','football','handball','volleyball','baseball','rugby','hockey','tabletennis','badminton','gridiron','waterpolo']);
    if(racketSport(sport)){
      const bestOf=of(c.bestOf,sport==='padel'?[3]:[3,5]);
      const deuce=of(c.deuce,sport==='padel'?['star','advantage','golden']:['advantage','golden']);
      const deciding=of(c.deciding,['regular','final10','match10']);
      return {...fresh(sport,0,{bestOf,deuce,deciding}),theme:s.theme,rev:old.rev+1};
    }
    if(sport==='volleyball')return {...fresh(sport,0,{bestOf:of(c.bestOf,[3,5])}),theme:s.theme,rev:old.rev+1};
    if(sport==='baseball')return {...fresh(sport,0,{innings:of(c.innings,[5,7,9])}),theme:s.theme,rev:old.rev+1};
    if(rallySport(sport)){
      const bestOf=of(c.bestOf,sport==='tabletennis'?[3,5,7]:[3]),first=of(c.first,['home','away']);
      const target=sport==='badminton'?of(c.target,[15,21]):11;
      return {...fresh(sport,0,{bestOf,first,target}),theme:s.theme,rev:old.rev+1};
    }
    const minutes=int(c.minutes,1,60);
    if(sport==='waterpolo'){
      const full=int(c.full,10,60),short=int(c.short,5,full),exclusion=int(c.exclusion,5,60);
      return {...fresh(sport,minutes,{full,short,exclusion}),theme:s.theme,rev:old.rev+1};
    }
    return {...fresh(sport,minutes),theme:s.theme,rev:old.rev+1};
  } else if(s.rally){
    if(c.type==='undo'){
      if(!s.undo)reject('Nessuna variazione da annullare.');
      s.rally=s.undo;s.undo=null;
    }else if(c.type==='point'){
      playable();s.undo=s.rally;s.rally=rallyPoint(s.rally,of(c.side,['home','away']));
    }else if(c.type==='toggle'){
      playable();s.rally.phase=phase==='live'?'break':'live';
    }else reject('Comando non disponibile per questo sport.');
  } else if(s.baseball){
    if(c.type==='undo'){
      if(!s.undo)reject('Nessuna variazione da annullare.');
      s.baseball=s.undo;s.undo=null;
    }else{
      playable();
      of(c.type,['ball','strike','foul','batter','base','run','out','toggle']);
      s.undo=s.baseball;
      s.baseball=baseballChange(s.baseball,c,(ok,msg)=>{if(!ok)reject(msg);});
    }
  } else if(s.racket){
    if(c.type==='point'){
      playable();
      const side=of(c.side,['home','away']);
      s.undo=s.racket;s.racket=racketPoint(s.racket,side);
    }else if(c.type==='undo'){
      if(!s.undo)reject('Nessun punto da annullare.');
      s.racket=s.undo;s.undo=null;
    }else if(c.type==='toggle'){
      playable();
      s.racket.phase=phase==='live'?'break':'live';
    }else reject('Comando non disponibile per questo sport.');
  } else if(s.volley){
    if(c.type==='point'||c.type==='timeouts'){
      playable();
      const side=of(c.side,['home','away']);
      if(c.type==='timeouts'&&s.volley.timeouts[side]>=2)reject('Timeout esauriti per questo set.');
      s.undo=s.volley;s.volley=volleyChange(s.volley,side,c.type==='timeouts'?'timeout':'point');
    }else if(c.type==='undo'){
      if(!s.undo)reject('Nessuna variazione da annullare.');
      s.volley=s.undo;s.undo=null;
    }else if(c.type==='toggle'){
      playable();s.volley.phase=phase==='live'?'break':'live';
    }else reject('Comando non disponibile per questo sport.');
  } else if(c.type==='added'){
    playable();if(s.sport!=='football'||s.shootout)reject('Recupero non disponibile.');
    s.added=int(c.minutes,0,30);
  } else if(c.type==='period-end'){
    playable();if(!elapsedSport(s.sport)||s.shootout||!['live','paused'].includes(phase))reject('Il tempo non è in corso.');
    s.clock=pause(s.clock,n);s.phase='break';s.undo=null;
  } else if(c.type==='shootout'){
    if(!['football','waterpolo'].includes(s.sport)||phase!=='break'||!(s.water?[4]:[2,4]).includes(s.period)||s.shootout||s.home.score!==s.away.score)reject('I rigori richiedono una partita in parità a fine tempo.');
    s.shootout=shootout(of(c.side,['home','away']));s.phase='shootout';s.undo=null;
  } else if(c.type==='kick'){
    if(!s.shootout||s.shootout.winner||s.shootout.next!==c.side||typeof c.scored!=='boolean')reject('Tiro non valido o fuori turno.');
    s.undo={shootout:s.shootout,phase:s.phase};
    s.shootout=shoot(s.shootout,c.side,c.scored);
    if(s.shootout.winner)s.phase='final';
  } else if(c.type==='rugby-score'||c.type==='rugby-no-conversion'){
    playable();if(!s.rugby)reject('Comando disponibile solo nel rugby.');
    const side=of(c.side,['home','away']);
    const kind=c.type==='rugby-score'?of(c.kind,Object.keys(rugbyPoints)):null;
    if((kind==='conversion'||kind===null)&&s.rugby.conversion!==side)reject('Non c’è una trasformazione in attesa per questa squadra.');
    if(kind!==null&&kind!=='conversion'&&s.rugby.conversion)reject('Conferma prima l’esito della trasformazione.');
    s.undo={rugby:structuredClone(s.rugby),side,prev:s[side].score};
    if(kind)s[side].score=int(s[side].score+rugbyPoints[kind],0,999);
    if(kind==='try'||kind==='penaltyTry')s.rugby.tries[side]++;
    s.rugby.conversion=kind==='try'?side:null;
  } else if(c.type==='ice-penalty'||c.type==='ice-release'){
    playable();if(!s.penalties)reject('Comando disponibile solo nell’hockey.');
    const side=of(c.side,['home','away']),current=remaining(s.clock,n);
    const active=s.penalties[side].filter(p=>p.threshold<current);
    s.undo={penalties:s.penalties};
    if(c.type==='ice-release'){
      const index=active.findIndex(p=>p.minutes===2);
      if(index<0)reject('Nessuna penalità minore da chiudere.');
      active.splice(index,1);
    }else{
      if(active.length>=8)reject('Troppe penalità da visualizzare.');
      const minutes=of(c.minutes,[2,5]);active.push({minutes,threshold:current-minutes*60000});
    }
    s.penalties={...s.penalties,[side]:active};
  } else if(c.type==='grid-score'||c.type==='grid-no-try'){
    playable();if(!s.grid)reject('Comando disponibile solo nel football americano.');
    const side=of(c.side,['home','away']);
    const kind=c.type==='grid-score'?of(c.kind,Object.keys(gridPoints)):null;
    const conversion=['extra','two','defensiveTwo',null].includes(kind);
    if(conversion){
      if(!s.grid.tryTeam||(kind==='defensiveTwo'?s.grid.tryTeam===side:s.grid.tryTeam!==side))reject('Try non valido per questa squadra.');
    }else if(s.grid.tryTeam)reject('Conferma prima l’esito del try.');
    s.undo={grid:structuredClone(s.grid),side,prev:s[side].score};
    if(kind)s[side].score=int(s[side].score+gridPoints[kind],0,999);
    s.grid={drive:emptyDrive(),tryTeam:kind==='touchdown'?side:null};
    if(s.phase==='live'){s.clock=pause(s.clock,n);s.phase='paused';}
    s.shot=timer(0);
  } else if(c.type==='grid-drive'){
    playable();if(!s.grid||s.grid.tryTeam)reject('Down non disponibile durante il try.');
    const team=of(c.side,['home','away']),down=int(c.down,1,4);
    const distance=c.distance==='goal'?'goal':int(c.distance,1,99);
    s.undo={grid:structuredClone(s.grid),side:team,prev:s[team].score};
    s.grid.drive={team,down,distance};
  } else if(c.type==='grid-play'){
    playable();if(!s.grid)reject('Play clock non disponibile.');
    const seconds=of(c.seconds,[0,25,40]);s.shot=seconds?run(timer(seconds*1000),n):timer(0);
  } else if(c.type==='water-restart'){
    playable();if(!s.water||s.shootout)reject('Possesso non disponibile.');
    const keep=Math.max(remaining(s.shot,n),s.water.short*1000);
    s.shot=s.phase==='live'?run(timer(keep),n):timer(keep);
  } else if(c.type==='water-release'){
    playable();if(!s.water)reject('Comando disponibile solo nella pallanuoto.');
    const side=of(c.side,['home','away']),current=remaining(s.clock,n),active=s.suspensions[side].filter(v=>v<current);
    if(!active.length)reject('Nessuna espulsione attiva.');
    s.undo={suspensions:s.suspensions};s.suspensions={...s.suspensions,[side]:active.slice(1)};
  } else if(c.type==='suspension'||c.type==='rugby-yellow'){
    playable();
    if((c.type==='rugby-yellow'&&s.sport!=='rugby')||(c.type==='suspension'&&!['handball','waterpolo'].includes(s.sport)))reject('Sospensione non disponibile.');
    const side=of(c.side,['home','away']),nowLeft=remaining(s.clock,n);
    const durationMs=c.type==='rugby-yellow'?600000:s.water?s.water.exclusion*1000:120000;
    s.undo={suspensions:s.suspensions,side,yellow:s[side].yellow};
    const active=s.suspensions[side].filter(v=>v<nowLeft);
    if(active.length>=8)reject('Troppe sospensioni da visualizzare.');
    s.suspensions={...s.suspensions,[side]:[...active,nowLeft-durationMs]};
    if(c.type==='rugby-yellow')s[side].yellow++;
  } else if(c.type==='toggle') {
    playable();
    if(s.shootout)reject('Cronometro non disponibile ai rigori.');
    if(s.phase==='live') {s.phase='paused'; s.clock=pause(s.clock,n); if(!s.grid)s.shot=pause(s.shot,n);}
    else if(remaining(s.clock,n)>0 && s.phase!=='break') {
      if(s.grid?.tryTeam)reject('Il tempo di gara resta fermo durante il try.');
      s.phase='live'; s.clock=run(s.clock,n);
      if(spec.shot&&s.shot.ms>0) s.shot=run(s.shot,n);
    } else reject('Prepara il periodo successivo o imposta il tempo.');
  } else if (c.type==='edit-clock') {
    stopped(); playable();
    if(elapsedSport(s.sport)){
      if(s.shootout)reject('Cronometro non disponibile ai rigori.');
      const total=duration(s.sport,s.period<=2?s.minutes:spec.extraMinutes);
      const before=remaining(s.clock,n),updated=total-int(c.seconds,0,total/1000)*1000;
      if(s.suspensions)for(const k of ['home','away'])s.suspensions[k]=s.suspensions[k].filter(v=>v<before).map(v=>v+updated-before);
      s.clock=timer(updated);s.phase='paused';
    }else{
      const current=remaining(s.clock,n),updated=int(c.seconds,0,3600)*1000;
      if(s.suspensions)for(const k of ['home','away'])s.suspensions[k]=s.suspensions[k].filter(v=>v<current).map(v=>v+updated-current);
      if(s.penalties)for(const k of ['home','away'])s.penalties[k]=shiftPenalties(s.penalties[k],current,updated);
      s.clock=timer(updated);s.phase=c.seconds===0?'break':'paused';
    }
  } else if(c.type==='shot') {
    playable();if(s.shootout)reject('Possesso non disponibile ai rigori.');
    if(!spec.shot) reject('Cronometro di tiro non disponibile.');
    const seconds=of(c.seconds,s.water?[s.water.short,s.water.full]:[14,24]);
    s.shot=timer(seconds*1000);
    if(s.phase==='live') s.shot=run(s.shot,n);
  } else if(c.type==='next') {
    stopped(); playable();
    if (s.phase!=='break') reject('Chiudi il periodo portando il cronometro a zero.');
    if (s.period>=spec.periods && (c.extra!==true || ((['basket','hockey','gridiron','waterpolo'].includes(s.sport)||(s.period-spec.periods)%2===0) && s.home.score!==s.away.score))) reject('Il supplementare richiede parità e conferma.');
    if(s.period>=20) reject('Numero massimo di periodi raggiunto.');
    if(s.shootout)reject('I rigori sono già in corso.');
    const current=remaining(s.clock,n);
    if(s.water&&s.period>=4)reject('A fine partita in parità usa i rigori.');
    s.period++;
    const next=duration(s.sport,s.period>spec.periods?spec.extraMinutes:s.minutes);
    if(s.suspensions)for(const k of ['home','away'])s.suspensions[k]=s.suspensions[k].filter(v=>v<current).map(v=>v+next-current);
    if(s.penalties)for(const k of ['home','away'])s.penalties[k]=shiftPenalties(s.penalties[k],current,next);
    s.clock=timer(next);s.shot=timer(s.grid?0:s.water?s.water.full*1000:24000);s.phase='ready';
    if(s.grid&&s.period>=3&&s.period%2===1)s.home.timeouts=s.away.timeouts=0;
    if(s.sport==='football')s.added=0;
    s.home.fouls=s.away.fouls=0;
    s.undo=null;
  } else if (c.type==='final') {
    stopped(); playable();
    if(s.shootout)reject('Concludi la serie dei rigori.');
    if(s.grid?.tryTeam)reject('Conferma prima l’esito del try.');
    if(s.rugby?.conversion)reject('Conferma prima l’esito della trasformazione.');
    if(c.confirm!==true) reject('Conferma la fine della partita.');
    s.phase='final';s.undo=null;
  } else if (c.type==='undo') {
    if(!s.undo) reject('Nessuna variazione da annullare.');
    if(s.undo.waterGoal){const g=s.undo.waterGoal;s[g.side].score=g.prev;s.shot=timer(g.shotMs);s.suspensions=g.suspensions;}
    else if(s.undo.shootout){s.shootout=s.undo.shootout;s.phase=s.undo.phase;}
    else if(s.undo.grid){s.grid=s.undo.grid;s[s.undo.side].score=s.undo.prev;}
    else if(s.undo.rugby){s.rugby=s.undo.rugby;s[s.undo.side].score=s.undo.prev;}
    else if(s.undo.penalties)s.penalties=s.undo.penalties;
    else if(s.undo.suspensions){
      s.suspensions=s.undo.suspensions;
      if(s.undo.yellow!==undefined)s[s.undo.side].yellow=s.undo.yellow;
    }
    else{playable();const {side,key,prev}=s.undo;s[side][key]=prev;}
    s.undo=null;
  } else if (['score','fouls','timeouts','yellow','red'].includes(c.type)) {
    playable();if(s.shootout)reject('Usa i comandi dei rigori.');
    if(['yellow','red'].includes(c.type)&&s.sport!=='football'&&!(c.type==='red'&&s.sport==='rugby'))reject('Cartellino non disponibile.');
    const side=of(c.side,['home','away']), key=c.type;
    const value=of(c.value,key==='score'?spec.values:[1]);
    const prev=s[side][key];
    s[side][key]=int(prev+value,0,s.grid&&key==='timeouts'?3:s.water&&key==='timeouts'?2:999);
    s.undo={side,key,prev};
    if(s.water&&key==='score'){
      s.undo={waterGoal:{side,prev,shotMs:remaining(s.shot,n),suspensions:s.suspensions}};
      s.suspensions={home:[],away:[]};
      s.shot=timer(s.water.full*1000);
      if(s.phase==='live'){s.clock=pause(s.clock,n);s.phase='paused';}
    }
    if(key==='timeouts' &&s.phase==='live') {s.phase='paused';s.clock=pause(s.clock,n);if(!s.grid)s.shot=pause(s.shot,n);}
  } else reject('Comando non riconosciuto.');
  s.rev=old.rev+1;return s;
}

return {rules,remaining,fresh,reject,normalize,visual,transition,Invalid};
})();

return (op, state, command, now) => {
  try {
    const api=m.match;
    const game=state ? JSON.parse(state) : api.fresh();
    if(op==='graphics') {
      const g=JSON.parse(command);
      let next=api.transition(game,{type:'theme',theme:g.theme},now);
      for(const field of Object.keys(g.logos))next=api.transition(next,{type:'logo',field,id:g.logos[field]},now);
      next.rev=game.rev+1;
      return JSON.stringify({value:next});
    }
    return JSON.stringify({value:op==='transition' ? api.transition(game,JSON.parse(command),now) : op==='view' ? api.visual(game,now) : game});
  } catch(e) {
    if(e instanceof m.match.Invalid) return JSON.stringify({invalid:e.message});
    throw e;
  }
};
})();
