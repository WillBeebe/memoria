'use strict'
const {audit} = require('../links/audit.cjs')
const {config} = require('../links/reader.cjs')

// Scalar reference using probabilities rather than integer percentages.
// No generated Fari or knowledge of the hidden groups and switch dates.
function verify({potential,signals},policy,path) {
  audit(potential,'live',config,path,path.slow)
  if(!policy) return
  const {peers,high,gated,continuous}=policy
  const {choices,grades,masks,slow}=path
  const forecast=new Float64Array(36).fill(.5), run=new Uint8Array(28)
  const score=new Float64Array(28).fill(1), p1=new Float64Array(8)
  const p0=new Float64Array(8), marginal=new Float64Array(8)
  const factors=Array.from({length:peers+1},(_,n)=>1.09**n*.91**(peers-n))
  const signs=signals[peers], chunks=peers/32
  let fast=0, archive=0
  for(let t=0;t<masks.length;t++){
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
        let bits=~(signs[(8*t+i)*chunks+r]^signs[(8*t+j)*chunks+r])
        bits=bits-((bits>>>1)&0x55555555)
        bits=(bits&0x33333333)+((bits>>>2)&0x33333333)
        bits=(bits+(bits>>>4))&0x0f0f0f0f
        bits+=bits>>>8
        count+=(bits+(bits>>>16))&63
      }
      score[k]=Math.min(high*4,Math.max(1,score[k]*joint/marginal[i]/marginal[j]*factors[count]))
      if(score[k]>=high) fast |= 1<<k
      if(score[k]<4) fast &= ~(1<<k)
    }
  }
}
function predict(f,i,when1,when0) {
  const yes=f[i]*when1, no=(1-f[i])*when0
  f[i]=(23*yes+no)/(24*(yes+no))
  return yes+no
}
module.exports={verify}
