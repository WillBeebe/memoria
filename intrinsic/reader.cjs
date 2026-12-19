// This reader only sees historical grades. Clock ticks are global across topics.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const make=require('../runtime/interest.cjs')
const methods=['learned','noAgeTrial','oldestTrial']
function compileBank(model){
  const f=make(),{cells}=model
  assert.equal(model.kind,'memoria-interest-v1')
  assert.equal(cells.length,72)
  for(const row of cells){
    const [n,total,squares]=row
    assert(row.length===3&&row.every(Number.isSafeInteger)&&n>=0&&squares>=0&&
      squares<=16384*n&&n*squares>=total*total)
  }
  const pooled=cells.map((_,i)=>{
    const rows=cells.slice(i-i%4,i-i%4+4)
    return [0,1,2].map(j=>rows.reduce((n,r)=>n+r[j],0))
  })
  return Object.freeze({id:createHash('sha256').update(JSON.stringify(model)).digest('hex'),
    learned:Object.freeze(cells.map(row=>f.priority(...row))),
    noAgeTrial:Object.freeze(pooled.map(row=>f.priority(...row)))})
}

function trial(method,values){
  const f=make(),oldest=method==='oldestTrial'
  const priority=oldest?null:values[method]
  if(!oldest)assert(Object.isFrozen(priority)&&priority.length===72)
  function select(t,states,alarm){
    if(alarm.oldest()>=0){
      f.resume(-1,0)
      return -1
    }
    if(f.remaining())return f.target()
    if((t-160)%(oldest?64:8))return -1
    f.begin()
    for(let i=0;i<8;i++)if(t>=alarm.ready(i)){
      const s=states[i],a=s.leader(),w=s.wins(a)
      for(let j=0;j<4;j++)if(j!==a){
        const age=s.age(j),slot=i*4+j
        if(age<32)continue
        const value=oldest?1:priority[f.cell(w,s.wins(j),f.strong(slot),age)]
        f.offer(slot,value,age)
      }
    }
    return f.target()
  }
  function observe(i,s,j,hit){
    const slot=i*4+j
    f.observe(slot,s.wins(j))
    if(f.target()===slot)f.proceed(hit,Number(s.leader()===j))
  }
  function freeze(){
    return {slot:f.target(),remaining:f.remaining(),peak:Array.from({length:32},(_,i)=>f.strong(i))}
  }
  function restore({slot,remaining,peak}){
    assert(Number.isInteger(remaining)&&remaining>=0&&remaining<8)
    assert(Number.isInteger(slot)&&(remaining?slot>=0&&slot<32:slot===-1))
    assert(peak.length===32&&Array.from(peak).every(x=>x===0||x===1))
    for(let i=0;i<32;i++)if(peak[i])f.observe(i,7)
    f.resume(slot,remaining)
  }
  return {select,observe,freeze,restore}
}
module.exports={methods,compileBank,trial}
