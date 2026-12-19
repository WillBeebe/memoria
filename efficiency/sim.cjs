'use strict'
const assert=require('node:assert/strict')
const {reader,restore}=require('../recall/reader.cjs')
const {world,rounds}=require('../links/world.cjs')
const {scenarios}=require('../recall/world.cjs')
const {pop,simulate}=require('../links/simulate.cjs')
const {config}=require('../links/reader.cjs')
const {measure}=require('../recall/measures.cjs')
const {audit}=require('../links/audit.cjs')

const fixed=peers=>({peers,high:16384,continuous:true,gated:true})
const variable=(peers,peak,opening)=>({...fixed(peers),burst:{peak,opening}})
function worlds(seed,names) {
  const cases=names.map(name=>scenarios(seed,name)), first=cases[0], split=first.periods[1].end
  assert.equal(names[0],'return')
  for(let i=1;i<names.length;i++){
    const w=cases[i], n=split+(names[i]==='echo'?19:0)
    assert.equal(w.periods[1].end,split)
    for(let j=0;j<2;j++) assert.deepEqual(w.potential[j].subarray(0,n),first.potential[j].subarray(0,n))
    assert.deepEqual(w.signals[128].subarray(0,32*n),first.signals[128].subarray(0,32*n))
  }
  const base=simulate(first.potential,'live',config)
  audit(first.potential,'live',config,base)
  return {names,cases,split,base}
}

// Do not pass the 128-task tape to the reader. Mask the unused bits of
// each last word, including when fewer than 32 tasks were bought.
function prefix(source,t,count,out) {
  const width=Math.ceil(count/32), rem=count%32
  for(let i=0;i<8;i++){
    for(let j=0;j<width;j++) out[i*width+j]=source[t*32+i*4+j]
    if(rem) out[(i+1)*width-1]&=2**rem-1
  }
  return out
}
function histories({names,cases,split,base},policy,inspect){
  const masks=new Uint32Array(rounds), slow=new Uint32Array(rounds)
  const choices=new Uint8Array(rounds), grades=new Uint8Array(rounds), bought=new Uint8Array(rounds)
  const batch=[]
  for(const n of [policy.peers,policy.burst?.peak].filter(Boolean)) batch[n]=new Uint32Array(8*Math.ceil(n/32))
  function play(r,w,start,end){
    for(let t=start;t<end;t++){
      const u=r.decide(), n=u.peers??policy.peers
      bought[t]=n
      masks[t]=u.links
      slow[t]=u.slow
      choices[t]=u.choices
      grades[t]=(w.potential[0][t]&~u.choices)|(w.potential[1][t]&u.choices)
      r.resolve(u,grades[t],prefix(w.signals[128],t,n,batch[n]))
    }
  }
  // Branch the already resolved prefix. All suffixes run the same API.
  const agent=reader(policy)
  play(agent,cases[0],0,split)
  const s=agent.snapshot(), result={}
  let twin
  for(let i=0;i<names.length;i++){
    const w=cases[i], name=names[i]
    play(restore(s),w,split,rounds)
    const hits=grades.reduce((a,g)=>a+pop(g),0)
    const data={choices,masks,slow,grades,hits,bought}
    if(name==='return') twin=[choices,masks,bought].map(a=>a.slice(split,split+20))
    if(name==='echo') [choices,masks,bought].forEach((a,k)=>assert.deepEqual(a.subarray(split,split+20),twin[k]))
    if(inspect) inspect(w,data,name)
    const m=result[name]=measure(w,data,base)
    m.tasks=0
    m.earlyTasks=0
    m.max=0
    m.boosted=0
    for(let t=0;t<rounds;t++){
      m.tasks+=bought[t]
      if(t>=split && t<split+19) m.earlyTasks+=bought[t]
      if(bought[t]>m.max) m.max=bought[t]
      if(bought[t]>policy.peers) m.boosted++
    }
  }
  return result
}
module.exports={fixed,variable,worlds,prefix,histories}
