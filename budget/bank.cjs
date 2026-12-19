'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const topic=require('../runtime/curiosity.cjs')
const budget=require('../runtime/budget.cjs')
const sha=v=>createHash('sha256').update(JSON.stringify(v)).digest('hex')
const recent=Array.from({length:16},(_,i)=>i.toString(2).split('1').length-1)
const indices=Array.from({length:8},(_,i)=>i)
const methods=['none','cycle','random','decline','qwen','risk','valueFlat','value']
function sum(rows){
  return [0,1].map(a=>[0,1,2].map(k=>rows.reduce((s,row)=>s+row[a][k],0)))
}
function learn(model){
  const f=budget()
  assert.equal(model.kind,'memoria-budget-v1')
  const {cells}=model
  assert.equal(cells.length,72)
  for(const pair of cells){
    assert.equal(pair.length,2)
    for(const row of pair){
      const [n,h,s]=row
      assert(row.length===3&&row.every(Number.isSafeInteger)&&0<=h&&h<=n&&h<=s&&s<=7*n+h)
    }
  }
  const [[ns,hs,ss],[np,,sp]]=sum(cells)
  assert(ns>0&&np>0)
  function terms([[n,h,s],[m,,p]]){
    return {risk:f.risk(h,n,hs/ns),value:f.value(p,m,sp/np,s,n,ss/ns)}
  }
  return Object.freeze({id:sha(model),constant:1-hs/ns,table:Object.freeze(cells.map((row,i)=>{
    const offset=i-i%3, flat=terms(sum(cells.slice(offset,offset+3)))
    return Object.freeze({...terms(row),valueFlat:flat.value,riskFlat:flat.risk})
  }))})
}
// Source slots and topic indices are stable within a network. A sealed batch
// must be resolved as a unit. No grade enters a routing call.
function reader({method,count,bank,votes,snapshot}){
  assert(methods.includes(method))
  assert(method==='none'?count===0:count===1||count===2)
  const trained=['risk','value','valueFlat'].includes(method)
  if(trained)assert(bank?.table.length===72)
  if(method==='qwen')assert(votes&&Object.isFrozen(votes))
  const identity={kind:'memoria-scheduler-v1',method,count,bank:trained?bank.id:null,
    votes:method==='qwen'?sha(votes):null}
  const states=indices.map(()=>topic()),f=budget()
  let ticket=null,turn=0,last=indices.map(()=>-1)
  if(snapshot){
    const {digest,...data}=snapshot
    assert.equal(digest,sha(data),'corrupt snapshot')
    assert.deepEqual(data.identity,identity)
    turn=data.turn
    assert(Number.isSafeInteger(turn)&&turn>=0)
    assert(data.last.length===8&&data.slots.length===8)
    last=Array.from(data.last)
    assert(last.every(x=>Number.isInteger(x)&&(x===-1||x>=64&&x<turn)))
    for(const [i,s] of states.entries()){
      s.resume(turn,0)
      const slots=data.slots[i]
      assert(slots.length===4)
      for(const [j,[bits,t]] of slots.entries()){
        assert(Number.isInteger(bits)&&bits>=0&&bits<=255)
        assert(Number.isInteger(t)&&t>=0&&t<=Math.max(0,turn-1))
        s.seed(j,bits,t)
      }
      if(turn>=4)assert(new Set(slots.map(x=>x[1])).size===4&&slots.some(x=>x[1]===turn-1))
    }
  }
  function open(draw){
    assert(ticket===null,'unresolved round')
    const live=turn>=64, cells=[]
    if(method==='random'&&live)assert(draw?.length===count&&new Set(draw).size===count&&
        Array.from(draw).every(i=>Number.isInteger(i)&&i>=0&&i<8))
    for(const [i,s] of states.entries()){
      let score=0
      if(live){
        const a=s.leader(),b=s.alternative(),w=s.wins(a),v=s.wins(b),r=recent[s.history(a)%16]
        const cell=f.cell(w,w-v,s.age(b),r)
        cells.push(cell)
        if(trained)score=bank.table[cell][method]
        if(method==='decline')score=w-2*r
        if(method==='qwen')score=votes[[w,v,s.bucket()].join('/')]
        if(method==='random')score=Number(draw.includes(i))
      }
      f.offer(i,score,last[i])
    }
    f.allocate(live?count:0,Number(method!=='random'&&turn%4===0))
    const probes=indices.map(i=>f.probe(i))
    const sources=states.map((s,i)=>s.open(0,1,probes[i]))
    ticket=Object.freeze({turn,probes:Object.freeze(probes),sources:Object.freeze(sources),cells:Object.freeze(cells)})
    return ticket
  }
  function resolve(token,grades){
    assert(ticket!==null&&ticket===token,'wrong or stale round')
    assert(Array.isArray(grades)&&grades.length===8,'one selected grade per topic')
    const hits=Array.from(grades)
    assert(hits.length===8&&hits.every(h=>h===0||h===1),'binary grades only')
    for(const i of indices){
      assert.equal(states[i].resolve(turn,ticket.sources[i],hits[i]),1)
      if(ticket.probes[i])last[i]=turn
    }
    turn++
    ticket=null
  }
  function freeze(){
    assert(ticket===null,'unresolved round')
    const data={identity:{...identity},turn,last:last.slice(),
      slots:states.map(s=>[0,1,2,3].map(i=>[s.history(i),s.stamp(i)]))}
    return {...data,digest:sha(data)}
  }
  return {open,resolve,freeze}
}
module.exports={reader,learn,methods}
