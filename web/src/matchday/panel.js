// Generated from MIT WhySignage SDK Matchday c2983871f4da50844256e15338edd6ddc7bf82c5. See import-pilot.mjs.
export function mountPanel(surface,transport){
const controller=new AbortController(), signal=controller.signal;
let closed=false,pollID;
const $=q=>surface.querySelector(q);
const el=(tag,c,txt)=>{const a=document.createElement(tag);if(c)a.className=c;if(txt)a.textContent=txt;return a;};
const isOperator=!!transport.command;
const board=$('.board'), health=$('#health');
const labels={basket:{normal:'QUARTO',periods:4,values:[1,2,3]},futsal:{normal:'TEMPO',periods:2,values:[1]},football:{normal:'TEMPO',periods:2,values:[1]},handball:{normal:'TEMPO',periods:2,values:[1]},rugby:{normal:'TEMPO',periods:2,values:[]},hockey:{normal:'PERIODO',periods:3,values:[1]},gridiron:{normal:'QUARTO',periods:4,values:[]},waterpolo:{normal:'TEMPO',periods:4,values:[1]}};
const fields=['layout','homeName','awayName','event','bg','fg','accent','homeColor','awayColor','sponsor','sponsorMode'];
const logoKeys=['homeLogo','awayLogo','sponsorLogo'];
const rallySport=s=>s==='tabletennis'||s==='badminton';
const racketSport=s=>s==='tennis'||s==='padel';
const history=el('div','set-history');
const diamond=el('div','diamond'), bagEls=[1,2,3].map(i=>el('span','bag bag-'+i));
diamond.append(...bagEls);diamond.setAttribute('role','img');
const eventLabel=el('div','event'),line=el('div','scoreline'),center=el('div','center'),sponsor=el('div','sponsor');
const sponsorText=el('span'),sponsorImg=el('img');sponsorImg.alt='';
const clock=el('div','clock'),period=el('div','period'),shot=el('div','shot');
clock.setAttribute('aria-label','Cronometro di gara');shot.setAttribute('aria-label','Cronometro di tiro');
const teams={};
for(const side of ['home','away']){
  const box=el('div','team '+side), head=el('div','team-name'),logo=el('img'),name=el('span'),score=el('div','score'),stat=el('div','stat');
  logo.alt='';head.append(logo,name);box.append(head,score,stat);teams[side]={box,logo,name,score,stat};
}
center.append(clock,period,shot,diamond,history);line.append(teams.home.box,center,teams.away.box);sponsor.append(sponsorImg,sponsorText);
board.append(eventLabel,line,sponsor);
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
function setText(node,s){s=String(s);if(node.textContent!==s)node.textContent=s;}
function announce(m,good=false){
  if(!isOperator)return;
  $('#notice').classList.toggle('ok',good);setText($('#notice'),m);
}
function displayURL(id){return id ? transport.logo?.(id) || '' : '';}
function render(){
  const connected=state&&performance.now()-last<timeout;
  health.classList.toggle('ready',!!connected);
  setText(health,connected?(isOperator?'● '+(token?'Regia pronta':'Tabellone connesso'):''):(state?'Segnale perso · ultimo dato':'Connessione alla regia…'));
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
  const isFootball=s.sport==='football',isHandball=s.sport==='handball';
  const isRugby=s.sport==='rugby',isHockey=s.sport==='hockey',isElapsed=isFootball||isRugby;
  const grid=s.grid,water=s.water;
  const timed=!r&&!vb&&!k&&!bb&&!rl;
  setText(eventLabel,t.event);
  clock.hidden=!timed;history.hidden=!(r||vb||k||bb||rl||s.rugby?.conversion||grid?.tryTeam||grid?.drive.team);diamond.hidden=!bb||!!bb.winner;shot.hidden=!(s.sport==='basket'||grid||water)||!!k;
  board.classList.toggle('racket',!!(r||vb||k||bb||rl));
  if(r){
    const sport=s.sport==='tennis'?'Tennis':'Padel';
    const mode=r.phase==='final'?'FINALE':r.call||(r.tie?`TIE-BREAK A ${r.tie}`:`SET ${r.history.length+1}`);
    setText(period,sport+' · '+mode+(r.phase==='break'?' · Pausa':''));
    setText(history,r.history.map(h=>h.matchTie?`[${h.tie.home}–${h.tie.away}]`:`${h.games.home}–${h.games.away}${h.tie?` (${h.tie.home}–${h.tie.away})`:''}`).join('  ·  '));
  } else if(vb){
    setText(period,'Pallavolo · '+(vb.winner?'FINALE':`SET ${vb.history.length+1} · A ${vb.target}`)+(vb.phase==='break'?' · Pausa':''));
    setText(history,vb.history.map(h=>h.home+'–'+h.away).join('  ·  '));
  } else if(rl){
    setText(period,(s.sport==='badminton'?'Badminton':'Tennis tavolo')+' · '+(rl.winner?'FINALE':`GAME ${rl.history.length+1} · A ${rl.target}`)+(rl.phase==='break'?' · Pausa':''));
    setText(history,rl.history.map(h=>h.home+'–'+h.away).join('  ·  '));
  } else if(bb){
    setText(period,bb.winner?'BASEBALL · FINALE':`INNING ${bb.inning} · ${bb.half==='top'?'ALTA':'BASSA'}`);
    for(let i=0;i<3;i++)bagEls[i].classList.toggle('occupied',bb.bases[i]);
    diamond.setAttribute('aria-label','Basi occupate: '+(bb.bases.map((occ,i)=>occ?i+1:null).filter(Boolean).join(', ')||'nessuna'));
    setText(history,bb.winner?`Vincitore: ${t[bb.winner+'Name']}`:`Ball ${bb.balls} · Strike ${bb.strikes} · Out ${bb.outs}`);
  } else if(k){
    setText(period,'Rigori · '+(k.winner?'FINALE':`Tiro: ${t[k.next+'Name']}`));
    const marks=arr=>arr.map(x=>x?'✓':'×').join(' ');
    setText(history,marks(k.home)+'  |  '+marks(k.away));
  } else {
    setText(clock,clockText(isElapsed?Math.floor((s.elapsedMs+(s.running?Math.min(elapsed,s.clockMs):0))/1000)*1000:ms));
    const spec=labels[s.sport];
    const phase=s.phase==='final'?' · FINALE':s.phase==='break'||(s.running&&ms<=0)?' · INTERVALLO':s.phase==='paused'?' · PAUSA':'';
    setText(period,(s.period>spec.periods?'SUPPL. '+(s.period-spec.periods):spec.normal+' '+s.period)+phase+(isFootball&&s.added?' · +'+s.added+'′':''));
    if(isRugby)setText(history,s.rugby.conversion?`Trasformazione · ${t[s.rugby.conversion+'Name']}`:'');
    if(grid){
      const d=grid.drive;
      setText(history,grid.tryTeam?`Try · ${t[grid.tryTeam+'Name']}`:d.team?`${d.down}° down · ${d.distance==='goal'?'Goal':d.distance+' yd'} · ${t[d.team+'Name']}`:'');
    }
    setText(shot,(grid?'PLAY ':water?'POSSESSO ':'TIRO ')+Math.max(0,Math.ceil((s.shotMs-(s.shotRunning?(grid?elapsed:Math.min(elapsed,s.clockMs)):0))/1000))+'″');
  }
  for(const side of ['home','away']){
    const b=teams[side], v=s[side];
    setText(b.name,t[side+'Name']);image(b.logo,pending(side+'Logo'));
    if(r){
      setText(b.score,r.phase==='final'?r.sets[side]:r.points[side]);
      setText(b.stat,r.phase==='final'?(r.winner===side?'Vincitore':'Set vinti'):`Game ${r.games[side]}  ·  Set ${r.sets[side]}`);
    }else if(vb){
      setText(b.score,vb.winner?vb.sets[side]:vb.points[side]);
      setText(b.stat,vb.winner?(vb.winner===side?'Vincitore':'Set vinti'):`Set ${vb.sets[side]} · Timeout ${vb.timeouts[side]}`);
    }else if(rl){
      setText(b.score,rl.winner?rl.games[side]:rl.points[side]);
      setText(b.stat,rl.winner?(rl.winner===side?'Vincitore':'Game vinti'):`Game ${rl.games[side]}`+(rl.server===side?' · Servizio':''));
    }else if(bb){
      setText(b.score,bb.runs[side]);
      setText(b.stat,bb.winner?(bb.winner===side?'Vincitore':''):(bb.batting===side?'In battuta':'In difesa'));
    }else if(k){
      setText(b.score,k[side].filter(Boolean).length);
      setText(b.stat,`Gol in partita: ${v.score}`+(k.winner===side?' · Vincitore':''));
    }else {
      setText(b.score,v.score);
      const activeMs=s.running?Math.min(elapsed,s.clockMs):0;
      const penalty=s.suspensions?s.suspensions[side].map(n=>n-activeMs).filter(n=>n>0).slice(0,3).map(clockText).join(' · '):'';
      const ice=isHockey?s.penalties[side].filter(p=>p.ms>activeMs).slice(0,4).map(p=>p.minutes+'′ '+clockText(p.ms-activeMs)).join(' · '):'';
      setText(b.stat,isFootball?`Gialli ${v.yellow} · Rossi ${v.red}`:
        isHandball?`Timeout ${v.timeouts}`+(penalty?' · 2′ '+penalty:''):
        isRugby?`Mete ${s.rugby.tries[side]} · Gialli ${v.yellow} · Rossi ${v.red}`+(penalty?' · 10′ '+penalty:''):
        isHockey?(ice?'Penalità '+ice:'Nessuna penalità'):
        water?(`Timeout ${v.timeouts}`+(penalty?' · Esclusione '+penalty:'')):
        grid?(`Timeout usati ${v.timeouts}`+(grid.drive.team===side?' · Possesso':'')):`Falli ${v.fouls}  ·  Timeout ${v.timeouts}`);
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
    surface.querySelectorAll('.shootout-only').forEach(e=>e.hidden=!(isFootball||water));
    surface.querySelectorAll('.elapsed-only').forEach(e=>e.hidden=!isElapsed);
    if(bb){
      const team=t[bb.batting+'Name'];
      const label=$('#batting-label');setText(label,bb.winner?'Partita terminata':'In battuta: '+team);
      surface.querySelectorAll('[data-action="base"]').forEach(b=>b.setAttribute('aria-pressed',String(bb.bases[Number(b.dataset.value)-1])));
    }
    const active=!!connected&&!!token&&!busy;
    surface.querySelectorAll('[data-action]').forEach(b=>{
      const a=b.dataset.action, live=r||vb||bb||rl?s.phase==='live':s.running&&ms>0;
      const shotOnly=a==='kick';
      b.disabled=!active||(a==='undo'&&!s.canUndo)||(live&&['next','edit-clock','final','new'].includes(a))||
        (s.phase==='final'&&!((r||vb||k||bb||rl?['new','undo']:['new']).includes(a)))||
        (a==='next'&&s.phase!=='break'&&ms>0)||(a==='period-end'&&!['live','paused'].includes(s.phase))||
        (a==='shootout'&&(s.phase!=='break'||!(water?[4]:[2,4]).includes(s.period)||s.home.score!==s.away.score))||
        (shotOnly&&(!kActive||k.next!==b.dataset.side))||(!!k&&!['kick','undo','new'].includes(a))||
        (a==='new'&&!!kActive)||(vb&&a==='timeouts'&&vb.timeouts[b.dataset.side]>=2)||
        (bb&&a==='ball'&&bb.balls>=4)||(bb&&a==='strike'&&bb.strikes>=3)||
        (isRugby&&a==='rugby-score'&&(b.dataset.value==='conversion'?s.rugby.conversion!==b.dataset.side:!!s.rugby.conversion))||
        (isRugby&&a==='rugby-no-conversion'&&s.rugby.conversion!==b.dataset.side)||
        (water&&a==='next'&&s.period>=4)||(water&&a==='water-release'&&!s.suspensions[b.dataset.side].some(p=>p>(s.running?Math.min(elapsed,s.clockMs):0)))||
        (grid&&a==='grid-drive'&&!!grid.tryTeam)||
        (grid&&a==='grid-score'&&(['extra','two','defensiveTwo'].includes(b.dataset.value)?(!grid.tryTeam||(b.dataset.value==='defensiveTwo'?grid.tryTeam===b.dataset.side:grid.tryTeam!==b.dataset.side)):!!grid.tryTeam))||
        (grid&&a==='grid-no-try'&&grid.tryTeam!==b.dataset.side)||
        (grid&&a==='toggle'&&!!grid.tryTeam)||
        (isHockey&&a==='ice-release'&&!s.penalties[b.dataset.side].some(p=>p.minutes===2&&p.ms>(s.running?Math.min(elapsed,s.clockMs):0)));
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
    if(side)b.dataset.side=side;if(value)b.dataset.value=value;return b;
  };
  function group(side){
    const box=el('section','ops'),h=el('h3');h.id='title-'+side;
    const points=el('div','actions points'),meta=el('div','actions meta');
    if(s.shootout){
      const a=button('kick','Segnato',side,1),b=button('kick','Sbagliato',side,2);
      a.setAttribute('aria-label','Rigore segnato '+(side==='home'?'casa':'ospiti'));
      b.setAttribute('aria-label','Rigore sbagliato '+(side==='home'?'casa':'ospiti'));points.append(a,b);
      box.append(h,points);return box;
    }
    if(s.baseball){box.append(h);return box;}
    if(s.sport==='rugby'){
      for(const [kind,text] of [['try','Meta +5'],['conversion','Trasf. +2'],['penaltyTry','Meta tecnica +7'],['penaltyGoal','Piazzato +3'],['drop','Drop +3']]){
        const b=button('rugby-score',text,side,kind);b.setAttribute('aria-label',text+' '+(side==='home'?'casa':'ospiti'));meta.append(b);
      }
      meta.append(button('rugby-no-conversion','Non riuscita',side),button('rugby-yellow','Giallo',side),button('red','Rosso',side,1));
      box.append(h,meta);return box;
    }
    if(s.grid){
      for(const [kind,text] of [['touchdown','TD +6'],['fieldGoal','Field goal +3'],['safety','Safety +2'],['extra','Extra +1'],['two','Try +2'],['defensiveTwo','Difesa +2']]){
        const b=button('grid-score',text,side,kind);b.setAttribute('aria-label',text+' '+(side==='home'?'casa':'ospiti'));meta.append(b);
      }
      meta.append(button('grid-no-try','Try fallito',side),button('timeouts','Timeout',side,1));
      box.append(h,meta);return box;
    }
    if(s.racket||s.volley||s.rally){
      const b=button('point','+ Punto',side);b.setAttribute('aria-label','Punto '+(side==='home'?'casa':'ospiti'));points.append(b);
      if(s.volley){meta.append(button('timeouts','Timeout',side,1));box.append(h,points,meta);}
      else box.append(h,points);
      return box;
    }
    for(const v of labels[s.sport].values){
      const b=button('score','+'+v,side,v);b.setAttribute('aria-label','+'+v+' '+(side==='home'?'casa':'ospiti'));points.append(b);
    }
    if(s.sport==='football')meta.append(button('yellow','Giallo',side,1),button('red','Rosso',side,1));
    else if(s.sport==='hockey')meta.append(button('ice-penalty','2 minuti',side,2),button('ice-penalty','5 minuti',side,5),button('ice-release','Chiudi minore',side));
    else if(s.water)meta.append(button('suspension',`Espulsione ${s.water.exclusion}″`,side,1),button('water-release','Rientro',side),button('timeouts','Timeout',side,1));
    else if(s.sport==='handball')meta.append(button('suspension','2 minuti',side,1),button('timeouts','Timeout',side,1));
    else meta.append(button('fouls','Fallo',side,1),button('timeouts','Timeout',side,1));
    box.append(h,points,meta);return box;
  }
  const timer=el('div','timer');
  timer.append(button('toggle','Avvia',null,null,'solid'),button('undo','↶ Annulla'));
  grid.append(group('home'),timer,group('away'));
  if(s.baseball){
    const ops=el('div','sport-actions'), title=el('strong');title.id='batting-label';
    ops.append(title,button('ball','Ball'),button('strike','Strike'),button('foul','Foul'),
      button('batter','Nuovo battitore'),button('out','Eliminato'),button('run','+ Punto'));
    const bases=el('div','sport-actions');bases.append(el('strong',null,'Occupazione basi'));
    for(let i=1;i<=3;i++)bases.append(button('base','Base '+i,null,i));
    grid.append(ops,bases);
  }
  if(s.sport==='basket'||s.water||s.grid){
    const a=el('div','shot-actions');
    if(s.sport==='basket')a.append(el('span',null,'Reset tiro'),button('shot','24″',null,24),button('shot','14″',null,14));
    if(s.water)a.append(el('span',null,'Possesso'),button('shot',s.water.full+'″',null,s.water.full),button('shot',s.water.short+'″',null,s.water.short),button('water-restart','Esclusione: mantieni o rialza'));
    if(s.grid){
      a.append(el('span',null,'Play clock'),button('grid-play','40″',null,40),button('grid-play','25″',null,25),button('grid-play','Azzera'));
      const drive=el('div','sport-actions');
      const select=(id,desc,options)=>{
        const label=el('label',null,desc), sel=el('select');sel.id=id;
        for(const [v,txt] of options){const opt=el('option',null,txt);opt.value=v;sel.append(opt);}
        label.append(sel);return label;
      };
      const d=el('input');d.id='grid-distance';d.type='number';d.min='1';d.max='99';d.placeholder='Vuoto = goal';d.value='10';
      const dl=el('label',null,'Yard da guadagnare');dl.append(d);
      drive.append(select('grid-team','Squadra in possesso',[['home','Casa'],['away','Ospiti']]),
        select('grid-down','Down',[1,2,3,4].map(v=>[v,String(v)])),dl,button('grid-drive','Applica down'));
      grid.append(drive);
    }
    grid.append(a);
  }
}
function accept(next){
  if(state&&next.rev<state.rev)return;
  state=next;last=performance.now();
  if(isOperator){
    setupControls(state);
    if(!dirty)themeToForm(state.theme);
    if(!graphicsReady){$('#sport').value=state.sport;syncSetup();if(state.racket){$('#best').value=state.racket.bestOf;$('#deuce').value=state.racket.deuce;$('#deciding').value=state.racket.deciding;}else if(state.volley)$('#best').value=state.volley.bestOf;else if(state.baseball)$('#innings').value=state.baseball.innings;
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
  try{await task();announce('Salvato',true);}catch(e){announce(e.message);}
  finally{busy=false;render();}
}
function syncSetup(){
  const sport=$('#sport').value,racket=racketSport(sport),vb=sport==='volleyball',bb=sport==='baseball',rl=rallySport(sport);
  $('#minutes-label').hidden=racket||vb||bb||rl;
  $('#innings-label').hidden=!bb;
  $('#best-label').hidden=!racket&&!vb&&sport!=='tabletennis';
  $('#rally-first-label').hidden=!rl;$('#badminton-target-label').hidden=sport!=='badminton';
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
    if(side)payload.side=side;if(value)payload.value=Number(value);
    if(action==='shot'||action==='grid-play')payload.seconds=Number(value||0);
    if(action==='grid-score')payload.kind=value;
    if(action==='grid-drive'){payload.side=$('#grid-team').value;payload.down=Number($('#grid-down').value);payload.distance=$('#grid-distance').value===''?'goal':Number($('#grid-distance').value);}
    if(action==='rugby-score')payload.kind=value;
    if(action==='ice-penalty')payload.minutes=Number(value);
    if(action==='base')payload.base=Number(value);
    if(action==='kick')payload.scored=value==='1';
    if(action==='added')payload.minutes=Number($('#added').value);
    if(action==='shootout'){
      if(!window.confirm('Iniziare la serie dei rigori?'))return;
      payload.side=$('#first-kick').value;
    }
    if(action==='edit-clock'){
      if(!$('#seconds').value){announce('Indica quanti secondi restano.');return;}
      payload.seconds=Number($('#seconds').value);
    }
    if(action==='next'&&state.period>=labels[state.sport].periods){
      if(!window.confirm('Iniziare un supplementare?'))return;payload.extra=true;
    }
    if(action==='new'||action==='final'){
      if(!window.confirm(action==='new'?'Iniziare una nuova partita e azzerare il risultato?':'Confermare la fine della partita?'))return;
      payload.confirm=true;
      if(action==='new'){
        payload.sport=$('#sport').value;
        if(racketSport(payload.sport)){payload.bestOf=Number($('#best').value);payload.deuce=$('#deuce').value;payload.deciding=$('#deciding').value;}
        else if(payload.sport==='volleyball')payload.bestOf=Number($('#best').value);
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
      if(f.size>5000000||!['image/png','image/jpeg','image/webp'].includes(f.type)){announce('Usa PNG, JPEG o WebP fino a 5 MB.');return;}
      try{
        const bitmap=await createImageBitmap(f);
        const scale=Math.min(1,360/Math.max(bitmap.width,bitmap.height));
        const canvas=el('canvas');canvas.width=Math.max(1,Math.round(bitmap.width*scale));canvas.height=Math.max(1,Math.round(bitmap.height*scale));
        canvas.getContext('2d').drawImage(bitmap,0,0,canvas.width,canvas.height);bitmap.close();
        const blob=await new Promise(resolve=>canvas.toBlob(resolve,'image/png'));
        if(closed)return;
        if(!blob||blob.size>250000){announce('Logo troppo ricco di dettagli. Usa un file più semplice.');return;}
        stage(key,{blob,url:URL.createObjectURL(blob)});
      }catch{announce('Il file non è un’immagine valida.');}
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
