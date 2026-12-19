// Reconstruct from the public seed and training counts. Do not load the
// simulator, production reader, compiler output or development sweep.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {scenario,replay}=require('../renewal/audit.cjs')
const {verification}=require('../intrinsic/audit.cjs')
const {observer,delays}=require('../targeting/audit.cjs')
const bank=require('./results/model.json')
const pop=Array.from({length:256},(_,i)=>i.toString(2).split('1').length-1)
const sum=xs=>xs.reduce((s,x)=>s+x,0)
const pulse=bank.R.events.map((r,i)=>{
  const ratio=(r+8)*(96+sum(bank.U.events))/((bank.U.events[i]+8)*(96+sum(bank.R.events)))
  return Math.round(1e3*Math.log(ratio))
})
function trained([n,h,q]){
  if(n<64)return 0
  const error=Math.sqrt((q-h*h/n)*n/(n-1))
  return Math.round(1e6*(h-error)/(n+128))
}
const R=bank.R.cells.map(trained),U=bank.U.cells.map(trained)

function calendar(seed,path){
  const env=scenario(seed)
  const bytes=createHash('shake256',{outputLength:256}).update('memoria-pattern-v1/'+seed).digest()
  const offsets=[]
  for(let k=32;offsets.length<2;k+=2){
    const value=bytes[k]*256+bytes[k+1]
    if(value<64800)offsets.push(value%800)
  }
  const bounds=path.length===1?[64,10064]:[64,2864+offsets[0],6464+offsets[1],10064]
  const on=Array(8).fill(false)
  env.events.forEach((e,i)=>{
    const key=path[bounds.filter(t=>t<=e.t).length-1]
    e.slots={}
    e.pair.forEach((d,k)=>{
      on[d]=!on[d]
      let id=bytes[i*2+k]&3
      if(key==='R')id=env.roles.findIndex((role,j)=>role===3&&(j>>2)===d)%4
      e.slots[d]=on[d]?id:-1
    })
    assert.deepEqual(e.state,on)
  })
  return {env,bounds}
}

function independent(method,{keep,period,floor,topics,scale=1000,reset=0},weights){
  const seen=new Uint32Array(32),hits=new Uint32Array(32),history=new Uint32Array(32)
  const early=new Uint8Array(32),block=new Uint8Array(32),mode=new Uint8Array(32)
  const rival=id=>mode.subarray(id&~3,(id&~3)+4).some((x,j)=>x&&j!==(id&3))
  const group=topics??Array(8).fill(0)
  const belief=new Int32Array(8),mix=new Uint16Array(8)
  let selected=-1,left=0,tick=0
  function checkWeight(t){
    for(let d=0;d<(topics?8:1);d++){
      const v=Math.round(belief[group[d]]*scale/1000)
      const w=method==='fixedR'?2000:method==='fixedU'?0:method==='fixedHalf'?1000:
        Math.max(0,Math.min(2000,v+1000))
      assert.equal(weights[topics?8*t+d:t],w)
      mix[d]=w
    }
  }
  function pick(t,bits,stamp,ready,leader,interrupted){
    checkWeight(t)
    if(interrupted)selected=-1
    if(interrupted||selected!==-1||(t-160)%period)return selected
    let best=floor*2000
    for(let id=0;id<32;id++){
      const d=id>>2,age=t-stamp[id],top=d*4+leader[d]
      if(top===id||age<32||t<ready[d])continue
      const h=history[top]
      const strength=pop[h&255]+pop[h>>>8&255]+pop[h>>>16&255]+pop[h>>>24]
      const rate=(hits[id]+2)/(seen[id]+4)
      const group=mode[id]?3:rate>=0.66?2:rival(id)?4:Number(rate>=0.46)
      const cell=24*group+8*((strength>=22)+(strength>=28))+4*(pop[bits[id]]>=4)+
        (age>=64)+(age>=128)+(age>=256)
      const w=mix[topics?d:0]
      const v=R[cell]*w+U[cell]*(2000-w)
      if(v>best||v===best&&selected>=0&&stamp[id]<stamp[selected]){
        selected=id
        best=v
        left=8
      }
    }
    return selected
  }
  function grade(id,hit,bits){
    if(!(id>>2)&&tick<160)checkWeight(tick)
    hits[id]+=hit
    if(++seen[id]<=16)early[id]+=hit
    history[id]=history[id]<<1|hit
    block[id]+=hit
    if(!(seen[id]&63)){
      if(block[id]>=59&&mode[id]!==2){
        const k=4*((early[id]>7)+(early[id]>10))+2*rival(id)+mode[id]
        const g=group[id>>2]
        belief[g]=Math.max(-4000,Math.min(4000,belief[g]+pulse[k]))
        mode[id]=2
      }else if(block[id]<=52&&mode[id])mode[id]=1
      block[id]=0
    }
    if(reset&&mode[id]===2&&pop[bits[id]]<=reset)mode[id]=1
    if((id>>2)===7&&++tick%64===0)
      for(let i=0;i<8;i++)belief[i]=Math.round(belief[i]*keep/1000)
    if(id===selected){
      const first=id&~3
      let best=first
      for(let i=first+1;i<first+4;i++)if(pop[bits[i]]>pop[bits[best]])best=i
      if(--left===0||best===id||!hit)selected=-1
    }
  }
  return {pick,grade}
}
function audit(env,method,options,{log,weights},ref){
  assert.equal(log.length,80512)
  assert(log.subarray(0,1280).equals(ref.subarray(0,1280)))
  const extra=method==='alarm'?null:method==='lifelong'?verification(method):
    method==='targeted'?observer(method,{gate:4,period:8,minimum:60000}):
    independent(method,options,weights)
  const {hits,probes}=replay(env,'adaptive',method,log,new Int8Array(9904),extra)
  const rows=delays(env,ref,log).filter(r=>r[0])
  return {hits,probes,cases:rows.length,contacts:rows.filter(r=>r[1]<128).length,
    adopted:rows.filter(r=>r[2]<128).length}
}
module.exports={calendar,audit}
