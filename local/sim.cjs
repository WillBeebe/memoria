'use strict'
const assert=require('node:assert/strict')
const {pairs,rounds}=require('../links/world.cjs')
const {measure}=require('../recall/measures.cjs')
const {pop}=require('../links/simulate.cjs')
const {core}=require('./graph.cjs')

function bits(a){
  let mask=0
  for(let i=0;i<a.length;i++) mask|=a[i]<<i
  return mask
}
function localHistories({names,cases,split,base},policy,inspect){
  const masks=new Uint32Array(rounds),slow=new Uint32Array(rounds)
  const choices=new Uint8Array(rounds),grades=new Uint8Array(rounds)
  const width=new Uint8Array(rounds),signs=new Uint16Array(rounds)
  const awake=new Uint8Array(rounds),alerts=new Uint8Array(rounds)
  const asks=new Uint8Array(rounds*8),probes=new Uint32Array(rounds)
  const data={masks,slow,choices,grades,width,signs,awake,alerts,asks,probes}
  const selected=new Uint8Array(8), words=new Uint32Array(32)
  function play(g,w,from,to){
    const tape=w.signals[128], [a,b]=w.potential
    for(let t=from;t<to;t++){
      g.plan()
      const u=choices[t]=bits(g.pick)
      slow[t]=bits(g.slow)
      masks[t]=bits(g.linked)
      const v=grades[t]=(a[t]&~u)|(b[t]&u)
      let peak=0,count=0,raised=0,mask=0
      for(let i=0;i<8;i++){
        selected[i]=v>>i&1
        const n=g.demand[i]
        asks[t*8+i]=n
        peak=Math.max(peak,n)
        count+=n
        if(n>g.cfg.low) raised++
        for(let j=0;j<n;j+=32){
          const x=tape[32*t+4*i+(j>>5)]
          words[g.offsets[i]+(j>>5)]=x>>>0 & (0xffffffff>>>Math.max(0,32+j-n))
        }
      }
      for(let k=0;k<28;k++) if(g.budget[k]>g.cfg.low) mask|=1<<k
      probes[t]=mask
      alerts[t]=pop(mask)
      width[t]=peak
      signs[t]=count
      awake[t]=raised
      g.apply(selected,words)
    }
  }
  const first=core(8,pairs,policy)
  play(first,cases[0],0,split)
  const prefix=first.checkpoint(), results={}
  let twin
  for(let i=0;i<names.length;i++){
    const w=cases[i], name=names[i]
    play(core(8,pairs,policy,prefix),w,split,rounds)
    data.hits=grades.reduce((s,x)=>s+pop(x),0)
    if(name==='return') twin=[masks,choices,probes,width,signs].map(a=>a.slice(split,split+20))
    if(name==='echo') [masks,choices,probes,width,signs].forEach((a,k)=>assert.deepEqual(a.subarray(split,split+20),twin[k]))
    if(inspect) inspect(w,data,name)
    const r=results[name]=measure(w,data,base)
    Object.assign(r,{tasks:0,max:0,earlyTasks:0,signs:0,earlySigns:0,all:0,any:0,endpoints:0,
      alerts:0,earlyAll:0,earlyAwake:0,lateTasks:0,lateSigns:0})
    for(let t=0;t<rounds;t++){
      r.tasks+=width[t]
      r.max=Math.max(r.max,width[t])
      r.signs+=signs[t]
      r.all+=Number(awake[t]===8)
      r.any+=Number(awake[t]>0)
      r.endpoints+=awake[t]
      r.alerts+=alerts[t]
      if(t>=split && t<split+19){
        r.earlyTasks+=width[t]
        r.earlySigns+=signs[t]
        r.earlyAwake+=awake[t]
        r.earlyAll+=Number(awake[t]===8)
      }
      if(t>=9000){r.lateTasks+=width[t];r.lateSigns+=signs[t]}
    }
  }
  return results
}
module.exports={localHistories}
