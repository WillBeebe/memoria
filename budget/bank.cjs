'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const topic=require('../runtime/curiosity.cjs')
const budget=require('../runtime/budget.cjs')
const sha=v=>createHash('sha256').update(JSON.stringify(v)).digest('hex')
const recent=Array.from({length:16},(_,i)=>i.toString(2).split('1').length-1)
const indices=Array.from({length:8},(_,i)=>i)
const methods=['none','cycle','random','decline','qwen','risk','valueFlat','value','rise','riskFlat','optional','sparse','stop96']
const intrinsic=require('../intrinsic/reader.cjs')
const adaptive=require('../adaptive/reader.cjs')
const extensions=['alarm','hybrid','periodic','shifted']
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
function reader({method,count,bank,votes,snapshot,interest}){
  const trial=adaptive.methods.includes(method)?adaptive.create(method,interest):
    intrinsic.methods.includes(method)?intrinsic.trial(method,interest):null
  const extension=trial!==null||extensions.includes(method)
  assert(methods.includes(method)||extension)
  if(extension)assert.equal(count,1)
  const watch=trial!==null||['alarm','hybrid'].includes(method)
  const control=extension?require('../runtime/renewal.cjs')():null
  const stop=method==='stop96'
  const scoreKey=stop||extension?'risk':method==='optional'?'value':method
  assert(method==='none'?count===0:count===1||count===2)
  if(['rise','riskFlat','optional','sparse','stop96'].includes(method))assert.equal(count,1)
  const trained=['risk','value','valueFlat','rise','riskFlat'].includes(scoreKey)
  if(trained)assert(bank?.table.length===72)
  if(method==='qwen')assert(votes&&Object.isFrozen(votes))
  const identity={kind:'memoria-scheduler-v1',method,count,bank:trained?bank.id:null,
    votes:method==='qwen'?sha(votes):null}
  if(trial)identity.interest=method==='oldestTrial'?null:interest.id
  const states=indices.map(()=>topic()),f=budget()
  let past=[],ticket=null,turn=0,last=indices.map(()=>-1)
  if(snapshot){
    const {digest,...data}=snapshot
    assert.equal(digest,sha(data),'corrupt snapshot')
    assert.deepEqual(data.identity,identity)
    turn=data.turn
    assert(Number.isSafeInteger(turn)&&turn>=0)
    assert(data.last.length===8&&data.slots.length===8)
    assert.equal(data.past.length,method==='rise'?Math.min(4,Math.max(0,turn-64)):0)
    past=data.past.map(row=>{
      assert(row.length===8&&Array.from(row).every(x=>Number.isInteger(x)&&x>=0&&x<72))
      return row.slice()
    })
    if(watch){
      assert.equal(data.alarm.length,8)
      for(const [i,row] of data.alarm.entries()){
        const [loss,visits,start,next]=row
        assert(row.length===4&&Array.from(row).every(x=>Number.isSafeInteger(x)&&x>=0))
        assert(loss<18&&visits<=12&&next<=turn+64&&start<=turn)
        assert(visits>0?start>=161&&loss===0&&start>next:start===0)
        control.seed(i,...row)
      }
    }
    if(trial)trial.restore(data.trial,turn)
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
    let probes,slot=-1
    if(extension&&turn>=160){
      let target=watch?control.oldest():-1
      if(trial){
        slot=trial.select(turn,states,control)
        if(slot>=0)target=Math.floor(slot/4)
      }
      if(method==='shifted'){
        assert(Number.isInteger(draw)&&draw>=-1&&draw<8,'supply a fixed calendar entry')
        target=draw
      }
      if(target<0&&(method==='periodic'||method==='hybrid')&&control.sentinel(turn))
        target=last.indexOf(Math.min(...last))
      probes=indices.map(i=>Number(i===target))
    }else{
      for(const [i,s] of states.entries()){
        let score=0
        if(live){
          const a=s.leader(),b=s.alternative(),w=s.wins(a),v=s.wins(b),r=recent[s.history(a)%16]
          const cell=f.cell(w,w-v,s.age(b),r)
          cells.push(cell)
          if(method==='rise'){
            const current=bank.table[cell].risk
            score=past.length<4?current:f.rise(current,bank.table[past[0][i]].risk)
          }else if(trained)score=bank.table[cell][scoreKey]
          if(method==='decline')score=w-2*r
          if(method==='qwen')score=votes[[w,v,s.bucket()].join('/')]
          if(method==='random')score=Number(draw.includes(i))
        }
        f.offer(i,score,last[i])
      }
      const reserved=method!=='random'&&turn%4===0
      const allowed=live&&(!stop||turn<64+96)
      f.allocate(allowed?count:0,Number(reserved),Number(method==='optional'||method==='sparse'))
      probes=indices.map(i=>f.probe(i))
    }
    const sources=states.map((s,i)=>slot>=0&&probes[i]?s.revisit(slot%4):s.open(0,1,probes[i]))
    if(trial)assert(sources.every(x=>x>=0))
    const mix=trial?.weights?{recurringByTopic:trial.weights()}:trial?.weight?{recurring:trial.weight()/1000}:{}
    ticket=Object.freeze({turn,...mix,probes:Object.freeze(probes),sources:Object.freeze(sources),cells:Object.freeze(cells)})
    return ticket
  }
  function resolve(token,grades){
    assert(ticket!==null&&ticket===token,'wrong or stale round')
    assert(Array.isArray(grades)&&grades.length===8,'one selected grade per topic')
    const hits=Array.from(grades)
    assert(hits.length===8&&hits.every(h=>h===0||h===1),'binary grades only')
    for(const i of indices){
      assert.equal(states[i].resolve(turn,ticket.sources[i],hits[i]),1)
      if(trial)trial.observe(i,states[i],ticket.sources[i],hits[i])
      if(watch&&turn>=160)control.grade(i,turn,ticket.probes[i],hits[i])
      if(ticket.probes[i])last[i]=turn
    }
    if(method==='rise'&&turn>=64){
      past.push(ticket.cells)
      if(past.length>4)past.shift()
    }
    turn++
    ticket=null
  }
  function freeze(){
    assert(ticket===null,'unresolved round')
    const data={identity:{...identity},turn,last:last.slice(),past:past.map(row=>row.slice()),
      slots:states.map(s=>[0,1,2,3].map(i=>[s.history(i),s.stamp(i)]))}
    if(watch)data.alarm=indices.map(i=>[control.debt(i),control.remaining(i),control.onset(i),control.ready(i)])
    if(trial)data.trial=trial.freeze()
    return {...data,digest:sha(data)}
  }
  return {open,resolve,freeze}
}
module.exports={reader,learn,methods}
