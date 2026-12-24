// Generated from MIT WhySignage SDK Matchday at af154ab0a7d7cad56b2c0d6d7117812d9e94ed43.
// Do not edit by hand; see bundle.mjs.
(() => {
'use strict';
const m=Object.create(null);
const structuredClone=(value)=>JSON.parse(JSON.stringify(value));
m["baseball"]=(()=>{
const atBat = b => b.half==='top'?'away':'home';
function createBaseball(innings=9){
  return {innings,inning:1,half:'top',balls:0,strikes:0,outs:0,
    bases:[false,false,false],inningsRuns:[{home:null,away:0}],runs:{home:0,away:0},
    hits:{home:0,away:0},errors:{home:0,away:0},phase:'ready',winner:null};
}
function finish(b){
  b.phase='final';b.winner=b.runs.home>b.runs.away?'home':'away';return b;
}
function baseballChange(before, action, assert){
  const b=structuredClone(before), batting=atBat(b), fielding=batting==='home'?'away':'home';
  if(!b.hits)b.hits={home:0,away:0};
  if(!b.errors)b.errors={home:0,away:0};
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
  }else if(action.type==='hit'){
    assert(b.hits[batting]<999,'Valore massimo raggiunto.');
    b.hits[batting]++;b.balls=b.strikes=0;
  }else if(action.type==='error'){
    assert(b.errors[fielding]<999,'Valore massimo raggiunto.');
    b.errors[fielding]++;
  }else if(action.type==='walk'){
    b.balls=b.strikes=0;
    if(!b.bases[0])b.bases[0]=true;
    else if(!b.bases[1])b.bases[1]=true;
    else if(!b.bases[2])b.bases[2]=true;
    else{
      assert(b.runs[batting]<999,'Punteggio massimo raggiunto.');
      b.runs[batting]++;b.inningsRuns[b.inning-1][batting]++;
      if(b.half==='bottom'&&b.inning>=b.innings&&b.runs.home>b.runs.away)return finish(b);
    }
  }else if(action.type==='homerun'){
    const rbi=1+b.bases.filter(Boolean).length;
    assert(b.runs[batting]+rbi<=999,'Punteggio massimo raggiunto.');
    b.runs[batting]+=rbi;b.inningsRuns[b.inning-1][batting]+=rbi;
    b.hits[batting]=Math.min(999,b.hits[batting]+1);
    b.bases.fill(false);b.balls=b.strikes=0;
    if(b.half==='bottom'&&b.inning>=b.innings&&b.runs.home>b.runs.away)return finish(b);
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
function createVolley(bestOf=5,first='home'){
  return {bestOf,first,server:first,points:pair(),sets:pair(),timeouts:pair(),subs:pair(),fouls:pair(),yellow:pair(),red:pair(),history:[],phase:'ready',winner:null};
}
function volleyTarget(v){return v.sets.home+v.sets.away===v.bestOf-1?15:25;}
function volleyChange(v,side,type){
  const next=structuredClone(v),other=side==='home'?'away':'home';
  if(!next.first)next.first='home';
  if(!next.server)next.server=next.first;
  if(!next.subs)next.subs=pair();
  if(!next.fouls)next.fouls=pair();
  if(!next.yellow)next.yellow=pair();
  if(!next.red)next.red=pair();
  if(type==='timeout'){
    next.timeouts[side]++;
    next.phase='break';
    return next;
  }
  next.phase='live';
  next.server=side;
  if(++next.points[side]>=volleyTarget(v)&&next.points[side]-next.points[other]>=2){
    next.history.push({...next.points});
    next.sets[side]++;
    next.points=pair();
    next.timeouts=pair();
    next.subs=pair();
    next.fouls=pair();
    const nextFirst=next.first==='home'?'away':'home';
    next.first=nextFirst;next.server=nextFirst;
    if(next.sets[side]>next.bestOf/2){next.phase='final';next.winner=side;}
    else next.phase='break';
  }
  return next;
}
function volleyView(v){
  let call=null,callSide=null;
  if(v.phase!=='final'){
    for(const s of ['home','away']){
      const next=volleyChange(v,s,'point');
      if(next.winner===s){call='MATCH POINT';callSide=s;break;}
      if(next.sets[s]>v.sets[s]){call='SET POINT';callSide=s;}
    }
  }
  return {first:v.first||'home',server:v.server||v.first||'home',subs:v.subs||pair(),fouls:v.fouls||pair(),yellow:v.yellow||pair(),red:v.red||pair(),...v,target:volleyTarget(v),call,callSide};
}

return {createVolley,volleyTarget,volleyChange,volleyView};
})();
m["racket"]=(()=>{
const racketSport = sport => sport==='tennis'||sport==='padel';
const pair=()=>({home:0,away:0});
function createRacket({bestOf=3,deuce='advantage',deciding='regular',first='home'}={}){
  return {bestOf,deuce,deciding,server:first,tieServer:null,secondServe:false,games:pair(),points:pair(),sets:pair(),warnings:pair(),aces:pair(),doubleFaults:pair(),history:[],deuces:0,phase:'ready',winner:null};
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
  if(!out.server)out.server='home';
  if(!out.warnings)out.warnings=pair();
  if(!out.aces)out.aces=pair();
  if(!out.doubleFaults)out.doubleFaults=pair();
  out.secondServe=false;
  out.phase='live';
  const p=out.points;
  p[side]++;
  if(target){
    const base=r.tieServer||out.server;
    out.tieServer=base;
    if(p[side]>=target&&p[side]-p[other]>=2){
      const matchTie=r.sets.home+r.sets.away===r.bestOf-1&&r.deciding==='match10';
      if(!matchTie)out.games[side]++;
      out.server=rival(base);out.tieServer=null;
      return finishSet(out,side,{...p},matchTie);
    }
    const total=p.home+p.away;
    out.server=total===0?base:(Math.floor((total+1)/2)%2===1?rival(base):base);
    return out;
  }
  if(p.home===p.away&&p.home>=3)out.deuces=Math.min(3,r.deuces+1);
  const decider=(r.deuce==='golden'&&r.deuces>=1)||(r.deuce==='star'&&r.deuces>=3);
  if(p[side]>=4&&(p[side]-p[other]>=2||decider)){
    out.games[side]++;out.deuces=0;out.points=pair();
    out.server=rival(out.server);
    if(out.games[side]>=6&&out.games[side]-out.games[other]>=2)return finishSet(out,side,null,false);
    if(tieTarget(out))out.tieServer=out.server;
  } else if(p.home===p.away&&p.home>3){
    out.points={home:3,away:3}; // A deuce cycle has no effect on future advantage scoring.
  }
  return out;
}
function finishSet(out,side,tie,matchTie){
  out.history.push({games:{...out.games},tie,matchTie});out.sets[side]++;
  out.games=pair();out.points=pair();out.deuces=0;out.secondServe=false;
  if(out.sets[side]>out.bestOf/2){out.winner=side;out.phase='final';}
  else{
    out.phase='break';
    if(tieTarget(out))out.tieServer=out.server;
  }
  return out;
}
function racketView(r) {
  const tie=tieTarget(r), points=pair();
  const server=r.server||'home';
  for(const s of ['home','away']){
    if(tie)points[s]=r.points[s];
    else if(r.points[s]>=3&&r.points[rival(s)]>=3)points[s]=r.points[s]>r.points[rival(s)]?'AD':40;
    else points[s]=[0,15,30,40][Math.min(3,r.points[s])];
  }
  const decider=!tie&&r.points.home===3&&r.points.away===3;
  const call=decider&&r.deuce==='golden'?'PUNTO D’ORO':decider&&r.deuce==='star'&&r.deuces===3?'STAR POINT':null;
  let pointCall=null,pointSide=null;
  if(r.phase!=='final'){
    const rank={ 'MATCH POINT':3, 'SET POINT':2, 'BREAK POINT':1 };
    for(const s of ['home','away']){
      const next=racketPoint(r,s);
      let kind=null;
      if(next.winner===s)kind='MATCH POINT';
      else if(next.sets[s]>r.sets[s])kind='SET POINT';
      else if(!tie&&s!==server&&next.games[s]>r.games[s])kind='BREAK POINT';
      if(kind&&(!pointCall||rank[kind]>rank[pointCall])){pointCall=kind;pointSide=s;}
    }
  }
  return {server,tieServer:r.tieServer||null,secondServe:!!r.secondServe,warnings:r.warnings||pair(),aces:r.aces||pair(),doubleFaults:r.doubleFaults||pair(),...r,points,tie,call,pointCall,pointSide};
}

return {racketSport,createRacket,tieTarget,racketPoint,racketView};
})();
m["rally"]=(()=>{
const pair=()=>({home:0,away:0});
const rival=side=>side==='home'?'away':'home';
const rallySport = sport => sport==='tabletennis'||sport==='badminton';
function createRally(sport,{bestOf=3,target=21,first='home'}={}){
  return {sport,bestOf,target:sport==='tabletennis'?11:target,first,server:first,
    points:pair(),games:pair(),timeouts:pair(),fouls:pair(),yellow:pair(),red:pair(),history:[],phase:'ready',winner:null};
}
function rallyPoint(r,side) {
  const next=structuredClone(r),other=rival(side);
  if(!next.timeouts)next.timeouts=pair();
  if(!next.fouls)next.fouls=pair();
  if(!next.yellow)next.yellow=pair();
  if(!next.red)next.red=pair();
  next.phase='live';
  const p=++next.points[side],o=next.points[other];
  const cap=next.sport==='badminton'?(next.target===21?30:21):Infinity;
  if((p>=next.target&&p-o>=2)||p>=cap){
    next.history.push({...next.points});next.games[side]++;
    next.phase='break';next.points=pair();
    if(next.sport==='badminton')next.timeouts=pair();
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
function rallyView(r){
  let call=null,callSide=null;
  if(r.phase!=='final'){
    for(const s of ['home','away']){
      const next=rallyPoint(r,s);
      if(next.winner===s){call='MATCH POINT';callSide=s;break;}
      if(next.games[s]>r.games[s]){call='GAME POINT';callSide=s;}
    }
  }
  return {timeouts:r.timeouts||pair(),fouls:r.fouls||pair(),yellow:r.yellow||pair(),red:r.red||pair(),...r,call,callSide};
}

return {rallySport,createRally,rallyPoint,rallyView};
})();
m["gridiron"]=(()=>{
const gridPoints=Object.freeze({touchdown:6,fieldGoal:3,safety:2,extra:1,two:2,defensiveTwo:2});
const emptyDrive=()=>({team:null,down:null,distance:null});
const gridState=()=>({drive:emptyDrive(),tryTeam:null,flag:false});

return {gridPoints,emptyDrive,gridState};
})();
m["match"]=(()=>{
const {rallySport,createRally,rallyPoint,rallyView}=m["rally"];
const {gridPoints,emptyDrive,gridState}=m["gridiron"];
const {atBat,baseballChange,createBaseball}=m["baseball"];
const {elapsedSport,rugbyPoints,expiryMap,shiftPenalties}=m["field-sports"];
const {shootout,shoot}=m["football"];
const {createVolley,volleyTarget,volleyChange,volleyView}=m["volleyball"];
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
const FLASH_MS = 8000;
const rival = s => s==='home'?'away':'home';
const ALERTS = Object.freeze({
  basket: { irs: 'INSTANT REPLAY' },
  futsal: { vs: 'REVISIONE VIDEO' },
  football: { var: 'CONTROLLO VAR' },
  handball: { vr: 'VIDEO REPLAY' },
  rugby: { tmo: 'REVISIONE TMO' },
  hockey: { review: 'REVISIONE VIDEO' },
  gridiron: { review: 'REVISIONE UFFICIALE' },
  waterpolo: { var: 'CONTROLLO VAR' },
  volleyball: { check: 'VIDEO CHECK' },
  tennis: { review: 'VIDEO REVIEW', medical: 'MEDICAL TIMEOUT' },
  padel: { review: 'VIDEO REVIEW', medical: 'MEDICAL TIMEOUT' },
  tabletennis: { check: 'VIDEO CHECK' },
  badminton: { check: 'VIDEO CHECK' },
  baseball: { review: 'REVISIONE ARBITRALE' }
});
const EVENTS = Object.freeze({
  futsal: { freekick10: ['TIRO LIBERO 10M','foul',true], penalty: ['CALCIO DI RIGORE','foul',true] },
  football: { penalty: ['CALCIO DI RIGORE','foul',true], offside: ['FUORIGIOCO','event',true] },
  handball: { 'seven-meters': ['TIRO DAI 7 METRI','foul',true] },
  rugby: { scrum: ['MISCHIA ORDINATA','event',true], lineout: ['TOUCHE','event',true] },
  hockey: { icing: ['LIBERAZIONE VIETATA','event',true], offside: ['FUORIGIOCO','event',true], faceoff: ['INGAGGIO','event',false] },
  gridiron: { turnover: ['TURNOVER','event',true] },
  waterpolo: { penalty5m: ['RIGORE 5 METRI','foul',true] }
});
const RUGBY_FLASH = Object.freeze({
  try: 'META! +5', conversion: 'TRASFORMAZIONE +2', penaltyTry: 'META TECNICA! +7',
  penaltyGoal: 'CALCIO PIAZZATO +3', drop: 'DROP GOAL +3'
});
const GRID_FLASH = Object.freeze({
  touchdown: 'TOUCHDOWN! +6', fieldGoal: 'FIELD GOAL +3', safety: 'SAFETY +2',
  extra: 'EXTRA POINT +1', two: 'CONVERSIONE DA 2!', defensiveTwo: 'RITORNO DIFESA +2!'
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
const signal = (s, n, txt, sideName=null, tone='event', ms=FLASH_MS) => {
  s.flash = { text: txt, side: sideName, tone, until: n + ms };
};
const snapTimed = (s, extra={}) => ({
  snap: structuredClone({
    home: s.home, away: s.away, shootout: s.shootout, rugby: s.rugby,
    penalties: s.penalties, suspensions: s.suspensions, grid: s.grid,
    possession: s.possession, passive: s.passive, flyKeeper: s.flyKeeper,
    emptyNet: s.emptyNet, flash: s.flash, alert: s.alert
  }),
  ...extra
});
function fresh(sport='basket', minutes=rules[sport]?.minutes||0, format) {
  if(racketSport(sport))return {version:1,sport,racket:createRacket(format),theme:{...theme},flash:null,alert:null,undo:null,rev:0};
  if(sport==='volleyball')return {version:1,sport,volley:createVolley(format?.bestOf,format?.first),theme:{...theme},flash:null,alert:null,undo:null,rev:0};
  if(rallySport(sport))return {version:1,sport,rally:createRally(sport,format),theme:{...theme},flash:null,alert:null,undo:null,rev:0};
  if(sport==='baseball')return {version:1,sport,baseball:createBaseball(format?.innings),theme:{...theme},flash:null,alert:null,undo:null,rev:0};
  const s={version:1,sport,minutes,phase:'ready',period:1,clock:timer(duration(sport,minutes)),
    shot:timer(24000),home:side(),away:side(),theme:{...theme},flash:null,alert:null,undo:null,rev:0};
  if(sport==='basket'){s.possession=null;s.home.subs=0;s.away.subs=0;}
  if(sport==='futsal'){
    Object.assign(s,{shootout:null,suspensions:{home:[],away:[]},flyKeeper:{home:false,away:false},
      home:{...s.home,yellow:0,red:0,subs:0},away:{...s.away,yellow:0,red:0,subs:0}});
  }
  if(sport==='football')Object.assign(s,{added:0,shootout:null,home:{...s.home,yellow:0,red:0,corners:0,subs:0},away:{...s.away,yellow:0,red:0,corners:0,subs:0}});
  if(sport==='handball'){
    Object.assign(s,{shootout:null,suspensions:{home:[],away:[]},passive:null,
      home:{...s.home,yellow:0,red:0,blue:0},away:{...s.away,yellow:0,red:0,blue:0}});
  }
  if(sport==='rugby'){
    s.suspensions={home:[],away:[]};
    s.rugby={conversion:null,tries:{home:0,away:0}};
    Object.assign(s.home,{yellow:0,red:0});Object.assign(s.away,{yellow:0,red:0});
  }
  if(sport==='hockey'){
    Object.assign(s,{shootout:null,penalties:{home:[],away:[]},emptyNet:{home:false,away:false},
      home:{...s.home,shots:0},away:{...s.away,shots:0}});
  }
  if(sport==='gridiron'){s.grid=gridState();s.shot=timer(0);s.home.penaltyYards=0;s.away.penaltyYards=0;}
  if(sport==='waterpolo'){
    s.suspensions={home:[],away:[]};s.shootout=null;
    s.home.red=0;s.away.red=0;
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
function hydrate(s) {
  let out = s;
  const mut = () => { if (out === s) out = structuredClone(s); return out; };
  if (out.flash === undefined) mut().flash = null;
  if (out.alert === undefined) mut().alert = null;
  if (out.baseball) {
    if (!out.baseball.hits) mut().baseball.hits = { home: 0, away: 0 };
    if (!out.baseball.errors) mut().baseball.errors = { home: 0, away: 0 };
  } else if (out.volley) {
    if (!out.volley.first) mut().volley.first = 'home';
    if (!out.volley.server) mut().volley.server = out.volley.first;
    if (!out.volley.subs) mut().volley.subs = { home: 0, away: 0 };
    if (!out.volley.fouls) mut().volley.fouls = { home: 0, away: 0 };
    if (!out.volley.yellow) mut().volley.yellow = { home: 0, away: 0 };
    if (!out.volley.red) mut().volley.red = { home: 0, away: 0 };
  } else if (out.racket) {
    if (!out.racket.server) mut().racket.server = 'home';
    if (out.racket.tieServer === undefined) mut().racket.tieServer = null;
    if (out.racket.secondServe === undefined) mut().racket.secondServe = false;
    if (!out.racket.warnings) mut().racket.warnings = { home: 0, away: 0 };
    if (!out.racket.aces) mut().racket.aces = { home: 0, away: 0 };
    if (!out.racket.doubleFaults) mut().racket.doubleFaults = { home: 0, away: 0 };
  } else if (out.rally) {
    if (!out.rally.timeouts) mut().rally.timeouts = { home: 0, away: 0 };
    if (!out.rally.fouls) mut().rally.fouls = { home: 0, away: 0 };
    if (!out.rally.yellow) mut().rally.yellow = { home: 0, away: 0 };
    if (!out.rally.red) mut().rally.red = { home: 0, away: 0 };
  } else {
    if (out.sport === 'basket') {
      if (out.possession === undefined) mut().possession = null;
      for (const k of ['home','away']) if (out[k].subs === undefined) mut()[k].subs = 0;
    } else if (out.sport === 'futsal') {
      if (!out.suspensions) mut().suspensions = { home: [], away: [] };
      if (!out.flyKeeper) mut().flyKeeper = { home: false, away: false };
      if (out.shootout === undefined) mut().shootout = null;
      for (const k of ['home','away']) {
        if (out[k].yellow === undefined) mut()[k].yellow = 0;
        if (out[k].red === undefined) mut()[k].red = 0;
        if (out[k].subs === undefined) mut()[k].subs = 0;
      }
    } else if (out.sport === 'football') {
      for (const k of ['home','away']) {
        if (out[k].corners === undefined) mut()[k].corners = 0;
        if (out[k].subs === undefined) mut()[k].subs = 0;
      }
    } else if (out.sport === 'handball') {
      if (out.passive === undefined) mut().passive = null;
      if (out.shootout === undefined) mut().shootout = null;
      for (const k of ['home','away']) {
        if (out[k].yellow === undefined) mut()[k].yellow = 0;
        if (out[k].red === undefined) mut()[k].red = 0;
        if (out[k].blue === undefined) mut()[k].blue = 0;
      }
    } else if (out.sport === 'hockey') {
      if (!out.emptyNet) mut().emptyNet = { home: false, away: false };
      if (out.shootout === undefined) mut().shootout = null;
      for (const k of ['home','away']) if (out[k].shots === undefined) mut()[k].shots = 0;
    } else if (out.sport === 'gridiron') {
      if (out.grid && out.grid.flag === undefined) mut().grid.flag = false;
      for (const k of ['home','away']) if (out[k].penaltyYards === undefined) mut()[k].penaltyYards = 0;
    } else if (out.sport === 'waterpolo') {
      if (out.shootout === undefined) mut().shootout = null;
      for (const k of ['home','away']) if (out[k].red === undefined) mut()[k].red = 0;
    }
  }
  return out;
}
function normalize(s,n) {
  s = hydrate(s);
  if(!s.racket && !s.volley && !s.baseball && !s.rally && s.phase==='live' && !remaining(s.clock,n)) {
    const next=structuredClone(s);
    next.phase='break'; next.clock=timer(0);next.shot=pause(next.shot,next.grid?s.clock.end:n);
    return next;
  }
  return s;
}
function visual(s,n) {
  s=normalize(s,n);
  const {undo,clock,shot,flash:rawFlash,...visible}=s;
  const flash=rawFlash&&rawFlash.until>n?{text:rawFlash.text,side:rawFlash.side,tone:rawFlash.tone,ms:rawFlash.until-n}:null;
  const alert=s.alert||null;
  if(s.racket)return {...visible,racket:racketView(s.racket),phase:s.racket.phase,flash,alert,canUndo:!!undo};
  if(s.rally)return {...visible,rally:rallyView(s.rally),phase:s.rally.phase,flash,alert,canUndo:!!undo};
  if(s.volley)return {...visible,volley:volleyView(s.volley),phase:s.volley.phase,flash,alert,canUndo:!!undo};
  if(s.baseball)return {...visible,baseball:{...s.baseball,batting:atBat(s.baseball)},phase:s.baseball.phase,flash,alert,canUndo:!!undo};
  const remainingMs=remaining(clock,n);
  const timedElapsed=elapsedSport(s.sport)?{elapsedMs:duration(s.sport,s.period<=2?s.minutes:rules[s.sport].extraMinutes)-remainingMs}:null;
  const penalties=s.penalties?{penalties:{home:expiryMap(s.penalties.home,remainingMs),away:expiryMap(s.penalties.away,remainingMs)}}:null;
  const suspensions=s.suspensions?{suspensions:Object.fromEntries(Object.entries(s.suspensions).map(([k,arr])=>[k,arr.map(threshold=>remainingMs-threshold).filter(ms=>ms>0).sort((a,b)=>a-b)]))}:null;
  const bonus=(s.sport==='basket'||s.sport==='futsal')?{bonus:{home:s.home.fouls>=5,away:s.away.fouls>=5}}:null;
  const rugbyOver=s.sport==='rugby'?{overtimePlay:s.phase==='live'&&timedElapsed.elapsedMs>=(s.period<=2?s.minutes:rules.rugby.extraMinutes)*60000}:null;
  const skaters=s.sport==='hockey'?{skaters:{
    home:Math.max(3,5-penalties.penalties.home.filter(p=>p.manDown!==false).length),
    away:Math.max(3,5-penalties.penalties.away.filter(p=>p.manDown!==false).length)
  }}:null;
  return {...visible,...timedElapsed,...(s.sport==='football'?{footballMs:timedElapsed.elapsedMs}:null),...penalties,...suspensions,...bonus,...rugbyOver,...skaters,flash,alert,canUndo:!!undo,clockMs:remainingMs,shotMs:remaining(shot,n),
    running:clock.end!==null,shotRunning:shot.end!==null&&remaining(shot,n)>0};
}
function transition(old,c,n) {
  const s=structuredClone(normalize(old,n));
  const spec=rules[s.sport];
  if (!c || typeof c !=='object' || Array.isArray(c)) reject('Comando non valido.');
  const phase=s.racket?.phase||s.volley?.phase||s.baseball?.phase||s.rally?.phase||s.phase;
  const stopped = () => { if (phase==='live') reject('Metti prima in pausa il cronometro.'); };
  const playable = () => { if (phase==='final') reject('La partita è terminata.'); };
  const saveSubUndo = key => { s.undo={sub:structuredClone(s[key]),flash:s.flash,alert:s.alert}; };
  const subKey = s.rally?'rally':s.baseball?'baseball':s.racket?'racket':s.volley?'volley':null;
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
      const first=c.first===undefined?'home':of(c.first,['home','away']);
      return {...fresh(sport,0,{bestOf,deuce,deciding,first}),theme:s.theme,rev:old.rev+1};
    }
    if(sport==='volleyball'){
      const first=c.first===undefined?'home':of(c.first,['home','away']);
      return {...fresh(sport,0,{bestOf:of(c.bestOf,[3,5]),first}),theme:s.theme,rev:old.rev+1};
    }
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
  } else if (c.type==='alert') {
    playable();
    const map=ALERTS[s.sport];
    if(!map||typeof c.code!=='string'||!Object.prototype.hasOwnProperty.call(map,c.code))reject('Avviso non disponibile per questo sport.');
    const sideName=c.side?of(c.side,['home','away']):null;
    if(subKey)saveSubUndo(subKey);else s.undo=snapTimed(s);
    if(s.alert&&s.alert.code===c.code)s.alert=null;
    else {s.alert={code:c.code,text:map[c.code],side:sideName};signal(s,n,map[c.code],sideName,'event');}
  } else if (c.type==='clear-alert') {
    playable();
    if(!s.alert&&!s.grid?.flag)reject('Nessun avviso attivo.');
    if(subKey)saveSubUndo(subKey);else s.undo=snapTimed(s);
    s.alert=null;
    if(s.grid)s.grid.flag=false;
  } else if(s.rally){
    if(c.type==='undo'){
      if(!s.undo)reject('Nessuna variazione da annullare.');
      if(s.undo.sub){s.rally=s.undo.sub;s.flash=s.undo.flash??null;s.alert=s.undo.alert??null;}
      else s.rally=s.undo;
      s.undo=null;
    }else if(c.type==='point'){
      playable();const sideName=of(c.side,['home','away']);
      saveSubUndo('rally');s.rally=rallyPoint(s.rally,sideName);s.alert=null;
      if(s.rally.winner)signal(s,n,'MATCH VINTO!',sideName,'score');
      else if(s.rally.phase==='break')signal(s,n,'GAME VINTO!',sideName,'score');
    }else if(c.type==='timeouts'){
      playable();const sideName=of(c.side,['home','away']);
      const limit=s.sport==='tabletennis'?1:2;
      if(s.rally.timeouts[sideName]>=limit)reject(limit===1?'Timeout già usato in questa partita.':'Timeout esauriti per questo game.');
      saveSubUndo('rally');s.rally.timeouts[sideName]++;s.rally.phase='break';
      signal(s,n,'TIMEOUT',sideName,'event');
    }else if(c.type==='foul'||c.type==='yellow'||c.type==='red'){
      playable();const sideName=of(c.side,['home','away']);
      const key=c.type==='foul'?'fouls':c.type;
      saveSubUndo('rally');s.rally[key][sideName]=int(s.rally[key][sideName]+1,0,99);
      signal(s,n,c.type==='yellow'?'AMMONIZIONE · GIALLO':c.type==='red'?'CARTELLINO ROSSO':'FALLO',sideName,'foul');
    }else if(c.type==='let'){
      playable();saveSubUndo('rally');signal(s,n,'LET · RIPETI PUNTO',null,'event');
    }else if(c.type==='server'){
      playable();const sideName=of(c.side,['home','away']);
      saveSubUndo('rally');s.rally.server=sideName;signal(s,n,'SERVIZIO',sideName,'event');
    }else if(c.type==='toggle'){
      playable();s.rally.phase=phase==='live'?'break':'live';
    }else reject('Comando non disponibile per questo sport.');
  } else if(s.baseball){
    if(c.type==='undo'){
      if(!s.undo)reject('Nessuna variazione da annullare.');
      if(s.undo.sub){s.baseball=s.undo.sub;s.flash=s.undo.flash??null;s.alert=s.undo.alert??null;}
      else s.baseball=s.undo;
      s.undo=null;
    }else{
      playable();
      of(c.type,['ball','strike','foul','batter','base','run','out','toggle','hit','error','walk','homerun']);
      const prev=s.baseball, batting=atBat(prev), fielding=rival(batting);
      saveSubUndo('baseball');
      s.baseball=baseballChange(s.baseball,c,(ok,msg)=>{if(!ok)reject(msg);});
      if(c.type==='foul')signal(s,n,'FOUL BALL',batting,'foul');
      else if(c.type==='hit')signal(s,n,'VALIDA (HIT)',batting,'score');
      else if(c.type==='error')signal(s,n,'ERRORE DIFENSIVO',fielding,'foul');
      else if(c.type==='walk')signal(s,n,'BASE SU BALL',batting,'event');
      else if(c.type==='homerun'){
        const rbi=1+prev.bases.filter(Boolean).length;
        signal(s,n,rbi===4?'GRANDE SLAM! +4':'FUORICAMPO! +'+rbi,batting,'score');
      }else if(c.type==='run')signal(s,n,'PUNTO!',batting,'score');
      else if(c.type==='out'&&prev.outs===2)signal(s,n,'CAMBIO CAMPO · 3 OUT',null,'event');
      if(['run','homerun','out','walk','hit'].includes(c.type))s.alert=null;
    }
  } else if(s.racket){
    if(c.type==='point'||c.type==='ace'){
      playable();
      const sideName=of(c.side,['home','away']);
      saveSubUndo('racket');
      const prevSets=s.racket.sets[sideName];
      s.racket=racketPoint(s.racket,sideName);s.alert=null;
      if(c.type==='ace'){s.racket.aces[sideName]=int((s.racket.aces[sideName]||0)+1,0,999);signal(s,n,'ACE!',sideName,'score');}
      else if(s.racket.winner===sideName)signal(s,n,'MATCH VINTO!',sideName,'score');
      else if(s.racket.sets[sideName]>prevSets)signal(s,n,'SET VINTO!',sideName,'score');
    }else if(c.type==='service-fault'){
      playable();
      const srv=s.racket.server||'home';
      saveSubUndo('racket');
      if(!s.racket.secondServe){
        s.racket.secondServe=true;s.racket.phase='live';
        signal(s,n,'FALLO DI SERVIZIO · 2ª PALLA',srv,'foul');
      }else{
        s.racket.doubleFaults[srv]=int((s.racket.doubleFaults[srv]||0)+1,0,999);
        s.racket=racketPoint(s.racket,rival(srv));s.alert=null;
        signal(s,n,'DOPPIO FALLO!',srv,'foul');
      }
    }else if(c.type==='double-fault'){
      playable();
      const sideName=c.side?of(c.side,['home','away']):(s.racket.server||'home');
      saveSubUndo('racket');
      s.racket.doubleFaults[sideName]=int((s.racket.doubleFaults[sideName]||0)+1,0,999);
      s.racket=racketPoint(s.racket,rival(sideName));s.alert=null;
      signal(s,n,'DOPPIO FALLO!',sideName,'foul');
    }else if(c.type==='warning'){
      playable();
      const sideName=of(c.side,['home','away']);
      saveSubUndo('racket');
      s.racket.warnings[sideName]=int((s.racket.warnings[sideName]||0)+1,0,99);
      signal(s,n,'WARNING · VIOLAZIONE CODICE',sideName,'foul');
    }else if(c.type==='server'){
      playable();
      const sideName=of(c.side,['home','away']);
      saveSubUndo('racket');
      s.racket.server=sideName;s.racket.secondServe=false;
      if(s.racket.points.home===0&&s.racket.points.away===0&&s.racket.tieServer)s.racket.tieServer=sideName;
      signal(s,n,'SERVIZIO',sideName,'event');
    }else if(c.type==='undo'){
      if(!s.undo)reject('Nessun punto da annullare.');
      if(s.undo.sub){s.racket=s.undo.sub;s.flash=s.undo.flash??null;s.alert=s.undo.alert??null;}
      else s.racket=s.undo;
      s.undo=null;
    }else if(c.type==='toggle'){
      playable();
      s.racket.phase=phase==='live'?'break':'live';
    }else reject('Comando non disponibile per questo sport.');
  } else if(s.volley){
    if(c.type==='point'||c.type==='timeouts'||c.type==='ace'||c.type==='block'){
      playable();
      const sideName=of(c.side,['home','away']);
      if(c.type==='timeouts'&&s.volley.timeouts[sideName]>=2)reject('Timeout esauriti per questo set.');
      saveSubUndo('volley');
      const prevSets=s.volley.sets[sideName];
      s.volley=volleyChange(s.volley,sideName,c.type==='timeouts'?'timeout':'point');
      if(c.type==='timeouts')signal(s,n,'TIMEOUT',sideName,'event');
      else{
        s.alert=null;
        if(c.type==='ace')signal(s,n,'ACE!',sideName,'score');
        else if(c.type==='block')signal(s,n,'MURO PUNTO!',sideName,'score');
        else if(s.volley.winner===sideName)signal(s,n,'MATCH VINTO!',sideName,'score');
        else if(s.volley.sets[sideName]>prevSets)signal(s,n,'SET VINTO!',sideName,'score');
      }
    }else if(c.type==='sub'){
      playable();const sideName=of(c.side,['home','away']);
      if(s.volley.subs[sideName]>=6)reject('Sostituzioni esaurite per questo set.');
      saveSubUndo('volley');s.volley.subs[sideName]++;
      signal(s,n,'SOSTITUZIONE',sideName,'event');
    }else if(c.type==='foul'||c.type==='yellow'||c.type==='red'){
      playable();const sideName=of(c.side,['home','away']);
      const key=c.type==='foul'?'fouls':c.type;
      saveSubUndo('volley');s.volley[key][sideName]=int(s.volley[key][sideName]+1,0,99);
      signal(s,n,c.type==='yellow'?'AMMONIZIONE · GIALLO':c.type==='red'?'PENALITÀ · CARTELLINO ROSSO':'FALLO DI GIOCO',sideName,'foul');
    }else if(c.type==='server'){
      playable();const sideName=of(c.side,['home','away']);
      saveSubUndo('volley');s.volley.server=sideName;signal(s,n,'SERVIZIO',sideName,'event');
    }else if(c.type==='undo'){
      if(!s.undo)reject('Nessuna variazione da annullare.');
      if(s.undo.sub){s.volley=s.undo.sub;s.flash=s.undo.flash??null;s.alert=s.undo.alert??null;}
      else s.volley=s.undo;
      s.undo=null;
    }else if(c.type==='toggle'){
      playable();s.volley.phase=phase==='live'?'break':'live';
    }else reject('Comando non disponibile per questo sport.');
  } else if(c.type==='added'){
    playable();if(s.sport!=='football'||s.shootout)reject('Recupero non disponibile.');
    s.added=int(c.minutes,0,30);
    if(s.added>0)signal(s,n,'RECUPERO +'+s.added+'′',null,'event');
  } else if(c.type==='period-end'){
    playable();if(!elapsedSport(s.sport)||s.shootout||!['live','paused'].includes(phase))reject('Il tempo non è in corso.');
    s.clock=pause(s.clock,n);s.phase='break';s.alert=null;s.undo=null;
  } else if(c.type==='shootout'){
    const allowed=s.water?[4]:s.sport==='hockey'?[3,4]:['football','futsal','handball'].includes(s.sport)?[2,4]:[];
    if(!allowed.length||phase!=='break'||!allowed.includes(s.period)||s.shootout||s.home.score!==s.away.score)reject('I rigori richiedono una partita in parità a fine tempo.');
    s.shootout=shootout(of(c.side,['home','away']));s.phase='shootout';s.alert=null;s.undo=null;
    signal(s,n,s.sport==='handball'?'TIRI DAI 7 METRI':s.sport==='hockey'?'SHOOTOUT':'TIRI DI RIGORE',null,'event');
  } else if(c.type==='kick'){
    if(!s.shootout||s.shootout.winner||s.shootout.next!==c.side||typeof c.scored!=='boolean')reject('Tiro non valido o fuori turno.');
    s.undo=snapTimed(s,{shootoutPhase:s.phase});
    s.shootout=shoot(s.shootout,c.side,c.scored);
    signal(s,n,c.scored?'RIGORE SEGNATO!':'RIGORE SBAGLIATO',c.side,c.scored?'score':'foul');
    if(s.shootout.winner)s.phase='final';
  } else if(c.type==='event'){
    playable();if(s.shootout)reject('Usa i comandi dei rigori.');
    const ev=EVENTS[s.sport]?.[c.kind];
    if(!ev)reject('Evento non disponibile per questo sport.');
    const sideName=ev[2]?of(c.side,['home','away']):(c.side?of(c.side,['home','away']):null);
    s.undo=snapTimed(s);
    signal(s,n,ev[0],sideName,ev[1]);
  } else if(c.type==='possession'){
    playable();if(s.sport!=='basket')reject('Possesso alternato disponibile solo nel basket.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s.possession=s.possession===sideName?null:sideName;
    if(s.possession)signal(s,n,'POSSESSO ALTERNATO',sideName,'event');
  } else if(c.type==='foul-special'){
    playable();if(s.sport!=='basket')reject('Comando disponibile solo nel basket.');
    const sideName=of(c.side,['home','away']),kind=of(c.kind,['technical','unsportsmanlike']);
    s.undo=snapTimed(s);
    s[sideName].fouls=int(s[sideName].fouls+1,0,999);
    signal(s,n,kind==='technical'?'FALLO TECNICO':'FALLO ANTISPORTIVO',sideName,'foul');
  } else if(c.type==='sub'){
    playable();if(!['basket','futsal','football'].includes(s.sport)||s.shootout)reject('Sostituzione non disponibile.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s[sideName].subs=int((s[sideName].subs||0)+1,0,99);
    signal(s,n,'SOSTITUZIONE',sideName,'event');
  } else if(c.type==='corners'){
    playable();if(s.sport!=='football'||s.shootout)reject('Calcio d’angolo disponibile solo nel calcio.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s[sideName].corners=int((s[sideName].corners||0)+1,0,999);
    signal(s,n,'CALCIO D’ANGOLO',sideName,'event');
  } else if(c.type==='fly-keeper'){
    playable();if(s.sport!=='futsal'||s.shootout)reject('Comando disponibile solo nel futsal.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s.flyKeeper[sideName]=!s.flyKeeper[sideName];
    if(s.flyKeeper[sideName])signal(s,n,'PORTIERE DI MOVIMENTO',sideName,'event');
  } else if(c.type==='passive'){
    playable();if(s.sport!=='handball'||s.shootout)reject('Comando disponibile solo nella pallamano.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s.passive=s.passive===sideName?null:sideName;
    if(s.passive)signal(s,n,'PREAVVISO GIOCO PASSIVO',sideName,'foul');
  } else if(c.type==='shots'){
    playable();if(s.sport!=='hockey'||s.shootout)reject('Tiri in porta disponibili solo nell’hockey.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s[sideName].shots=int((s[sideName].shots||0)+1,0,999);
  } else if(c.type==='empty-net'){
    playable();if(s.sport!=='hockey'||s.shootout)reject('Comando disponibile solo nell’hockey.');
    const sideName=of(c.side,['home','away']);
    s.undo=snapTimed(s);
    s.emptyNet[sideName]=!s.emptyNet[sideName];
    if(s.emptyNet[sideName])signal(s,n,'PORTA VUOTA',sideName,'event');
  } else if(c.type==='rugby-score'||c.type==='rugby-no-conversion'){
    playable();if(!s.rugby)reject('Comando disponibile solo nel rugby.');
    const sideName=of(c.side,['home','away']);
    const kind=c.type==='rugby-score'?of(c.kind,Object.keys(rugbyPoints)):null;
    if((kind==='conversion'||kind===null)&&s.rugby.conversion!==sideName)reject('Non c’è una trasformazione in attesa per questa squadra.');
    if(kind!==null&&kind!=='conversion'&&s.rugby.conversion)reject('Conferma prima l’esito della trasformazione.');
    s.undo=snapTimed(s);
    if(kind)s[sideName].score=int(s[sideName].score+rugbyPoints[kind],0,999);
    if(kind==='try'||kind==='penaltyTry')s.rugby.tries[sideName]++;
    s.rugby.conversion=kind==='try'?sideName:null;
    s.alert=null;
    signal(s,n,kind?RUGBY_FLASH[kind]:'TRASFORMAZIONE NON RIUSCITA',sideName,kind?'score':'event');
  } else if(c.type==='ice-penalty'||c.type==='ice-release'){
    playable();if(!s.penalties)reject('Comando disponibile solo nell’hockey.');
    const sideName=of(c.side,['home','away']),current=remaining(s.clock,n);
    const active=s.penalties[sideName].filter(p=>p.threshold<current);
    s.undo=snapTimed(s);
    if(c.type==='ice-release'){
      const index=active.findIndex(p=>p.minutes===2);
      if(index<0)reject('Nessuna penalità minore da chiudere.');
      active.splice(index,1);
      signal(s,n,'RIENTRO DA PENALITÀ',sideName,'event');
    }else{
      if(active.length>=8)reject('Troppe penalità da visualizzare.');
      const minutes=of(c.minutes,[2,5,10]);
      active.push({minutes,threshold:current-minutes*60000,manDown:minutes!==10});
      signal(s,n,minutes===10?'CATTIVA CONDOTTA 10′':'PENALITÀ '+minutes+'′',sideName,'foul');
    }
    s.penalties={...s.penalties,[sideName]:active};
  } else if(c.type==='grid-score'||c.type==='grid-no-try'){
    playable();if(!s.grid)reject('Comando disponibile solo nel football americano.');
    const sideName=of(c.side,['home','away']);
    const kind=c.type==='grid-score'?of(c.kind,Object.keys(gridPoints)):null;
    const conversion=['extra','two','defensiveTwo',null].includes(kind);
    if(conversion){
      if(!s.grid.tryTeam||(kind==='defensiveTwo'?s.grid.tryTeam===sideName:s.grid.tryTeam!==sideName))reject('Try non valido per questa squadra.');
    }else if(s.grid.tryTeam)reject('Conferma prima l’esito del try.');
    s.undo=snapTimed(s);
    if(kind)s[sideName].score=int(s[sideName].score+gridPoints[kind],0,999);
    s.grid={drive:emptyDrive(),tryTeam:kind==='touchdown'?sideName:null,flag:false};
    s.alert=null;
    if(s.phase==='live'){s.clock=pause(s.clock,n);s.phase='paused';}
    s.shot=timer(0);
    signal(s,n,kind?GRID_FLASH[kind]:'TRY NON RIUSCITO',sideName,kind?'score':'event');
  } else if(c.type==='grid-drive'){
    playable();if(!s.grid||s.grid.tryTeam)reject('Down non disponibile durante il try.');
    const team=of(c.side,['home','away']),down=int(c.down,1,4);
    const distance=c.distance==='goal'?'goal':int(c.distance,1,99);
    s.undo=snapTimed(s);
    s.grid.drive={team,down,distance};
  } else if(c.type==='grid-flag'){
    playable();if(!s.grid)reject('Flag disponibile solo nel football americano.');
    s.undo=snapTimed(s);
    s.grid.flag=!s.grid.flag;
    if(s.grid.flag)signal(s,n,'FLAG · PENALITÀ IN CAMPO',null,'foul');
  } else if(c.type==='grid-penalty'){
    playable();if(!s.grid)reject('Penalità disponibile solo nel football americano.');
    const sideName=of(c.side,['home','away']),yards=int(c.yards??5,0,99);
    s.undo=snapTimed(s);
    s[sideName].fouls=int(s[sideName].fouls+1,0,999);
    s[sideName].penaltyYards=int((s[sideName].penaltyYards||0)+yards,0,9999);
    s.grid.flag=false;
    signal(s,n,'PENALITÀ'+(yards?' · -'+yards+' YD':''),sideName,'foul');
  } else if(c.type==='two-minute'){
    playable();if(!s.grid)reject('Two-Minute Warning disponibile solo nel football americano.');
    s.undo=snapTimed(s);
    if(s.phase==='live'){s.clock=pause(s.clock,n);s.phase='paused';}
    signal(s,n,'TWO-MINUTE WARNING',null,'event');
  } else if(c.type==='grid-play'){
    playable();if(!s.grid)reject('Play clock non disponibile.');
    const seconds=of(c.seconds,[0,25,40]);s.shot=seconds?run(timer(seconds*1000),n):timer(0);
  } else if(c.type==='water-restart'){
    playable();if(!s.water||s.shootout)reject('Possesso non disponibile.');
    const keep=Math.max(remaining(s.shot,n),s.water.short*1000);
    s.shot=s.phase==='live'?run(timer(keep),n):timer(keep);
  } else if(c.type==='water-release'||c.type==='suspension-release'){
    playable();if(!s.water&&s.sport!=='futsal')reject('Comando non disponibile per questo sport.');
    const sideName=of(c.side,['home','away']),current=remaining(s.clock,n),active=s.suspensions[sideName].filter(v=>v<current);
    if(!active.length)reject('Nessuna espulsione attiva.');
    s.undo=snapTimed(s);s.suspensions={...s.suspensions,[sideName]:active.slice(1)};
    signal(s,n,'RIENTRO IN CAMPO',sideName,'event');
  } else if(c.type==='suspension'||c.type==='rugby-yellow'){
    playable();
    if((c.type==='rugby-yellow'&&s.sport!=='rugby')||(c.type==='suspension'&&!['handball','waterpolo'].includes(s.sport)))reject('Sospensione non disponibile.');
    const sideName=of(c.side,['home','away']),nowLeft=remaining(s.clock,n);
    const durationMs=c.type==='rugby-yellow'?600000:s.water?s.water.exclusion*1000:120000;
    s.undo=snapTimed(s);
    const active=s.suspensions[sideName].filter(v=>v<nowLeft);
    if(active.length>=8)reject('Troppe sospensioni da visualizzare.');
    s.suspensions={...s.suspensions,[sideName]:[...active,nowLeft-durationMs]};
    if(c.type==='rugby-yellow'){
      s[sideName].yellow++;
      signal(s,n,'SIN BIN 10′ · GIALLO',sideName,'foul');
    }else if(s.water){
      s[sideName].fouls=int(s[sideName].fouls+1,0,999);
      signal(s,n,'ESPULSIONE '+s.water.exclusion+'″',sideName,'foul');
    }else{
      signal(s,n,'SOSPENSIONE 2′',sideName,'foul');
    }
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
    if(s.sport==='handball')s.passive=null;
    if(s.grid)s.grid.flag=false;
    s.alert=null;
    if((s.sport==='basket'||s.sport==='futsal')&&s.period<=spec.periods)s.home.fouls=s.away.fouls=0;
    s.undo=null;
  } else if (c.type==='final') {
    stopped(); playable();
    if(s.shootout)reject('Concludi la serie dei rigori.');
    if(s.grid?.tryTeam)reject('Conferma prima l’esito del try.');
    if(s.rugby?.conversion)reject('Conferma prima l’esito della trasformazione.');
    if(c.confirm!==true) reject('Conferma la fine della partita.');
    s.phase='final';s.alert=null;s.undo=null;
  } else if (c.type==='undo') {
    if(!s.undo) reject('Nessuna variazione da annullare.');
    if(s.undo.snap){
      if(!s.undo.shootoutPhase)playable();
      const d=s.undo.snap;
      for(const k of ['home','away','shootout','rugby','penalties','suspensions','grid','possession','passive','flyKeeper','emptyNet','flash','alert']){
        if(d[k]!==undefined)s[k]=d[k];
      }
      if(s.undo.shootoutPhase!==undefined)s.phase=s.undo.shootoutPhase;
      if(s.undo.waterShotMs!==undefined)s.shot=timer(s.undo.waterShotMs);
    }
    else if(s.undo.waterGoal){const g=s.undo.waterGoal;s[g.side].score=g.prev;s.shot=timer(g.shotMs);s.suspensions=g.suspensions;}
    else if(s.undo.shootout){s.shootout=s.undo.shootout;s.phase=s.undo.phase;}
    else if(s.undo.grid){s.grid=s.undo.grid;s[s.undo.side].score=s.undo.prev;}
    else if(s.undo.rugby){s.rugby=s.undo.rugby;s[s.undo.side].score=s.undo.prev;}
    else if(s.undo.penalties)s.penalties=s.undo.penalties;
    else if(s.undo.suspensions){
      s.suspensions=s.undo.suspensions;
      if(s.undo.yellow!==undefined)s[s.undo.side].yellow=s.undo.yellow;
    }
    else{playable();const {side:sd,key,prev}=s.undo;s[sd][key]=prev;}
    s.undo=null;
  } else if (['score','fouls','timeouts','yellow','red','blue'].includes(c.type)) {
    playable();if(s.shootout)reject('Usa i comandi dei rigori.');
    const allowYellow=['football','futsal','handball'].includes(s.sport);
    const allowRed=['football','futsal','handball','rugby','waterpolo'].includes(s.sport);
    const allowBlue=s.sport==='handball';
    if((c.type==='yellow'&&!allowYellow)||(c.type==='red'&&!allowRed)||(c.type==='blue'&&!allowBlue))reject('Cartellino non disponibile.');
    const sideName=of(c.side,['home','away']), key=c.type;
    const value=of(c.value,key==='score'?spec.values:[1]);
    const prev=s[sideName][key];
    const maxVal=s.grid&&key==='timeouts'?3:s.water&&key==='timeouts'?2:s.sport==='hockey'&&key==='timeouts'?1:999;
    s.undo=snapTimed(s,s.water&&key==='score'?{waterShotMs:remaining(s.shot,n)}:{});
    s[sideName][key]=int(prev+value,0,maxVal);
    if(s.sport==='futsal'&&key==='red'){
      const nowLeft=remaining(s.clock,n);
      const active=s.suspensions[sideName].filter(v=>v<nowLeft);
      if(active.length<8)s.suspensions={...s.suspensions,[sideName]:[...active,nowLeft-120000]};
      signal(s,n,'CARTELLINO ROSSO · 2′ UOMO IN MENO',sideName,'foul');
    }else if(s.sport==='futsal'&&key==='score'){
      const other=rival(sideName),nowLeft=remaining(s.clock,n);
      const active=s.suspensions[other].filter(v=>v<nowLeft);
      if(active.length)s.suspensions={...s.suspensions,[other]:active.slice(1)};
      s.alert=null;
      signal(s,n,'GOL!',sideName,'score');
    }else if(s.water&&key==='score'){
      s.suspensions={home:[],away:[]};
      s.shot=timer(s.water.full*1000);
      if(s.phase==='live'){s.clock=pause(s.clock,n);s.phase='paused';}
      s.alert=null;
      signal(s,n,'GOL!',sideName,'score');
    }else if(key==='score'){
      s.alert=null;
      if(s.sport==='handball')s.passive=null;
      if(s.sport==='basket')signal(s,n,value===3?'TRIPLA +3':value===2?'CANESTRO +2':'TIRO LIBERO +1',sideName,'score');
      else signal(s,n,'GOL!',sideName,'score');
    }else if(key==='fouls'){
      if(s.sport==='basket')signal(s,n,s[sideName].fouls>=5?'FALLO · BONUS':'FALLO',sideName,'foul');
      else if(s.sport==='futsal')signal(s,n,s[sideName].fouls>=6?'FALLO · TIRO LIBERO 10M':s[sideName].fouls===5?'5° FALLO · BONUS':'FALLO',sideName,'foul');
      else if(s.sport==='rugby')signal(s,n,'FALLO · PUNIZIONE CONCESSA',sideName,'foul');
      else signal(s,n,'FALLO',sideName,'foul');
    }else if(key==='timeouts'){
      signal(s,n,'TIMEOUT',sideName,'event');
    }else if(key==='yellow'){
      signal(s,n,s.sport==='handball'?'AMMONIZIONE · GIALLO':'CARTELLINO GIALLO',sideName,'foul');
    }else if(key==='red'){
      signal(s,n,s.sport==='waterpolo'?'ESPULSIONE DEFINITIVA · ROSSO':s.sport==='handball'?'SQUALIFICA · ROSSO':'CARTELLINO ROSSO · ESPULSIONE',sideName,'foul');
    }else if(key==='blue'){
      signal(s,n,'CARTELLINO BLU',sideName,'foul');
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
