// Localized fork of MIT WhySignage SDK Matchday af154ab0a7d7cad56b2c0d6d7117812d9e94ed43. Compare panel.upstream.js after running import-pilot.mjs.
export function mountPanel(surface,transport){
const tr=transport.tr??(text=>text);
const controller=new AbortController(), signal=controller.signal;
let closed=false,pollID;
const $=q=>surface.querySelector(q);
const el=(tag,c,txt)=>{const a=document.createElement(tag);if(c)a.className=c;if(txt)a.textContent=tr(txt);return a;};
const isOperator=!!transport.command;
const board=$('.board'), health=$('#health');
const labels={basket:{normal:'QUARTO',periods:4,values:[1,2,3]},futsal:{normal:'TEMPO',periods:2,values:[1]},football:{normal:'TEMPO',periods:2,values:[1]},handball:{normal:'TEMPO',periods:2,values:[1]},rugby:{normal:'TEMPO',periods:2,values:[]},hockey:{normal:'PERIODO',periods:3,values:[1]},gridiron:{normal:'QUARTO',periods:4,values:[]},waterpolo:{normal:'TEMPO',periods:4,values:[1]}};
const fields=['layout','homeName','awayName','event','bg','fg','accent','homeColor','awayColor','sponsor','sponsorMode'];
const logoKeys=['homeLogo','awayLogo','sponsorLogo'];
const rallySport=s=>s==='tabletennis'||s==='badminton';
const racketSport=s=>s==='tennis'||s==='padel';
const shootoutSports=['football','futsal','handball','hockey','waterpolo'];
const headBar=el('div','head');
const callouts=el('div','callouts');callouts.setAttribute('role','status');callouts.setAttribute('aria-live','polite');
const alertPill=el('div','callout alert'),flashPill=el('div','callout');
callouts.append(alertPill,flashPill);
const statusLine=el('div','status-line');
const history=el('div','set-history');
const diamond=el('div','diamond'), bagEls=[1,2,3].map(i=>el('span','bag bag-'+i));
diamond.append(...bagEls);diamond.setAttribute('role','img');
const eventLabel=el('div','event'),line=el('div','scoreline'),center=el('div','center'),sponsor=el('div','sponsor');
const sponsorText=el('span'),sponsorImg=el('img');sponsorImg.alt='';
const clock=el('div','clock'),period=el('div','period'),shot=el('div','shot');
clock.setAttribute('aria-label',tr("Cronometro di gara"));shot.setAttribute('aria-label',tr("Cronometro di tiro"));
const teams={};
for(const side of ['home','away']){
  const box=el('div','team '+side), head=el('div','team-name'),logo=el('img'),name=el('span'),score=el('div','score'),stat=el('div','stat');
  logo.alt='';head.append(logo,name);box.append(head,score,stat);teams[side]={box,logo,name,score,stat};
}
headBar.append(eventLabel,callouts);
center.append(clock,period,statusLine,shot,diamond,history);line.append(teams.home.box,center,teams.away.box);sponsor.append(sponsorImg,sponsorText);
board.append(headBar,line,sponsor);
let state,last=0,dirty=false,token=true,busy=false,setupSport='',graphicsReady=false,previewLogos={};
const timeout=3200;
function image(img,src){
  img.hidden=!src;
  if(src&&img.getAttribute('src')!==src)img.src=src;
  if(!src)img.removeAttribute('src');
}
function clockText(ms){
  const n=Math.max(0,Math.ceil(ms/1000));
  return String(Math.floor(n/60)).padStart(2,'0')+':'+String(n%60).padStart(2,'0');
}
function editable(t){return Object.fromEntries(fields.map(k=>[k,t.elements.namedItem(k).value]));}
function themeToForm(t){
  if(!isOperator)return;
  for(const field of fields)$('#theme').elements.namedItem(field).value=t[field];
}
function setText(node,s){s=String(s);if(node===health||node.tagName==="BUTTON"||node.id==="seconds-label")s=tr(s);if(node.textContent!==s)node.textContent=s;}
function announce(m,good=false){
  if(!isOperator)return;
  $('#notice').classList.toggle('ok',good);setText($('#notice'),m);
}
function displayURL(id){return id ? transport.logo?.(id) || '' : '';}
function render(){
  const connected=state&&performance.now()-last<timeout;
  health.classList.toggle('ready',!!connected);
  setText(health,connected?(isOperator?'● '+(token?tr("Regia pronta"):tr("Tabellone connesso")):''):(state?tr("Segnale perso · ultimo dato"):tr("Connessione alla regia…")));
  if(!state)return;
  board.hidden=false;
  const s=state;
  const t=isOperator&&dirty?{...s.theme,...editable($('#theme'))}:s.theme;
  const elapsed=Math.min(timeout,performance.now()-last);
  const ms=s.clockMs-(s.running?elapsed:0);
  board.className='board '+t.layout;
  for(const [css,key] of [['--bg','bg'],['--fg','fg'],['--accent','accent'],['--home','homeColor'],['--away','awayColor']])
    if(board.style.getPropertyValue(css)!==t[key])board.style.setProperty(css,t[key]);
  const pending=(k)=>isOperator&&k in previewLogos ? previewLogos[k]?.url||'' : displayURL(s.theme[k]);
  const r=s.racket,vb=s.volley,bb=s.baseball,rl=s.rally,k=s.shootout,kActive=k&&!k.winner;
  const isFootball=s.sport==='football',isHandball=s.sport==='handball',isFutsal=s.sport==='futsal',isBasket=s.sport==='basket';
  const isRugby=s.sport==='rugby',isHockey=s.sport==='hockey',isElapsed=isFootball||isRugby;
  const grid=s.grid,water=s.water;
  const timed=!r&&!vb&&!k&&!bb&&!rl;
  const activeMs=s.running?Math.min(elapsed,s.clockMs):0;
  setText(eventLabel,t.event);
  let alertText='';
  if(s.alert){alertText='◉ '+tr(s.alert.text)+(s.alert.side?' · '+t[s.alert.side+'Name']:'');}
  else if(grid?.flag){alertText='⚑ FLAG';}
  else if(isHandball&&s.passive){alertText='▲ '+tr('Passivo')+' · '+t[s.passive+'Name'];}
  alertPill.hidden=!alertText;
  if(alertText){
    alertPill.className='callout alert'+(s.alert?.side?' '+s.alert.side:isHandball&&s.passive?' '+s.passive:'');
    setText(alertPill,alertText);
  }
  const liveFlash=s.flash&&s.flash.ms-elapsed>0?s.flash:null;
  flashPill.hidden=!liveFlash;
  if(liveFlash){
    const prefix=liveFlash.tone==='foul'?'▲ ':liveFlash.tone==='score'?'★ ':'● ';
    flashPill.className='callout '+(liveFlash.tone||'event')+(liveFlash.side?' '+liveFlash.side:'');
    setText(flashPill,prefix+tr(liveFlash.text)+(liveFlash.side?' · '+t[liveFlash.side+'Name']:''));
  }
  callouts.hidden=alertPill.hidden&&flashPill.hidden;
  clock.hidden=!timed;clock.classList.remove('overtime');
  let statusText='';
  history.hidden=!(r||vb||k||bb||rl||s.rugby?.conversion||grid?.tryTeam||grid?.drive.team);diamond.hidden=!bb||!!bb.winner;shot.hidden=!(isBasket||grid||water)||!!k;
  board.classList.toggle('racket',!!(r||vb||k||bb||rl));
  if(r){
    const sport=s.sport==='tennis'?'Tennis':'Padel';
    const calls=[r.call,r.pointCall].filter(Boolean).join(' · ');
    const mode=r.phase==='final'?tr("FINALE"):calls||(r.tie?`TIE-BREAK · ${r.tie}`:`SET ${r.history.length+1}`);
    setText(period,sport+' · '+mode+(r.phase==='break'?(" · "+tr("Pausa")):''));
    if(r.phase!=='final'&&r.secondServe)statusText='▲ 2 · '+tr('Servizio')+' · '+t[(r.server||'home')+'Name'];
    setText(history,r.history.map(h=>h.matchTie?`[${h.tie.home}–${h.tie.away}]`:`${h.games.home}–${h.games.away}${h.tie?` (${h.tie.home}–${h.tie.away})`:''}`).join('  ·  '));
  } else if(vb){
    const mode=vb.winner?tr("FINALE"):vb.call?`${vb.call} · ${t[vb.callSide+'Name']}`:`SET ${vb.history.length+1} · ${vb.target}`;
    setText(period,(tr("Pallavolo")+" · ")+mode+(vb.phase==='break'?(" · "+tr("Pausa")):''));
    setText(history,vb.history.map(h=>h.home+'–'+h.away).join('  ·  '));
  } else if(rl){
    const mode=rl.winner?tr("FINALE"):rl.call?`${rl.call} · ${t[rl.callSide+'Name']}`:`GAME ${rl.history.length+1} · ${rl.target}`;
    setText(period,(s.sport==='badminton'?'Badminton':tr("Tennis tavolo"))+' · '+mode+(rl.phase==='break'?(" · "+tr("Pausa")):''));
    setText(history,rl.history.map(h=>h.home+'–'+h.away).join('  ·  '));
  } else if(bb){
    setText(period,bb.winner?'BASEBALL · '+tr('FINALE'):`INNING ${bb.inning} · ${bb.half==='top'?'▲':'▼'}`);
    for(let i=0;i<3;i++)bagEls[i].classList.toggle('occupied',bb.bases[i]);
    diamond.setAttribute('aria-label',tr('Occupazione basi')+': '+(bb.bases.map((occ,i)=>occ?i+1:null).filter(Boolean).join(', ')||'—'));
    const lineScore=bb.inningsRuns.slice(-5).map((rIn,idx)=>`${bb.inningsRuns.length-Math.min(5,bb.inningsRuns.length)+idx+1}° ${rIn.away}-${rIn.home===null?'·':rIn.home}`).join(' · ');
    setText(history,bb.winner?`${tr('Vincitore')}: ${t[bb.winner+'Name']}`:`Ball ${bb.balls} · Strike ${bb.strikes} · Out ${bb.outs}`+(lineScore?'  |  '+lineScore:''));
  } else if(k){
    const kTitle=isHandball?tr('Tiri')+' 7 m':isHockey?'Shootout':tr("Rigori");
    setText(period,kTitle+' · '+(k.winner?tr("FINALE"):`${tr('Tiro')}: ${t[k.next+'Name']}`));
    const marks=arr=>arr.map(x=>x?'✓':'×').join(' ');
    setText(history,marks(k.home)+'  |  '+marks(k.away));
  } else {
    const liveElapsedMs=isElapsed?s.elapsedMs+activeMs:0;
    setText(clock,clockText(isElapsed?Math.floor(liveElapsedMs/1000)*1000:ms));
    const spec=labels[s.sport];
    const phase=s.phase==='final'?(" · "+tr("FINALE")):s.phase==='break'||(s.running&&ms<=0)?(" · "+tr("INTERVALLO")):s.phase==='paused'?(" · "+tr("PAUSA")):'';
    setText(period,(s.period>spec.periods?(tr("SUPPL.")+" ")+(s.period-spec.periods):tr(water?"QUARTO":spec.normal)+' '+s.period)+phase+(isFootball&&s.added?' · +'+s.added+'′':''));
    if(isRugby){
      const regMs=(s.period<=2?s.minutes:10)*60000;
      const inRed=s.phase==='live'&&liveElapsedMs>=regMs;
      clock.classList.toggle('overtime',inRed);
      if(inRed)statusText=tr('TEMPO SCADUTO · PALLA VIVA');
      setText(history,s.rugby.conversion?`Trasformazione · ${t[s.rugby.conversion+'Name']}`:'');
    }
    if(isHockey){
      const sk=sd=>Math.max(3,5-s.penalties[sd].filter(p=>p.manDown!==false&&p.ms>activeMs).length);
      const hSk=sk('home'),aSk=sk('away');
      if(hSk>aSk)statusText=`POWER PLAY · ${t.homeName} (${hSk} vs ${aSk})`;
      else if(aSk>hSk)statusText=`POWER PLAY · ${t.awayName} (${aSk} vs ${hSk})`;
      else if(hSk<5)statusText=`${hSk} vs ${aSk}`;
    }
    if(water){
      const hEx=s.suspensions.home.filter(v=>v>activeMs).length,aEx=s.suspensions.away.filter(v=>v>activeMs).length;
      if(aEx>hEx)statusText=`${tr('UOMO IN PIÙ')} · ${t.homeName}`;
      else if(hEx>aEx)statusText=`${tr('UOMO IN PIÙ')} · ${t.awayName}`;
    }
    if(isBasket&&s.possession)statusText=(s.possession==='home'?'◀ ':'')+(tr("POSSESSO")+" · ")+t[s.possession+'Name']+(s.possession==='away'?' ▶':'');
    if(grid){
      const d=grid.drive;
      setText(history,grid.tryTeam?`Try · ${t[grid.tryTeam+'Name']}`:d.team?`${d.down}° down · ${d.distance==='goal'?'Goal':d.distance+' yd'} · ${t[d.team+'Name']}`:'');
    }
    setText(shot,(grid?'PLAY ':water?(tr("POSSESSO")+" "):(tr("TIRO")+" "))+Math.max(0,Math.ceil((s.shotMs-(s.shotRunning?(grid?elapsed:Math.min(elapsed,s.clockMs)):0))/1000))+'″');
  }
  statusLine.hidden=!statusText;
  if(statusText)setText(statusLine,statusText);
  for(const side of ['home','away']){
    const b=teams[side], v=s[side];
    setText(b.name,t[side+'Name']);image(b.logo,pending(side+'Logo'));
    if(r){
      setText(b.score,r.phase==='final'?r.sets[side]:r.points[side]);
      const srv=r.server===side?(r.secondServe?' · ● 2ª Servizio':(" · ● "+tr("Servizio"))):'';
      const warn=r.warnings?.[side]?` · Warn ${r.warnings[side]}`:'';
      setText(b.stat,r.phase==='final'?(r.winner===side?tr("Vincitore"):'Set ✓'):`Game ${r.games[side]} · Set ${r.sets[side]}${srv}${warn}`);
    }else if(vb){
      setText(b.score,vb.winner?vb.sets[side]:vb.points[side]);
      const srv=vb.server===side?(" · ● "+tr("Servizio")):'';
      const extra=(vb.subs?.[side]?` · ${tr('Sost')} ${vb.subs[side]}/6`:'')+(vb.fouls?.[side]?` · ${tr('Falli')} ${vb.fouls[side]}`:'')+(vb.yellow?.[side]?` · ${tr('G')} ${vb.yellow[side]}`:'')+(vb.red?.[side]?` · ${tr('R')} ${vb.red[side]}`:'');
      setText(b.stat,vb.winner?(vb.winner===side?tr("Vincitore"):'Set ✓'):`Set ${vb.sets[side]} · TO ${vb.timeouts[side]}${srv}${extra}`);
    }else if(rl){
      setText(b.score,rl.winner?rl.games[side]:rl.points[side]);
      const extra=(rl.timeouts?.[side]?` · TO ${rl.timeouts[side]}`:'')+(rl.fouls?.[side]?` · ${tr('Falli')} ${rl.fouls[side]}`:'')+(rl.yellow?.[side]?` · ${tr('G')} ${rl.yellow[side]}`:'')+(rl.red?.[side]?` · ${tr('R')} ${rl.red[side]}`:'');
      setText(b.stat,rl.winner?(rl.winner===side?tr("Vincitore"):'Game ✓'):`Game ${rl.games[side]}`+(rl.server===side?(" · ● "+tr("Servizio")):'')+extra);
    }else if(bb){
      setText(b.score,bb.runs[side]);
      const he=`H ${bb.hits?.[side]||0} · E ${bb.errors?.[side]||0}`;
      setText(b.stat,bb.winner?(bb.winner===side?(tr("Vincitore")+" · ")+he:he):`${he} · ${bb.batting===side?tr("In battuta"):tr("In difesa")}`);
    }else if(k){
      setText(b.score,k[side].filter(Boolean).length);
      setText(b.stat,`${tr('Gol in partita')}: ${v.score}`+(k.winner===side?(" · "+tr("Vincitore")):''));
    }else {
      setText(b.score,v.score);
      const penalty=s.suspensions?s.suspensions[side].map(n=>n-activeMs).filter(n=>n>0).slice(0,3).map(clockText).join(' · '):'';
      const ice=isHockey?s.penalties[side].filter(p=>p.ms>activeMs).slice(0,4).map(p=>p.minutes+'′ '+clockText(p.ms-activeMs)).join(' · '):'';
      setText(b.stat,isFootball?`${tr('Falli')} ${v.fouls} · ${tr('Angoli')} ${v.corners||0} · ${tr('G')} ${v.yellow} · ${tr('R')} ${v.red}`+(v.subs?` · ${tr('Sost')} ${v.subs}`:''):
        isFutsal?`${tr('Falli')} ${v.fouls}`+(v.fouls>=5?' · '+tr('TIRO LIBERO'):'')+` · TO ${v.timeouts} · ${tr('G')} ${v.yellow||0} · ${tr('R')} ${v.red||0}`+(penalty?' · 2′ '+penalty:'')+(s.flyKeeper?.[side]?' · 5° UOMO':''):
        isHandball?`${tr('Falli')} ${v.fouls} · TO ${v.timeouts} · ${tr('G')} ${v.yellow||0} · ${tr('R')} ${v.red||0}`+(v.blue?` · Blu ${v.blue}`:'')+(penalty?' · 2′ '+penalty:''):
        isRugby?`${tr('Mete')} ${s.rugby.tries[side]} · Puniz ${v.fouls} · ${tr('G')} ${v.yellow} · ${tr('R')} ${v.red}`+(penalty?' · 10′ '+penalty:''):
        isHockey?`${tr('Tiri')} ${v.shots||0} · TO ${v.timeouts}`+(s.emptyNet?.[side]?(" · "+tr("PORTA VUOTA")):'')+(ice?' · Pen '+ice:''):
        water?`${tr('Falli')} ${v.fouls} · TO ${v.timeouts}`+(v.red?` · ${tr('R')} ${v.red}`:'')+(penalty?' · '+tr('Espulsione')+' '+penalty:''):
        grid?`TO ${v.timeouts} · Pen ${v.fouls}${v.penaltyYards?` (${v.penaltyYards} yd)`:''}`+(grid.drive.team===side?(" · "+tr("Possesso")):''):
        `${tr('Falli')} ${v.fouls}`+(v.fouls>=5?' · BONUS':'')+` · TO ${v.timeouts}`+(v.subs?` · ${tr('Sost')} ${v.subs}`:''));
    }
  }
  const ad=t.sponsorMode==='always'||(t.sponsorMode==='breaks'&&(!kActive&&(s.phase!=='live'||(timed&&ms<=0))));
  const adLogo=ad?pending('sponsorLogo'):'';
  sponsor.classList.toggle('active',!!(ad&&(t.sponsor||adLogo)));
  setText(sponsorText,ad?t.sponsor:'');image(sponsorImg,adLogo);
  if(isOperator){
    for(const side of ['home','away'])setText($('#title-'+side),s.theme[side+'Name']);
    const toggle=$('[data-action="toggle"]');
    toggle.hidden=!!k;
    setText(toggle,r||vb||bb||rl?(s.phase==='live'?'Ⅱ Intervallo':'▶ In gioco'):(s.running&&ms>0?'Ⅱ Pausa':'▶ Avvia'));
    $('#timed-setup').hidden=!!(r||vb||k||bb||rl);
    setText($('#seconds-label'),isElapsed?'Secondi trascorsi nel tempo':'Tempo residuo (secondi)');
    $('#seconds').max=isElapsed?5400:3600;
    surface.querySelectorAll('.football-only').forEach(e=>e.hidden=!isFootball);
    surface.querySelectorAll('.shootout-only').forEach(e=>e.hidden=!shootoutSports.includes(s.sport));
    surface.querySelectorAll('.elapsed-only').forEach(e=>e.hidden=!isElapsed);
    if(bb){
      const team=t[bb.batting+'Name'];
      const label=$('#batting-label');setText(label,bb.winner?tr("Partita terminata"):'In battuta: '+team);
      surface.querySelectorAll('[data-action="base"]').forEach(b=>b.setAttribute('aria-pressed',String(bb.bases[Number(b.dataset.value)-1])));
    }
    if(r){
      const sf=$('[data-action="service-fault"]');
      if(sf)setText(sf,r.secondServe?tr('Doppio fallo')+'!':'2 · '+tr('Servizio'));
    }
    surface.querySelectorAll('[data-action="alert"]').forEach(b=>b.setAttribute('aria-pressed',String(s.alert?.code===b.dataset.value)));
    surface.querySelectorAll('[data-action="grid-flag"]').forEach(b=>b.setAttribute('aria-pressed',String(!!grid?.flag)));
    surface.querySelectorAll('[data-action="possession"]').forEach(b=>b.setAttribute('aria-pressed',String(s.possession===b.dataset.side)));
    surface.querySelectorAll('[data-action="passive"]').forEach(b=>b.setAttribute('aria-pressed',String(s.passive===b.dataset.side)));
    surface.querySelectorAll('[data-action="fly-keeper"]').forEach(b=>b.setAttribute('aria-pressed',String(!!s.flyKeeper?.[b.dataset.side])));
    surface.querySelectorAll('[data-action="empty-net"]').forEach(b=>b.setAttribute('aria-pressed',String(!!s.emptyNet?.[b.dataset.side])));
    const active=!!connected&&!!token&&!busy;
    const shootPeriods=water?[4]:isHockey?[3,4]:['football','futsal','handball'].includes(s.sport)?[2,4]:[];
    surface.querySelectorAll('[data-action]').forEach(b=>{
      const a=b.dataset.action, live=r||vb||bb||rl?s.phase==='live':s.running&&ms>0;
      const shotOnly=a==='kick';
      b.disabled=!active||(a==='undo'&&!s.canUndo)||(live&&['next','edit-clock','final','new'].includes(a))||
        (s.phase==='final'&&!((r||vb||k||bb||rl?['new','undo']:['new']).includes(a)))||
        (a==='next'&&s.phase!=='break'&&ms>0)||(a==='period-end'&&!['live','paused'].includes(s.phase))||
        (a==='shootout'&&(s.phase!=='break'||!shootPeriods.includes(s.period)||s.home.score!==s.away.score))||
        (shotOnly&&(!kActive||k.next!==b.dataset.side))||(!!k&&!['kick','undo','new'].includes(a))||
        (a==='new'&&!!kActive)||(vb&&a==='timeouts'&&vb.timeouts[b.dataset.side]>=2)||
        (vb&&a==='sub'&&(vb.subs?.[b.dataset.side]||0)>=6)||
        (rl&&a==='timeouts'&&(rl.timeouts?.[b.dataset.side]||0)>=(s.sport==='tabletennis'?1:2))||
        (isHockey&&a==='timeouts'&&s[b.dataset.side].timeouts>=1)||
        (bb&&a==='ball'&&bb.balls>=4)||(bb&&a==='strike'&&bb.strikes>=3)||
        (isRugby&&a==='rugby-score'&&(b.dataset.value==='conversion'?s.rugby.conversion!==b.dataset.side:!!s.rugby.conversion))||
        (isRugby&&a==='rugby-no-conversion'&&s.rugby.conversion!==b.dataset.side)||
        (water&&a==='next'&&s.period>=4)||((water||isFutsal)&&(a==='water-release'||a==='suspension-release')&&!s.suspensions[b.dataset.side].some(p=>p>activeMs))||
        (grid&&a==='grid-drive'&&!!grid.tryTeam)||
        (grid&&a==='grid-score'&&(['extra','two','defensiveTwo'].includes(b.dataset.value)?(!grid.tryTeam||(b.dataset.value==='defensiveTwo'?grid.tryTeam===b.dataset.side:grid.tryTeam!==b.dataset.side)):!!grid.tryTeam))||
        (grid&&a==='grid-no-try'&&grid.tryTeam!==b.dataset.side)||
        (grid&&a==='toggle'&&!!grid.tryTeam)||
        (isHockey&&a==='ice-release'&&!s.penalties[b.dataset.side].some(p=>p.minutes===2&&p.ms>activeMs))||
        (a==='clear-alert'&&!s.alert&&!grid?.flag);
    });
    $('#theme button[type=submit]').disabled=!active||!dirty;
  }
}
function setupControls(s){
  const mode=s.sport+(s.shootout?':shootout':'')+(s.water?`:${s.water.full}:${s.water.short}:${s.water.exclusion}`:'');
  if(setupSport===mode)return;
  setupSport=mode;
  const grid=$('#controls');grid.replaceChildren();
  const button=(action,name,side,value,klass)=>{
    const b=el('button',klass,name);b.type='button';b.dataset.action=action;
    if(side)b.dataset.side=side;if(value!==undefined&&value!==null)b.dataset.value=value;return b;
  };
  function group(side){
    const box=el('section','ops'),h=el('h3');h.id='title-'+side;
    const points=el('div','actions points'),meta=el('div','actions meta');
    if(s.shootout){
      const a=button('kick','Segnato',side,1),b=button('kick','Sbagliato',side,2);
      a.setAttribute('aria-label',tr('Rigore segnato')+' '+(side==='home'?tr("casa"):tr("ospiti")));
      b.setAttribute('aria-label',tr('Rigore sbagliato')+' '+(side==='home'?tr("casa"):tr("ospiti")));points.append(a,b);
      box.append(h,points);return box;
    }
    if(s.baseball){box.append(h);return box;}
    if(s.sport==='rugby'){
      for(const [kind,text] of [['try','Meta +5'],['conversion','Trasf. +2'],['penaltyTry','Meta tecnica +7'],['penaltyGoal','Piazzato +3'],['drop','Drop +3']]){
        const b=button('rugby-score',text,side,kind);b.setAttribute('aria-label',text+' '+(side==='home'?tr("casa"):tr("ospiti")));meta.append(b);
      }
      meta.append(button('rugby-no-conversion','Non riuscita',side),button('fouls','Punizione',side,1),button('rugby-yellow','Giallo 10′',side),button('red','Rosso',side,1),button('event','Mischia',side,'scrum'),button('event','Touche',side,'lineout'));
      box.append(h,meta);return box;
    }
    if(s.grid){
      for(const [kind,text] of [['touchdown','TD +6'],['fieldGoal','Field goal +3'],['safety','Safety +2'],['extra','Extra +1'],['two','Try +2'],['defensiveTwo','Difesa +2']]){
        const b=button('grid-score',text,side,kind);b.setAttribute('aria-label',text+' '+(side==='home'?tr("casa"):tr("ospiti")));meta.append(b);
      }
      meta.append(button('grid-no-try','Try fallito',side),button('grid-penalty','Pen. 5 yd',side,5),button('grid-penalty','Pen. 10 yd',side,10),button('grid-penalty','Pen. 15 yd',side,15),button('event','Turnover',side,'turnover'),button('timeouts','Timeout',side,1));
      box.append(h,meta);return box;
    }
    if(s.racket){
      const b=button('point','+ Punto',side);b.setAttribute('aria-label',tr('Punto')+' '+(side==='home'?tr("casa"):tr("ospiti")));points.append(b);
      meta.append(button('ace','Ace',side),button('double-fault','Doppio fallo',side),button('warning','Warning',side),button('server',tr("Servizio"),side));
      box.append(h,points,meta);return box;
    }
    if(s.volley){
      const b=button('point','+ Punto',side);b.setAttribute('aria-label',tr('Punto')+' '+(side==='home'?tr("casa"):tr("ospiti")));points.append(b);
      meta.append(button('ace','Ace',side),button('block',tr("Muro"),side),button('foul','Fallo',side),button('yellow','Giallo',side),button('red','Rosso',side),button('sub','Sost.',side),button('timeouts','Timeout',side,1),button('server',tr("Servizio"),side));
      box.append(h,points,meta);return box;
    }
    if(s.rally){
      const b=button('point','+ Punto',side);b.setAttribute('aria-label',tr('Punto')+' '+(side==='home'?tr("casa"):tr("ospiti")));points.append(b);
      meta.append(button('foul','Fallo',side),button('yellow','Giallo',side),button('red','Rosso',side),button('timeouts','Timeout',side,1),button('server',tr("Servizio"),side));
      box.append(h,points,meta);return box;
    }
    for(const v of labels[s.sport].values){
      const b=button('score','+'+v,side,v);b.setAttribute('aria-label','+'+v+' '+(side==='home'?tr("casa"):tr("ospiti")));points.append(b);
    }
    if(s.sport==='football')meta.append(button('fouls','Fallo',side,1),button('yellow','Giallo',side,1),button('red','Rosso',side,1),button('corners','Angolo',side,1),button('sub','Sost.',side),button('event','Rigore',side,'penalty'),button('event','Fuorigioco',side,'offside'));
    else if(s.sport==='futsal')meta.append(button('fouls','Fallo',side,1),button('yellow','Giallo',side,1),button('red','Rosso 2′',side,1),button('suspension-release','Rientro 2′',side),button('fly-keeper','5° uomo',side),button('event','Tiro lib. 10m',side,'freekick10'),button('timeouts','Timeout',side,1));
    else if(s.sport==='hockey')meta.append(button('ice-penalty','2 minuti',side,2),button('ice-penalty','5 minuti',side,5),button('ice-penalty','10 min.',side,10),button('ice-release','Chiudi 2′',side),button('shots','+ Tiro',side),button('empty-net',tr("Porta vuota"),side),button('timeouts','Timeout',side,1));
    else if(s.water)meta.append(button('suspension',`${tr('Espulsione')} ${s.water.exclusion}″`,side,1),button('water-release','Rientro',side),button('fouls','Fallo',side,1),button('red','Rosso',side,1),button('event',tr('Rigore')+' 5 m',side,'penalty5m'),button('timeouts','Timeout',side,1));
    else if(s.sport==='handball')meta.append(button('fouls','Fallo',side,1),button('yellow','Giallo',side,1),button('suspension','2 minuti',side,1),button('red','Rosso',side,1),button('blue','Blu',side,1),button('passive','Passivo',side),button('event','7 metri',side,'seven-meters'),button('timeouts','Timeout',side,1));
    else meta.append(button('fouls','Fallo',side,1),button('foul-special','Tecnico',side,'technical'),button('foul-special','Antisp.',side,'unsportsmanlike'),button('possession',tr("Possesso"),side),button('sub','Sost.',side),button('timeouts','Timeout',side,1));
    box.append(h,points,meta);return box;
  }
  const timer=el('div','timer');
  timer.append(button('toggle','Avvia',null,null,'solid'),button('undo','↶ Annulla'));
  grid.append(group('home'),timer,group('away'));
  if(s.baseball){
    const ops=el('div','sport-actions'), title=el('strong');title.id='batting-label';
    ops.append(title,button('ball','Ball'),button('strike','Strike'),button('foul','Foul'),
      button('batter','Nuovo battitore'),button('out','Eliminato'),button('run','+ Punto'),
      button('hit','+ Valida (H)'),button('error','+ Errore (E)'),button('walk','Base su ball'),button('homerun','Fuoricampo (HR)'));
    const bases=el('div','sport-actions');bases.append(el('strong',null,'Occupazione basi'));
    for(let i=1;i<=3;i++)bases.append(button('base','Base '+i,null,i));
    grid.append(ops,bases);
  }
  if(s.sport==='basket'||s.water||s.grid){
    const a=el('div','shot-actions');
    if(s.sport==='basket')a.append(el('span',null,'Reset tiro'),button('shot','24″',null,24),button('shot','14″',null,14));
    if(s.water)a.append(el('span',null,tr("Possesso")),button('shot',s.water.full+'″',null,s.water.full),button('shot',s.water.short+'″',null,s.water.short),button('water-restart','Esclusione: mantieni o rialza'));
    if(s.grid){
      a.append(el('span',null,'Play clock'),button('grid-play','40″',null,40),button('grid-play','25″',null,25),button('grid-play','Azzera'));
      const drive=el('div','sport-actions');
      const select=(id,desc,options)=>{
        const label=el('label',null,desc), sel=el('select');sel.id=id;
        for(const [v,txt] of options){const opt=el('option',null,txt);opt.value=v;sel.append(opt);}
        label.append(sel);return label;
      };
      const d=el('input');d.id='grid-distance';d.type='number';d.min='1';d.max='99';d.placeholder='— = goal';d.value='10';
      const dl=el('label',null,'Yard da guadagnare');dl.append(d);
      drive.append(select('grid-team','Squadra in possesso',[['home',tr("Casa")],['away',tr("Ospiti")]]),
        select('grid-down','Down',[1,2,3,4].map(v=>[v,String(v)])),dl,button('grid-drive','Applica down'));
      grid.append(drive);
    }
    grid.append(a);
  }
  if(!s.shootout){
    const sig=el('div','sport-actions signal-bar');
    sig.append(el('strong',null,'Segnalazioni schermo'));
    if(s.racket)sig.append(button('service-fault','2 · '+tr('Servizio')),button('alert','Video Review',null,'review'),button('alert','Medical TO',null,'medical'));
    else if(s.volley)sig.append(button('alert','Video Check',null,'check'));
    else if(s.rally)sig.append(button('let','Let (Ripeti)'),button('alert','Video Check',null,'check'));
    else if(s.baseball)sig.append(button('alert','Revisione arbitrale',null,'review'));
    else if(s.sport==='football')sig.append(button('alert','Controllo VAR',null,'var'));
    else if(s.sport==='futsal')sig.append(button('alert','Revisione Video',null,'vs'));
    else if(s.sport==='handball')sig.append(button('alert','Video Replay',null,'vr'));
    else if(s.sport==='rugby')sig.append(button('alert','Revisione TMO',null,'tmo'));
    else if(s.sport==='hockey')sig.append(button('event','Icing Casa','home','icing'),button('event','Icing Ospiti','away','icing'),button('event','Fuorigioco','home','offside'),button('event','Ingaggio',null,'faceoff'),button('alert','Revisione Video',null,'review'));
    else if(s.grid)sig.append(button('grid-flag','⚑ Flag in campo'),button('two-minute','Two-Minute Warning'),button('alert','Revisione / Challenge',null,'review'));
    else if(s.water)sig.append(button('alert','Controllo VAR',null,'var'));
    else if(s.sport==='basket')sig.append(button('alert','Instant Replay',null,'irs'));
    sig.append(button('clear-alert','✕ Chiudi avviso'));
    grid.append(sig);
  }
}
function accept(next){
  if(state&&next.rev<state.rev)return;
  state=next;last=performance.now();
  if(isOperator){
    setupControls(state);
    if(!dirty)themeToForm(state.theme);
    if(!graphicsReady){$('#sport').value=state.sport;syncSetup();if(state.racket){$('#best').value=state.racket.bestOf;$('#deuce').value=state.racket.deuce;$('#deciding').value=state.racket.deciding;$('#rally-first').value=state.racket.server||'home';}else if(state.volley){$('#best').value=state.volley.bestOf;$('#rally-first').value=state.volley.first||'home';}else if(state.baseball)$('#innings').value=state.baseball.innings;
      else if(state.rally){$('#best').value=state.rally.bestOf;$('#rally-first').value=state.rally.first;$('#badminton-target').value=state.rally.target===15?'15':'21';}
      else {$('#minutes').value=state.minutes;if(state.water){$('#water-full').value=state.water.full;$('#water-short').value=state.water.short;$('#water-exclusion').value=state.water.exclusion;}}graphicsReady=true;}
  }
  render();
}
async function requestState(){
  const view=await transport.read();
  if(!closed)accept(view.state);
}
async function poll(){try{await requestState();}catch{}if(!closed)pollID=setTimeout(poll,700);}
async function command(payload){
  if(closed||!transport.command||!state)throw Error('Regia non disponibile.');
  const result=await transport.command(state.rev,payload);
  if(!closed)accept(result.state);
  return result;
}
async function operation(task){
  if(busy)return;
  busy=true;render();
  try{await task();announce(tr("Salvato"),true);}catch(e){announce(e.message);}
  finally{busy=false;render();}
}
function syncSetup(){
  const sport=$('#sport').value,racket=racketSport(sport),vb=sport==='volleyball',bb=sport==='baseball',rl=rallySport(sport);
  $('#minutes-label').hidden=racket||vb||bb||rl;
  $('#innings-label').hidden=!bb;
  $('#best-label').hidden=!racket&&!vb&&sport!=='tabletennis';
  $('#rally-first-label').hidden=!(rl||racket||vb);$('#badminton-target-label').hidden=sport!=='badminton';
  surface.querySelectorAll('.water-format').forEach(e=>e.hidden=sport!=='waterpolo');
  for(const id of ['deuce','deciding'])$('#'+id+'-label').hidden=!racket;
  if(racket||vb||rl){
    $('#best option[value="5"]').hidden=sport==='padel'||sport==='badminton';
    $('#best option[value="7"]').hidden=sport!=='tabletennis';
    $('#deuce option[value="star"]').hidden=sport!=='padel';
    $('#best').value=vb?'5':'3';$('#deuce').value=sport==='padel'?'star':'advantage';$('#deciding').value='regular';
  } else if(!bb)$('#minutes').value={basket:10,futsal:20,football:45,handball:30,rugby:40,hockey:20,gridiron:15,waterpolo:8}[sport];
}
if(isOperator){
  surface.addEventListener('submit',e=>e.preventDefault(),{signal});
  surface.addEventListener('click',e=>{
    const jump=e.target.closest('[data-focus]');
    if(jump){e.preventDefault();surface.getElementById(jump.dataset.focus)?.scrollIntoView({block:'nearest'});return;}
    const b=e.target.closest('button[data-action]');if(!b||b.disabled)return;
    const {action,side,value}=b.dataset;const payload={type:action};
    if(side)payload.side=side;if(value!==undefined&&value!=='')payload.value=Number(value);
    if(action==='shot'||action==='grid-play')payload.seconds=Number(value||0);
    if(action==='grid-score'||action==='rugby-score'||action==='foul-special'||action==='event')payload.kind=value;
    if(action==='alert'){payload.code=value;delete payload.value;}
    if(action==='grid-penalty'){payload.yards=Number(value||0);delete payload.value;}
    if(['grid-score','rugby-score','foul-special','event'].includes(action))delete payload.value;
    if(action==='grid-drive'){payload.side=$('#grid-team').value;payload.down=Number($('#grid-down').value);payload.distance=$('#grid-distance').value===''?'goal':Number($('#grid-distance').value);}
    if(action==='ice-penalty')payload.minutes=Number(value);
    if(action==='base')payload.base=Number(value);
    if(action==='kick')payload.scored=value==='1';
    if(action==='added')payload.minutes=Number($('#added').value);
    if(action==='shootout'){
      if(!window.confirm(tr("Iniziare la serie dei rigori?")))return;
      payload.side=$('#first-kick').value;
    }
    if(action==='edit-clock'){
      if(!$('#seconds').value){announce(tr("Indica quanti secondi restano."));return;}
      payload.seconds=Number($('#seconds').value);
    }
    if(action==='next'&&state.period>=labels[state.sport].periods){
      if(!window.confirm(tr("Iniziare un supplementare?")))return;payload.extra=true;
    }
    if(action==='new'||action==='final'){
      if(!window.confirm(action==='new'?tr("Iniziare una nuova partita e azzerare il risultato?"):tr("Confermare la fine della partita?")))return;
      payload.confirm=true;
      if(action==='new'){
        payload.sport=$('#sport').value;
        if(racketSport(payload.sport)){payload.bestOf=Number($('#best').value);payload.deuce=$('#deuce').value;payload.deciding=$('#deciding').value;payload.first=$('#rally-first').value;}
        else if(payload.sport==='volleyball'){payload.bestOf=Number($('#best').value);payload.first=$('#rally-first').value;}
        else if(payload.sport==='baseball')payload.innings=Number($('#innings').value);
        else if(rallySport(payload.sport)){payload.bestOf=payload.sport==='badminton'?3:Number($('#best').value);payload.first=$('#rally-first').value;payload.target=Number($('#badminton-target').value);}
        else {
          payload.minutes=Number($('#minutes').value);
          if(payload.sport==='waterpolo'){payload.full=Number($('#water-full').value);payload.short=Number($('#water-short').value);payload.exclusion=Number($('#water-exclusion').value);}
        }
      }
    }
    operation(()=>command(payload));
  },{signal});
  $('#sport').addEventListener('change',syncSetup);
  const form=$('#theme');
  const stage=(key,item)=>{
    if(previewLogos[key])URL.revokeObjectURL(previewLogos[key].url);
    previewLogos[key]=item;dirty=true;render();
  };
  for(const key of logoKeys){
    const file=form.elements.namedItem(key);
    file.addEventListener('change',async()=>{
      const f=file.files[0];file.value='';if(!f||busy)return;
      if(f.size>5000000||!['image/png','image/jpeg','image/webp'].includes(f.type)){announce(tr("Usa PNG, JPEG o WebP fino a 5 MB."));return;}
      try{
        const bitmap=await createImageBitmap(f);
        const scale=Math.min(1,360/Math.max(bitmap.width,bitmap.height));
        const canvas=el('canvas');canvas.width=Math.max(1,Math.round(bitmap.width*scale));canvas.height=Math.max(1,Math.round(bitmap.height*scale));
        canvas.getContext('2d').drawImage(bitmap,0,0,canvas.width,canvas.height);bitmap.close();
        const blob=await new Promise(resolve=>canvas.toBlob(resolve,'image/png'));
        if(closed)return;
        if(!blob||blob.size>250000){announce(tr("Logo troppo ricco di dettagli. Usa un file più semplice."));return;}
        stage(key,{blob,url:URL.createObjectURL(blob)});
      }catch{announce(tr("Il file non è un’immagine valida."));}
    });
  }
  form.addEventListener('input',e=>{if(fields.includes(e.target.name)){dirty=true;render();}});
  form.addEventListener('click',e=>{if(e.target.dataset.logo&&!busy)stage(e.target.dataset.logo,null);});
  function clearDraft(){for(const item of Object.values(previewLogos))if(item)URL.revokeObjectURL(item.url);previewLogos={};dirty=false;themeToForm(state.theme);render();}
  $('#reset').addEventListener('click',()=>{if(state&&!busy)clearDraft();});
  form.addEventListener('submit',e=>{
    e.preventDefault();if(!dirty)return;
    operation(async()=>{
      const theme=editable(form), uploads={};
      for(const [field,item] of Object.entries(previewLogos)){
        if(!item){uploads[field]=null;continue;}
        const bytes=new Uint8Array(await item.blob.arrayBuffer());
        let binary='';for(let i=0;i<bytes.length;i+=8192)binary+=String.fromCharCode(...bytes.subarray(i,i+8192));
        uploads[field]=btoa(binary);
      }
      await command({type:'graphics',theme,uploads});
      clearDraft();
    });
  });
}
if(transport.read)void poll();
const paintID=setInterval(render,100);
return {
  accept,
  clear(){state=undefined;last=0;surface.querySelector('.board').hidden=true;render();},
  stop(){closed=true;controller.abort();clearTimeout(pollID);clearInterval(paintID);for(const item of Object.values(previewLogos))if(item)URL.revokeObjectURL(item.url);}
};
}
