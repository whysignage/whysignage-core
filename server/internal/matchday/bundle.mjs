import {execFileSync} from 'node:child_process';
import {writeFileSync} from 'node:fs';
const expected='af154ab0a7d7cad56b2c0d6d7117812d9e94ed43';
const source=process.argv[2];
if(!source)throw Error('Use: node bundle.mjs /path/to/whysignage-sdk');
const names=['baseball','field-sports','football','volleyball','racket','rally','gridiron','match'];
const modules=Object.create(null);
for(const id of names){
  let s=execFileSync('git',['-C',source,'show',expected+':examples/matchday/'+id+'.mjs'],{encoding:'utf8'});
  const exports=[];
  s=s.replace(/^import (\{[^\n]+?\}) from '\.\/([a-z-]+)\.mjs';\n/gm,(_m,list,from)=>{
    if(!names.includes(from))throw Error('Unknown dependency: '+from);
    return 'const '+list+'=m['+JSON.stringify(from)+'];\n';
  }).replace(/^export (?:function|const) ([A-Za-z][A-Za-z0-9_]*)/gm,(m,name)=>{
    exports.push(name);
    return m.slice(7);
  }).replace(/^export \{ (\w+) \};\n/gm,(_m,name)=>{exports.push(name);return '';});
  if(/^(?:import|export)\b/m.test(s))throw Error('Unexpected module syntax '+id);
  modules[id]='m['+JSON.stringify(id)+']=(()=>{\n'+s+'\nreturn {'+exports.join(',')+'};\n})();\n';
}
const header='// Generated from MIT WhySignage SDK Matchday at '+expected+'.\n// Do not edit by hand; see bundle.mjs.\n';
const body="(() => {\n'use strict';\nconst m=Object.create(null);\nconst structuredClone=(value)=>JSON.parse(JSON.stringify(value));\n"+Object.values(modules).join('')+"\nreturn (op, state, command, now) => {\n  try {\n    const api=m.match;\n    const game=state ? JSON.parse(state) : api.fresh();\n    if(op==='graphics') {\n      const g=JSON.parse(command);\n      let next=api.transition(game,{type:'theme',theme:g.theme},now);\n      for(const field of Object.keys(g.logos))next=api.transition(next,{type:'logo',field,id:g.logos[field]},now);\n      next.rev=game.rev+1;\n      return JSON.stringify({value:next});\n    }\n    return JSON.stringify({value:op==='transition' ? api.transition(game,JSON.parse(command),now) : op==='view' ? api.visual(game,now) : game});\n  } catch(e) {\n    if(e instanceof m.match.Invalid) return JSON.stringify({invalid:e.message});\n    throw e;\n  }\n};\n})();\n";
writeFileSync(new URL('./rules.generated.js',import.meta.url),header+body);
