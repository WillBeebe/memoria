'use strict'
// Always render complete local maps. No correct route, teacher confidence or answer key here.
const {tables}=require('./library.cjs')
const {dir,save,load,encode,states,chat}=require('./design.cjs')
const {sha}=require('../handoff/reader.cjs')
const maps=tables(dir),orders=load('orders.json')
const jobs=new Map()
function question(text){
  const message=chat(text)
  const id=sha(message).slice(0,20)
  if(jobs.has(id)&&jobs.get(id)!==message)throw Error('prompt collision')
  jobs.set(id,message)
  return id
}
const letters=['123','PQR','XYZ','ABC']
function table(b,s,v,output=letters[s+1]){
  return orders[3*b+s].map(i=>letters[s][i]+' -> '+output[maps[s][b][v][i]]).join(', ')
}
const local=[]
for(let b=0;b<16;b++)for(const s of states)for(const v of states)for(const i of states){
  const text='Apply this map.\n'+table(b,s,v,'ABC')+'\nInput: '+letters[s][i]+'. What is the output? Answer only A, B or C.'
  local.push(question(text))
}
const cases=[]
for(const h of [2,3])for(let b=0;b<16;b++)for(let id=0;id<3**h;id++)for(const start of states){
  const choices=Array.from({length:h},(_,j)=>Math.floor(id/(3**j))%3)
  const lines=choices.map((v,j)=>'Stage '+(j+1)+': '+table(b,3-h+j,v))
  function render(rows){
    return question('Follow the maps in stage number order.\n'+rows.join('\n')+'\nStart at '+letters[3-h][start]+'. Where do you end after stage '+h+'? Answer only A, B or C.')
  }
  const hidden=lines.map((_,j)=>'Stage '+(j+1)+': unknown')
  cases.push({h,b,choices,start,full:render(lines),reverse:render(lines.slice().reverse()),
    bare:render(hidden),omit:lines.map((_,i)=>render(lines.map((t,j)=>j===i?hidden[j]:t)))})
}
save('index.json',JSON.stringify({local,cases}))
// Sort by content digest so adjacent questions in a batch need not share a route.
save('student.in',encode([...jobs].sort(([a],[b])=>a<b?-1:1)))
console.log(cases.length,'paths,',jobs.size,'unique model inputs')
