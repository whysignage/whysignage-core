function drawBoard(panel,spec,cfg,source,connected){
  if(!Array.isArray(source.rows)||!source.date)throw Error('Missing rows')
  const id=cfg.id, region=cfg.area||Object.keys(spec.regions)[0]
  const accent=/^#[0-9a-f]{6}$/i.test(cfg.accent)?cfg.accent:spec.color
  panel.style.setProperty('--tone',accent)
  panel.querySelector('header span').textContent=spec.regions[region]
  panel.querySelector('h1').textContent=cfg.heading||spec.title
  panel.querySelector('time').textContent=connected?source.date:'ESEMPIO'
  const footer=panel.querySelector('footer')
  footer.textContent=spec.credit
  if(id==='jobs'||id==='population'){
    const code=id==='jobs'?'une_rt_m':'demo_pjan'
    footer.append(' · https://ec.europa.eu/eurostat/databrowser/view/'+code+'/default/table')
  }
  if(id==='sun')footer.append(' · creativecommons.org/licenses/by/4.0/ · orari convertiti')
  const body=panel.querySelector('section')
  const rows=source.rows.slice(0,6)
  body.replaceChildren()
  function element(tag,parent,text){
    const e=document.createElement(tag)
    if(text!=null)e.textContent=String(text).slice(0,90)
    parent.append(e)
    return e
  }
  if(!rows.length){
    element('p',body,'Nessun dato nel periodo')
    return
  }
  if(id==='sun'){
    const arc=element('div',body)
    arc.className='sun-arc'
    element('i',arc)
  }
  const maximum=Math.max(1,...rows.map(row=>Number(row[1])||0))
  rows.forEach(([label,value],i)=>{
    const row=element('article',body)
    if(id==='sun'){
      element('span',row,({sunrise:'Alba',solarnoon:'Mezzogiorno solare',sunset:'Tramonto'})[label])
      element('strong',row,value)
    }else if(id==='population'||id==='jobs'){
      element('span',row,label)
      element('i',row).style.width=Math.min(100,100*Number(value)/maximum)+'%'
      element('strong',row,Number(value).toLocaleString('it-IT')+(id==='jobs'?' %':''))
    }else{
      element('span',row,label)
      element('strong',row,id==='holidays'?String(value).split('-').reverse().join(' / '):value)
    }
  })
}
