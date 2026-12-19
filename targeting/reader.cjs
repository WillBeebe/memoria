// The shared bank contains only aggregate counts. The private history is
// bounded even for a long-running reader. No simulator imports here.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const make=require('../runtime/rank.cjs')
function compileRank(lifetime,model,period=8,minimum=60000,gate=4){
  assert(lifetime.lifelong.length===192&&Object.isFrozen(lifetime.lifelong))
  assert(model.kind==='memoria-rank-v1'&&model.cells.length===108)
  assert(Number.isSafeInteger(period)&&period>0&&period%8===0)
  assert(Number.isSafeInteger(minimum)&&minimum>=0&&minimum<=1000000)
  assert(Number.isSafeInteger(gate)&&gate>=-32&&gate<=32)
  const f=make(),rank=Array.from(model.cells,row=>{
    assert(Array.isArray(row))
    const [n,h]=row
    assert(row.length===2&&Number.isSafeInteger(n)&&Number.isSafeInteger(h)&&h>=0&&h<=n&&n<=1e9)
    return f.priority(n,h)
  })
  const id=createHash('sha256').update(JSON.stringify([lifetime.id,model,period,minimum,gate])).digest('hex')
  return Object.freeze({id,lifelong:lifetime.lifelong,rank:Object.freeze(rank),period,minimum,gate})
}
function ranking(values,oldest){
  const f=make()
  assert(Object.isFrozen(values)&&values.rank.length===108&&Object.isFrozen(values.rank))
  function select(t,states,alarm,seen,trial){
    if((t-160)%values.period)return -1
    let best=0
    trial.begin()
    for(let d=0;d<8;d++)if(t>=alarm.ready(d)){
      const s=states[d],leader=s.leader()
      for(let j=0;j<4;j++)if(j!==leader&&s.age(j)>=32){
        const id=4*d+j,age=s.age(j)
        const score=values.rank[f.cell(id,seen[id],s.wins(j),age)]
        best=Math.max(best,score)
        trial.offer(id,oldest?1:score,age)
      }
    }
    if(best<values.minimum||!best)trial.resume(-1,0)
    return trial.target()
  }
  function freeze(){
    return {slots:Array.from({length:32},(_,i)=>[f.first(i),f.current(i),f.high(i),f.history(i)]),
      votes:Array.from({length:8},(_,i)=>f.signal(i))}
  }
  function restore({slots:rows,votes},hits,seen){
    assert.equal(rows.length,32)
    for(const [i,row] of rows.entries()){
      const [early,partial,peak,bits]=row,n=seen[i],h=hits[i]
      assert(row.length===4&&row.every(Number.isSafeInteger))
      assert(early>=0&&early<=Math.min(h,64)&&h-early<=Math.max(0,n-64))
      assert(partial>=0&&partial<=Math.min(h,n%128)&&h-partial<=n-n%128)
      assert(peak===0||peak===1&&n>=128&&h-partial>=116)
      assert(bits>=0&&bits<2**Math.min(n,32))
      const recent=bits.toString(2).split('1').length-1
      assert(recent<=h&&h-recent<=Math.max(0,n-32))
      if(n%128>=32)assert(partial>=recent&&partial-recent<=n%128-32)
      if(n<=128)assert.equal(peak,Number(n===128&&h>=116))
      f.seed(i,...row)
    }
    assert.equal(votes.length,8)
    for(const [d,v] of votes.entries()){
      assert(Number.isInteger(v)&&v>=0&&v<=9)
      if(v)assert(rows.slice(d*4,d*4+4).some(row=>row[2]===1))
      f.remember(d,v)
    }
  }
  return {active:()=>f.active()&&f.evidence()>=values.gate,observe:f.observe,select,freeze,restore}
}
module.exports={compileRank,ranking}
