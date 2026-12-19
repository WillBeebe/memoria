// This reader only sees historical grades. Clock ticks are global across topics.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const make=require('../runtime/interest.cjs')
const methods=['learned','noAgeTrial','oldestTrial','lifelong','targeted','ageControl']
function compileBank(model){
  const f=make(),{cells}=model
  const longer=model.kind==='memoria-lifelong-v1'
  assert(longer||model.kind==='memoria-interest-v1')
  const windowSize=longer?512:128
  assert.equal(cells.length,longer?192:72)
  for(const row of cells){
    const [n,total,squares]=row
    assert(row.length===3&&row.every(Number.isSafeInteger)&&n>=0&&squares>=0&&
      squares<=windowSize*windowSize*n&&n*squares>=total*total)
  }
  const id=createHash('sha256').update(JSON.stringify(model)).digest('hex')
  if(longer)return Object.freeze({id,lifelong:Object.freeze(cells.map(row=>f.priority(...row)))})
  const pooled=cells.map((_,i)=>{
    const rows=cells.slice(i-i%4,i-i%4+4)
    return [0,1,2].map(j=>rows.reduce((n,r)=>n+r[j],0))
  })
  return Object.freeze({id,
    learned:Object.freeze(cells.map(row=>f.priority(...row))),
    noAgeTrial:Object.freeze(pooled.map(row=>f.priority(...row)))})
}

function trial(method,values){
  const f=make(),oldest=method==='oldestTrial'
  const rank=['targeted','ageControl'].includes(method)?
    require('../targeting/reader.cjs').ranking(values,method==='ageControl'):null
  const longer=method==='lifelong'||rank!==null
  const hits=Array(32).fill(0),seen=Array(32).fill(0)
  const priority=oldest?null:values?.[longer?'lifelong':method]
  if(!oldest)assert(priority&&Object.isFrozen(priority)&&priority.length===(longer?192:72))
  function select(t,states,alarm){
    if(alarm.oldest()>=0){
      f.resume(-1,0)
      return -1
    }
    if(f.remaining())return f.target()
    if(rank?.active())return rank.select(t,states,alarm,seen,f)
    if((t-160)%(oldest?64:8))return -1
    f.begin()
    for(let i=0;i<8;i++)if(t>=alarm.ready(i)){
      const s=states[i],a=s.leader(),w=s.wins(a)
      for(let j=0;j<4;j++)if(j!==a){
        const age=s.age(j),slot=i*4+j
        if(age<32)continue
        const top=i*4+a
        const cell=longer?f.lifelong(w,hits[top],seen[top],hits[slot],seen[slot],age):
          f.cell(w,s.wins(j),f.strong(slot),age)
        const value=oldest?1:priority[cell]
        f.offer(slot,value,age)
      }
    }
    return f.target()
  }
  function observe(i,s,j,hit){
    const slot=i*4+j
    if(longer){hits[slot]+=hit;seen[slot]++;rank?.observe(slot,seen[slot],hit)}
    else f.observe(slot,s.wins(j))
    if(f.target()===slot)f.proceed(hit,Number(s.leader()===j))
  }
  function freeze(){
    if(longer)return {slot:f.target(),remaining:f.remaining(),hits:hits.slice(),seen:seen.slice(),
      ...(rank?{rank:rank.freeze()}:{})}
    return {slot:f.target(),remaining:f.remaining(),peak:Array.from({length:32},(_,i)=>f.strong(i))}
  }
  function restore({slot,remaining,peak,hits:correct,seen:visits,rank:records},turn){
    assert(Number.isInteger(remaining)&&remaining>=0&&remaining<8)
    assert(Number.isInteger(slot)&&(remaining?slot>=0&&slot<32:slot===-1))
    if(longer){
      assert(correct.length===32&&visits.length===32)
      for(let i=0;i<32;i++){
        assert(Number.isSafeInteger(correct[i])&&Number.isSafeInteger(visits[i]))
        assert(correct[i]>=0&&correct[i]<=visits[i]&&visits[i]<=turn)
        hits[i]=correct[i]
        seen[i]=visits[i]
        if(i%4===3)assert.equal(seen[i-3]+seen[i-2]+seen[i-1]+seen[i],turn)
      }
      if(rank)rank.restore(records,hits,seen)
    }else{
      assert(peak.length===32&&Array.from(peak).every(x=>x===0||x===1))
      for(let i=0;i<32;i++)if(peak[i])f.observe(i,7)
    }
    f.resume(slot,remaining)
  }
  return {select,observe,freeze,restore}
}
module.exports={methods,compileBank,trial}
