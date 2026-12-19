'use strict'
const attention=require('../runtime/attention.cjs')()
const {pop}=require('../links/simulate.cjs')
const integer=(n,lo,hi)=>Number.isSafeInteger(n)&&n>=lo&&n<=hi
const rates=n=>Float64Array.from({length:n+1},(_,i)=>1.09**i*.91**(n-i))
function options(o){
  const cfg={low:8,peak:128,trigger:4000,opening:512,neighbors:true,star:false,hold:0,region:0,discount:0,pilot:0,jitter:0,seed:1,...o}
  // Region 1 with both neighbor channels off is the matched direct
  // control. It keeps the higher pressure cap with zero adjacent input.
  const directControl=cfg.region===1 && !cfg.star && !cfg.neighbors
  if(!integer(cfg.low,0,128)||!integer(cfg.peak,cfg.low+1,128)||
     !integer(cfg.trigger,1000,50000)||!integer(cfg.pilot,0,cfg.peak)||cfg.pilot>0&&cfg.pilot<=cfg.low||!integer(cfg.discount,0,16384)||!integer(cfg.region,0,3)||(cfg.region && !directControl && (!cfg.star || !cfg.neighbors))||typeof cfg.star!=='boolean'||!integer(cfg.hold,0,64)||!integer(cfg.jitter,0,cfg.trigger-1)||
     !integer(cfg.opening,5,16384)||typeof cfg.neighbors!=='boolean'||!integer(cfg.seed,0,0xffffffff))
    throw Error('invalid sampling policy')
  return Object.freeze(cfg)
}
// Stateless jitter indexed by edge and tick. Never draw from the world's RNG.
function dither(k,t,seed,width){
  let z=seed^Math.imul(k+1,0x85ebca6b)^Math.imul(t+1,0x9e3779b1)
  z=Math.imul(z^z>>>16,0x7feb352d)
  z=Math.imul(z^z>>>15,0x846ca68b)
  return ((z^z>>>16)>>>0)%(2*width+1)-width
}
// Internal zero-copy core. Callers needing sealed tickets use reader.cjs.
function core(n,edges,policy,saved){
  if(!integer(n,1,10000000)) throw Error('invalid node count')
  const cfg=options(policy), {low,peak,trigger,opening,neighbors,star,hold,region,discount,pilot,jitter,seed}=cfg
  const m=edges.length, left=new Uint32Array(m), right=new Uint32Array(m)
  const unique=new Set()
  for(let k=0;k<m;k++){
    const [i,j]=edges[k]
    if(!integer(i,0,n-1)||!integer(j,i+1,n-1)||unique.has(i*n+j)) throw Error('invalid or duplicate edge')
    unique.add(i*n+j)
    left[k]=i
    right[k]=j
  }
  const baseRates=rates(low),boostRates=rates(peak),trialRates=rates(pilot)
  const trace=new Int32Array(n), prior=new Float64Array(n).fill(.5)
  const shared=new Float64Array(m).fill(.5), strength=new Float64Array(m).fill(1)
  const slow=new Uint8Array(m), streak=new Uint8Array(m), value=new Int32Array(m), state=new Uint32Array(m)
  const votes=new Float64Array(n), pick=new Uint8Array(n), local=new Int8Array(n)
  const one=new Float64Array(n), zero=new Float64Array(n), pred=new Float64Array(n)
  const demand=new Uint8Array(n), linked=new Uint8Array(m), budget=new Uint8Array(m)
  const offsets=new Uint32Array(n+1), contrary=new Int32Array(m), pressure=new Float64Array(n)
  const group=new Float64Array(n), losses=new Float64Array(n), doubt=new Int32Array(n)
  const flash=new Uint8Array(n),keep=new Uint8Array(n)
  const persistent={doubt,keep,trace,prior,shared,strength,slow,streak,value,state}
  const buffers=[losses,group,flash,left,right,...Object.values(persistent),votes,pick,local,one,zero,pred,demand,
    linked,budget,offsets,contrary,pressure,baseRates,boostRates,trialRates]
  const bytes=buffers.reduce((s,x)=>s+x.byteLength,0)
  let tick=0
  if(saved){
    if(!integer(saved.tick,0,Number.MAX_SAFE_INTEGER)) throw Error('invalid clock')
    tick=saved.tick
    for(const [key,a] of Object.entries(persistent)){
      const from=saved[key]
      if(!Array.isArray(from)||from.length!==a.length) throw Error('invalid shape')
      a.set(from)
      for(let i=0;i<a.length;i++) if(!Number.isFinite(from[i])||from[i]!==a[i]) throw Error('invalid number')
    }
    for(let i=0;i<n;i++) if(!integer(doubt[i],0,8000)||keep[i]>hold||Math.abs(trace[i])>275||prior[i]<1/24||prior[i]>23/24) throw Error('invalid node')
    for(let k=0;k<m;k++){
      if(shared[k]<1/24||shared[k]>23/24||strength[k]<1||strength[k]>65536||
         slow[k]>1||streak[k]>Math.min(tick,128)||Math.abs(value[k])>56320||
         (state[k]>>>1)>trigger+(region?10000:2000)||(state[k]&1 ? strength[k]<4 : strength[k]>=16384)||
         (streak[k]<128 && state[k]>1)) throw Error('invalid link')
    }
  }
  function plan(){
    votes.set(trace)
    demand.fill(0)
    for(let i=0;i<n;i++) flash[i]=keep[i]?peak:0
    if(star) for(let k=0;k<m;k++) if((state[k]>>>1)>=trigger){
      const amount=pilot && (state[k]>>>1)<=trigger+2000?pilot:peak
      flash[left[k]]=Math.max(flash[left[k]],amount)
      flash[right[k]]=Math.max(flash[right[k]],amount)
    }
    for(let k=0;k<m;k++){
      const i=left[k],j=right[k], mature=streak[k]===128
      const on=linked[k]=mature?state[k]&1:slow[k]
      if(on){votes[i]+=trace[j];votes[j]+=trace[i]}
      const own=(state[k]>>>1)<trigger?low:pilot && (state[k]>>>1)<=trigger+2000?pilot:peak
      const ask=budget[k]=mature?Math.max(own,flash[i],flash[j]):0
      if(ask>demand[i]) demand[i]=ask
      if(ask>demand[j]) demand[j]=ask
    }
    for(let i=0;i<n;i++){
      pick[i]=Number(votes[i]>0)
      offsets[i+1]=offsets[i]+Math.ceil(demand[i]/32)
    }
    return offsets[n]
  }
  function apply(grades,words){
    pressure.fill(0)
    group.fill(0)
    losses.fill(0)
    for(let i=0;i<n;i++) if(keep[i]) keep[i]--
    for(let i=0;i<n;i++){
      const yes=pick[i]?70:40, no=110-yes
      one[i]=grades[i]?yes:100-yes
      zero[i]=grades[i]?no:100-no
      local[i]=(2*pick[i]-1)*(100*grades[i]-55)
      const h=prior[i]*one[i]
      pred[i]=h+(1-prior[i])*zero[i]
      prior[i]=(1+22*h/pred[i])/24
    }
    // Pass one. The predictive filters observe selected grades only.
    // A neighbor contributes its quiet prefix even when it bought more.
    for(let k=0;k<m;k++){
      const i=left[k],j=right[k], q=budget[k]
      const h=shared[k]*one[i]*one[j], both=h+(1-shared[k])*zero[i]*zero[j]
      shared[k]=(1+22*h/both)/24
      const ratio=both/(pred[i]*pred[j])
      let agree=0, common=0
      for(let p=0;p<q;p+=32){
        const v=~(words[offsets[i]+(p>>5)]^words[offsets[j]+(p>>5)])
        const z=pop(v<<Math.max(0,32-q+p))
        agree+=z
        if(p<low) common+=p+32<=low?z:pop(v<<(32-low+p))
      }
      const factor=q===0?1:q===peak?boostRates[agree]:q===pilot?trialRates[agree]:baseRates[agree]
      strength[k]=Math.min(65536,Math.max(1,strength[k]*ratio*factor))
      if(streak[k]===128){
        const signal=Math.round(2000*(ratio-1)/(ratio+1)), active=state[k]&1
        contrary[k]=(active?-1:1)*(signal+180*agree-94*q)
        if(active && discount){
          losses[i]+=contrary[k]
          losses[j]+=contrary[k]
        }
        if((active || region>=2) && neighbors){
          const weight=active||region===2?1:.5
          const x=weight*(active?-1:1)*(signal+180*common-94*low)
          group[i]+=weight*contrary[k]
          group[j]+=weight*contrary[k]
          pressure[i]+=x
          pressure[j]+=x
        }
      }
    }
    if(discount) for(let i=0;i<n;i++) doubt[i]=Math.max(0,Math.min(8000,doubt[i]+losses[i]-200))
    // Pass two. Old local traces and completed endpoint summaries are immutable.
    for(let k=0;k<m;k++){
      const i=left[k],j=right[k],old=state[k]
      if(streak[k]===128){
        let nearby=0
        if(neighbors){
          const sum=region && budget[k]>low?group:pressure
          nearby=sum[i]+sum[j]
          if((old&1)||region>=2) nearby-=((old&1)||region===2?2:1)*contrary[k]
          nearby=Math.round(nearby)
        }
        const backed=discount && Math.min(doubt[i],doubt[j])>=1000 && doubt[i]+doubt[j]>=4500
        state[k]=attention.advance(old,contrary[k],nearby,strength[k],trigger,backed?discount:opening,
            jitter?dither(k,tick,seed,jitter):0,Number(budget[k]>low),region)
        if(hold && ((state[k]^old)&1) && (old>>>1)>=trigger) keep[i]=keep[j]=hold
      }else{
        state[k]=strength[k]>=16384?1:strength[k]<4?0:old
        streak[k]=slow[k]?streak[k]+1:0
      }
      const target=512*(Math.sign(trace[i])*local[j]+Math.sign(trace[j])*local[i])
      value[k]+=Math.round((target-value[k])/384)
      if(value[k]>5120) slow[k]=1
      if(value[k]<3072) slow[k]=0
    }
    for(let i=0;i<n;i++) trace[i]=Math.round(trace[i]*.8)+local[i]
    tick++
  }
  function checkpoint(){
    const out={tick}
    for(const [key,a] of Object.entries(persistent)) out[key]=Array.from(a)
    return out
  }
  return {n,m,bytes,cfg,plan,apply,checkpoint,pick,demand,offsets,budget,linked,slow,left,right}
}
module.exports={core,options,dither}
