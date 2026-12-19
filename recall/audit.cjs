'use strict'
const {audit} = require('../links/audit.cjs')
const {config} = require('../links/reader.cjs')

// Scalar reference using probabilities rather than integer percentages.
// No generated Fari or knowledge of the hidden groups and switch dates.
function verify({potential,signals},policy,path) {
  audit(potential,'live',config,path,path.slow)
  if(!policy) return
  const {peers:quiet,high,gated,continuous,burst}=policy
  const {choices,grades,masks,slow}=path
  const forecast=new Float64Array(36).fill(.5), run=new Uint8Array(28)
  const score=new Float64Array(28).fill(1), p1=new Float64Array(8)
  const p0=new Float64Array(8), marginal=new Float64Array(8)
  const factors={}
  for(const q of [quiet,burst?.peak??quiet])
    factors[q]=Array.from({length:q+1},(_,n)=>1.09**n*.91**(q-n))
  const width=path.bought ? 4 : quiet/32
  const signs=signals[width*32]
  let drift=0, until=0
  let fast=0, archive=0
  for(let t=0;t<masks.length;t++){
    const boosting=t<until
    const peers=boosting ? burst.peak : quiet
    if(path.bought && (path.bought[t]!==peers || peers>(burst?.peak??quiet)))
      throw Error('budget mismatch at '+t)
    const chunks=Math.ceil(peers/32), trim=32*chunks-peers
    const threshold=boosting ? burst.opening : high
    let change=0
    const use = continuous ? (gated ? (fast & archive) | (slow[t] & ~archive) : fast) : fast | slow[t]
    if(use!==masks[t]) throw Error('override mismatch at '+t)
    for(let i=0;i<8;i++){
      const role=choices[t]>>i&1, hit=grades[t]>>i&1
      p1[i]=role ? (hit ? .7 : .3) : (hit ? .4 : .6)
      p0[i]=role ? (hit ? .4 : .6) : (hit ? .7 : .3)
      marginal[i]=predict(forecast,i,p1[i],p0[i])
    }
    let k=0
    for(let i=0;i<7;i++) for(let j=i+1;j<8;j++,k++){
      const joint=predict(forecast,8+k,p1[i]*p1[j],p0[i]*p0[j])
      const remembered=run[k]===128
      const active=slow[t]>>k&1
      if(run[k]!==128) run[k]=active ? run[k]+1 : 0
      if(run[k]===128) archive |= 1<<k
      if(!continuous && (active || (gated && run[k]<128))){
        score[k]=1
        fast &= ~(1<<k)
        continue
      }
      let count=0
      for(let r=0;r<chunks;r++){
        let bits=~(signs[(8*t+i)*width+r]^signs[(8*t+j)*width+r])
        if(trim && r===chunks-1) bits<<=trim
        bits=bits-((bits>>>1)&0x55555555)
        bits=(bits&0x33333333)+((bits>>>2)&0x33333333)
        bits=(bits+(bits>>>4))&0x0f0f0f0f
        bits+=bits>>>8
        count+=(bits+(bits>>>16))&63
      }
      if(burst && !boosting && remembered)
        change+=(fast>>k&1 ? -1 : 1)*(count*2000-peers*1045)
      score[k]=Math.min(high*4,Math.max(1,score[k]*joint/marginal[i]/marginal[j]*factors[peers][count]))
      if(score[k]>=threshold) fast |= 1<<k
      if(score[k]<4) fast &= ~(1<<k)
    }
    drift=Math.max(0,drift+change)
    if(drift>=70000){until=t+49; drift=0}
  }
}
function predict(f,i,when1,when0) {
  const yes=f[i]*when1, no=(1-f[i])*when0
  f[i]=(23*yes+no)/(24*(yes+no))
  return yes+no
}
module.exports={verify}
