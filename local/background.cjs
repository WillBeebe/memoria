'use strict'
// Exploratory null control. With no actual changes, how often does the
// maximum request anywhere reach the cap? Keep latent draws budget-blind.
const assert=require('node:assert/strict')
const {core}=require('./graph.cjs')
const {schedule}=require('./serve.cjs')
const {tree}=require('./scale.cjs')
const {policies}=require('./run.cjs')
const {random}=require('../links/world.cjs')
function background(n,id,warm=64,rounds=192){
  const cfg=policies[id], edges=tree(n)
  const s=core(n,edges,cfg).checkpoint()
  s.tick=256
  s.streak.fill(128)
  const g=core(n,edges,cfg,s)
  const latent=new Uint8Array(n),grades=new Uint8Array(n),words=new Uint32Array(n*4)
  const draw=random(310000)
  const seen=new Uint8Array(n)
  let packed=0,batches=0
  function dispatch(q,ids){
    for(let j=0;j<ids.length;j++){
      const i=ids[j]
      if(seen[i]||g.demand[i]!==q||(i>>>8)!==(ids[0]>>>8)) throw Error('bad batch')
      seen[i]=q
    }
  }
  let signs=0,raised=0,peakRaised=0,cap=0,indices=0,on=0,groups=0,groupCost=0
  for(let t=0;t<warm+rounds;t++){
    g.plan()
    let extra=0,max=0,block=0
    for(let i=0;i<n;i++){
      if(!t) latent[i]=draw(2)
      else if(!draw(24)) latent[i]^=1
      const zero=draw(100),one=draw(100)
      grades[i]=(g.pick[i]?one:zero)<(latent[i]===g.pick[i]?70:40)
      const q=g.demand[i]
      for(let j=0;j<128;j+=32){
        // Independent hidden groups make each sign an independent fair bit.
        const bits=draw(4294967296)
        if(j<q) words[g.offsets[i]+(j>>5)]=bits&(0xffffffff>>>Math.max(0,32+j-q))
      }
      if(t<warm) continue
      assert(q>=cfg.low&&q<=cfg.peak)
      signs+=q
      extra+=Number(q>cfg.low)
      max=Math.max(max,q)
      block=Math.max(block,q)
      // Charge all fixed batches, including the final incomplete batch.
      if((i+1)%8===0||i===n-1){groupCost+=block;groups++;block=0}
    }
    if(t>=warm){
      for(let k=0;k<edges.length;k++) on+=g.linked[k]
      seen.fill(0)
      const batch=schedule(g.demand,dispatch)
      if(seen.includes(0)) throw Error('unscheduled request')
      packed+=batch.work
      batches+=batch.batches
      raised+=extra
      peakRaised=Math.max(peakRaised,extra)
      indices+=max
      cap+=Number(max===cfg.peak)
    }
    g.apply(grades,words)
  }
  return {n,id,warm,rounds,raised,peakRaised,cap,indices,on,signs,groups,groupCost,packed,batches}
}
if(require.main===module){
  const results=[]
  for(const n of [1023,16383,262143]) for(const id of ['local','noisy'])
    results.push(background(n,id))
  console.log(JSON.stringify(results,null,2))
}
module.exports={background}
