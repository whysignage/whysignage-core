// The public mobile URL never includes group identifiers or controller credentials.
function screenGroup(cfg) {
  const url='/api/v1/public/screen-groups/'+encodeURIComponent(cfg.group)
  async function send(options){
    const controller=new AbortController()
    const timer=setTimeout(()=>controller.abort(),7000)
    try{
      const response=await fetch(url,{cache:'no-store',credentials:'omit',redirect:'error',signal:controller.signal,...options})
      if(!response.ok)throw Error('Gruppo non disponibile')
      if(response.status!==204)return await response.json()
    }finally{clearTimeout(timer)}
  }
  return {
    read:()=>send({}),
    write:(route,destination)=>{
      if(!cfg.writer||cfg.panel!==1||location.search.includes('preview=1'))throw Error('Solo lettura')
      return send({method:'POST',headers:{'Content-Type':'application/json','X-Screen-Writer':cfg.writer},
        body:JSON.stringify({route,destination})})
    }
  }
}

async function buildingScreen(cfg,root,offline){
  const group=screenGroup(cfg)
  const id=encodeURIComponent(cfg.site)
  const path='/wayfinder/pwa/'+id
  const get=async(url,options)=>{
    const res=await fetch(url,{cache:'no-store',credentials:'omit',signal:AbortSignal.timeout(9000),...options})
    if(!res.ok)throw Error()
    return res.json()
  }
  const building=await get('/api/v1/public/wayfinder/'+id)
  const start=building.nodes.find(n=>n.id===cfg.originNode)
  if(!start||!building.pois?.length)throw Error()
  const nodes=new Map(building.nodes.map(n=>[n.id,n]))
  const panel=document.createElement('section')
  panel.className='building view-'+cfg.panel
  if(/^#[0-9a-f]{6}$/i.test(cfg.accent))panel.style.setProperty('--highlight',cfg.accent)
  root.replaceChildren(panel)
  function add(tag,text,parent=panel){
    const el=document.createElement(tag)
    if(text!=null)el.textContent=text
    parent.append(el)
    return el
  }
  function mobile(poi){
    const params=new URLSearchParams({from:start.id,to:poi.node_id,accessible:String(cfg.accessible!==false)})
    const code=qrcode(0,'M')
    code.addData(location.origin+path+'?'+params)
    code.make()
    const img=add('img')
    img.alt='Percorso sul telefono'
    img.src=code.createDataURL(6,24)
    add('small','Inquadra per continuare sul telefono')
  }
  function map(route){
    const host=add('div')
    host.className='plan'
    const floors=route.floors_traversed?.length?route.floors_traversed:[start.floor_id]
    for(const fid of floors){
      const f=building.floors.find(f=>f.id===fid)
      const frame=add('figure',null,host)
      const ns='http://www.w3.org/2000/svg'
      const svg=document.createElementNS(ns,'svg')
      svg.setAttribute('viewBox',[0,0,f.width_m,f.height_m].join(' '))
      frame.append(svg)
      function draw(tag,attrs){
        const el=document.createElementNS(ns,tag)
        for(const [k,v] of Object.entries(attrs))el.setAttribute(k,v)
        svg.append(el)
        return el
      }
      if(f.svg_data){
        const src=f.svg_data.startsWith('data:image/')?f.svg_data:'data:image/svg+xml;charset=utf-8,'+encodeURIComponent(f.svg_data)
        draw('image',{width:f.width_m,height:f.height_m,href:src})
      }
      const size=Math.min(f.width_m,f.height_m)/65
      const points=route.node_ids.map(k=>nodes.get(k))
      points.forEach((p,i)=>{
        if(p.floor_id!==fid)return
        const prev=points[i-1]
        if(prev?.floor_id===fid){
          const line={x1:prev.x,y1:prev.y,x2:p.x,y2:p.y,'stroke-linecap':'round'}
          draw('line',{...line,stroke:'white','stroke-width':size*1.6})
          draw('line',{...line,stroke:'#e02638','stroke-width':size})
        }
      })
      for(const [p,fill] of [[points[0],'#1261eb'],[points.at(-1),'#e02638']]){
        if(p.floor_id===fid)draw('circle',{cx:p.x,cy:p.y,r:size*1.55,fill,stroke:'white','stroke-width':size*.45})
      }
      add('figcaption',f.label,frame)
    }
  }
  let last,writing=false
  async function update(){
    try{
      const state=await group.read()
      const i=state.destination?building.pois.findIndex(p=>p.id===state.destination):0
      const poi=building.pois[i]
      if(!poi)throw Error()
      if(last===i)return
      let route
      try{
        route=await get(path+'/route',{method:'POST',headers:{'Content-Type':'application/json'},
          body:JSON.stringify({from_node_id:start.id,to_node_id:poi.node_id,locale:'it',accessible_only:cfg.accessible!==false})})
      }catch{if(cfg.panel!==1)throw Error()}
      panel.replaceChildren()
      add('small',building.name+' · '+(start.label||start.id))
      add('h1',cfg.panel===1?'Dove vai?':poi.name)
      if(cfg.panel===1){
        const choices=add('nav')
        building.pois.forEach((p,n)=>{
          const btn=add('button',p.name,choices)
          btn.setAttribute('aria-pressed',String(n===i))
          btn.onclick=async()=>{
            if(writing)return
            writing=true
            try{await group.write(n,p.id)}
            catch{last=null;offline('Scelta non inviata')}
            finally{writing=false}
          }
        })
      }else if(cfg.panel===2)map(route)
      else{
        add('strong',Math.round(route.total_distance_m)+' m')
        const list=add('ol')
        for(const step of route.steps||[])add('li',step.instruction,list)
      }
      if(cfg.panel!==2&&route)mobile(poi)
      if(!route)add('small','Percorso non disponibile. Scegli un’altra destinazione.')
      document.body.classList.remove('wait')
      document.querySelector('output').hidden=true
      panel.dataset.destination=poi.id
      last=route?i:null
    }catch{last=null;offline('Percorso non disponibile')}
    finally{setTimeout(update,800)}
  }
  update()
}
