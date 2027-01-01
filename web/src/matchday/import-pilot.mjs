import {execFileSync} from 'node:child_process';
import {writeFileSync} from 'node:fs';
const sha='af154ab0a7d7cad56b2c0d6d7117812d9e94ed43';
const source=process.argv[2];
if(!source)throw Error('Use: node import-pilot.mjs /path/to/whysignage-sdk');
const read=f=>execFileSync('git',['-C',source,'show',sha+':examples/matchday/public/'+f],{encoding:'utf8'});
const write=(f,data)=>writeFileSync(new URL(f,import.meta.url),data);
const operator=read('operator.html').split('<body class="operator">')[1].split('</body>')[0]
  .replace(/<form id="auth"[^]*?<\/form>/,'')
  .replace(/<a[^>]*href="\/display"[^>]*>[^<]*<\/a>/g,'')
  .replace(/href="#controls"/g,'href="#controls" data-focus="controls"')
  .replace(/href="#graphics"/g,'href="#graphics" data-focus="graphics"');
write('./operator.html',operator);
write('./matchday.css',read('style.css').replaceAll(':root',':host'));
let code=read('ui.js').replace(/^'use strict';\n/,'')
  .replace('const $=q=>document.querySelector(q);','const $=q=>surface.querySelector(q);')
  .replace("const isOperator=document.body.classList.contains('operator');","const isOperator=!!transport.command;")
  .replaceAll('document.querySelectorAll(', 'surface.querySelectorAll(')
  .replace("token=''","token=true")
  .replace("function displayURL(id){return id?'/logo/'+encodeURIComponent(id):'';}","function displayURL(id){return id ? transport.logo?.(id) || '' : '';}")
  .replace(/async function requestState\(\)\{[^]*?async function operation/, `async function requestState(){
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
async function operation`)
  .replace(/  document.addEventListener\('submit',[^]*?  document.addEventListener\('click',e=>\{/, `  surface.addEventListener('submit',e=>e.preventDefault(),{signal});
  surface.addEventListener('click',e=>{
    const jump=e.target.closest('[data-focus]');
    if(jump){e.preventDefault();surface.getElementById(jump.dataset.focus)?.scrollIntoView({block:'nearest'});return;}`)
  .replace("  });\n  $('#sport').addEventListener","  },{signal});\n  $('#sport').addEventListener")
  .replace("if(!blob||blob.size>250000)","if(closed)return;\n        if(!blob||blob.size>250000)")
  .replace(/\npoll\(\);\nsetInterval\(render,100\);\s*$/,`\nif(transport.read)void poll();
const paintID=setInterval(render,100);
return {
  accept,
  clear(){state=undefined;last=0;surface.querySelector('.board').hidden=true;render();},
  stop(){closed=true;controller.abort();clearTimeout(pollID);clearInterval(paintID);for(const item of Object.values(previewLogos))if(item)URL.revokeObjectURL(item.url);}
};`)
  .replace("  const s=state;","  board.hidden=false;\n  const s=state;");
if(/fetch\(|#auth|\/command'/.test(code)||!code.includes('return {\n  accept,'))throw Error('Unexpected pilot source shape.');
// Keep the localized panel intact when refreshing the upstream baseline.
write('./panel.upstream.js',`// Generated from MIT WhySignage SDK Matchday ${sha}. See import-pilot.mjs.\nexport function mountPanel(surface,transport){\nconst controller=new AbortController(), signal=controller.signal;\nlet closed=false,pollID;\n${code}\n}\n`);
