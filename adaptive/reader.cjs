'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const make=require('../runtime/adapt.cjs')
const trial=require('../runtime/interest.cjs')
const methods=['adaptive','domainAdaptive','fixedR','fixedU','fixedHalf']
function compile(model,{keep=850,period=8,floor=500000}={}){
  assert.equal(model.kind,'memoria-adapt-v1')
  assert(Number.isInteger(keep)&&keep>=0&&keep<=1000)
  assert(Number.isSafeInteger(period)&&period>=8&&period%8===0)
  assert(Number.isSafeInteger(floor)&&floor>=0&&floor<=384000000)
  const id=createHash('sha256').update(JSON.stringify([model,keep,period,floor])).digest('hex')
  const f=trial()
  const [r,u]=[model.R,model.U].map(({cells,events})=>{
    assert.equal(cells.length,120)
    assert.equal(events.length,12)
    const scores=Array.from(cells,row=>{
      const [n,h,q]=row
      assert(row.length===3&&row.every(Number.isSafeInteger)&&n>=0&&n<=1000000)
      assert(q>=0&&q<=n*384*384&&h*h<=n*q)
      return f.priority(n,h,q)
    })
    assert(Array.from(events).every(v=>Number.isSafeInteger(v)&&v>=0&&v<=1000000))
    const total=events.reduce((a,b)=>a+b,0)
    return {scores:Object.freeze(scores),freq:events.map(v=>(v+8)/(total+8*12))}
  })
  const evidence=Object.freeze(r.freq.map((v,k)=>Math.round(1000*Math.log(v/u.freq[k]))))
  return Object.freeze({id,keep,period,floor,r:r.scores,u:u.scores,evidence})
}
function create(method,bank){
  assert(methods.includes(method)&&bank?.evidence?.length===12&&Object.isFrozen(bank))
  const f=make(),control=trial(),seen=Array(32).fill(0),hits=Array(32).fill(0)
  assert.equal(Boolean(bank.topics),method==='domainAdaptive','domain map and policy must agree')
  const domains=bank.topics?require('../localtrust/reader.cjs').local(bank):null
  const fixed={fixedR:1000,fixedU:0,fixedHalf:500}[method]
  const weight=topic=>domains?domains.weight(topic):fixed??f.weight()
  function select(t,states,alarm){
    if(alarm.oldest()>=0){
      control.resume(-1,0)
      return -1
    }
    if(control.remaining())return control.target()
    if((t-160)%bank.period)return -1
    control.begin()
    for(let d=0;d<8;d++)if(t>=alarm.ready(d)){
      const s=states[d],a=s.leader(),w=weight(d)
      for(let j=0;j<4;j++)if(j!==a&&s.age(j)>=32){
        const i=d*4+j,k=f.cell(i,d*4+a,hits[i],seen[i],s.wins(j),s.age(j))
        const value=f.score(bank.r[k],bank.u[k],w)
        control.offer(i,value-bank.floor*1000,s.age(j))
      }
    }
    return control.target()
  }
  function observe(d,s,j,hit){
    const i=d*4+j
    hits[i]+=hit
    const event=f.observe(i,++seen[i],hit)
    if(domains&&bank.reset&&s.wins(j)<=bank.reset)f.rearm(i)
    if(event>=0){
      if(domains)domains.update(d,bank.evidence[event])
      else f.update(bank.evidence[event])
    }
    if(d===7&&s.clock()%64===0){
      if(domains)domains.fade()
      else f.fade(bank.keep)
    }
    if(control.target()===i)control.proceed(hit,Number(s.leader()===j))
  }
  function freeze(){
    const slots=seen.map((n,i)=>[n,hits[i],f.opening(i),f.partial(i),f.stage(i),f.history(i)])
    return {slot:control.target(),remaining:control.remaining(),signal:domains?domains.freeze():f.signal(),slots}
  }
  function restore({slot,remaining,signal,slots},turn){
    assert(Number.isInteger(remaining)&&remaining>=0&&remaining<8)
    assert(Number.isInteger(slot)&&(remaining?slot>=0&&slot<32:slot===-1))
    if(domains)domains.restore(signal)
    else assert(Number.isInteger(signal)&&Math.abs(signal)<=4000)
    assert.equal(slots.length,32)
    for(const [i,row] of slots.entries()){
      const [n,h,a,b,c,bits]=row
      assert(row.length===6&&Array.from(row).every(Number.isSafeInteger))
      assert(0<=h&&h<=n&&n<=turn)
      assert(a>=0&&a<=Math.min(h,16)&&h-a<=Math.max(0,n-16))
      assert(b>=0&&b<=Math.min(h,n%64)&&h-b<=n-n%64)
      assert(c>=0&&c<=2&&(c===0||n>=64&&h-b>=59))
      assert(bits>=0&&bits<2**Math.min(32,n))
      const r=bits.toString(2).split('1').length-1
      assert(r<=h&&h-r<=Math.max(0,n-32))
      if(n%64>=32)assert(b>=r&&b-r<=n%64-32)
      seen[i]=n
      hits[i]=h
      if(i%4===3)assert.equal(seen[i-3]+seen[i-2]+seen[i-1]+seen[i],turn)
      f.restore(i,a,b,c,bits)
    }
    if(!domains)f.update(signal)
    control.resume(slot,remaining)
  }
  return domains?{select,observe,freeze,restore,weights:domains.current}:{select,observe,freeze,restore,weight}
}
module.exports={methods,compile,create}
