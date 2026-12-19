'use strict'
const assert=require('node:assert/strict')
const {reader,restore,pack}=require('./reader.cjs')
const {simulate}=require('./simulate.cjs')
const {scenarios}=require('./world.cjs')
const {verify}=require('./audit.cjs')
const {measure,delays}=require('./measures.cjs')
const {network,methods}=require('./run.cjs')
const {pairs}=require('../links/world.cjs')
const dev=require('./results/dev.json')

assert.equal(dev.solo.high,128)
assert.equal(dev.peers.high,128)
assert(dev.solo.eligible && dev.peers.eligible)
const cold=reader({peers:32}), ticket=cold.decide()
assert.deepEqual(ticket,{choices:0,links:0,slow:0})
assert(Object.isFrozen(ticket))
assert.throws(()=>cold.snapshot(),/unresolved/)
assert.throws(()=>cold.decide(),/unresolved/)
assert.throws(()=>cold.resolve({...ticket},0),/stale/)
assert.throws(()=>cold.resolve(ticket,256),/grade/)
assert.throws(()=>cold.resolve(ticket,0,new Uint32Array(7)),/peer/)
cold.resolve(ticket,0,new Uint32Array(8))
assert.throws(()=>cold.resolve(ticket,0),/stale/)
const snap=cold.snapshot()
assert.equal(snap.prior[0],(1+22*60/90)/24)
assert.equal(snap.shared[0],(1+22*3600/4500)/24)
assert(snap.strength.every(n=>n===1))
for(const bad of [{gated:null},{peers:31},{high:0},{version:3},{shared:[0]},
  {run:Array(28).fill(128)},{prior:Array(8).fill(NaN)},{overlay:1},{original:{}},
  {strength:Array(28).fill(1.1)}]) assert.throws(()=>restore({...snap,...bad}))

// Even perfect agreement cannot turn a never-linked pair into a remembered one.
const unarmed=reader({peers:128})
const free=reader({peers:128,gated:false})
for(const a of [unarmed,free]) a.resolve(a.decide(),0,new Uint32Array(32))
assert.equal(unarmed.decide().links,0)
assert.equal(free.decide().links,0xfffffff)
const alternating=Uint32Array.from({length:32},(_,i)=>i<4?0:0xffffffff)
const packed=new Uint32Array(7)
pack(alternating,128,packed)
pairs.forEach(([i],k)=>assert.equal(packed[k>>2]>>>((k%4)*8)&255,i===0?0:128))

const w=scenarios(150002,'return')
const policy=methods.memory128
const path=simulate(w,policy)
verify(w,policy,path)
let a=reader(policy), restoredActive=false, archived=false
for(let t=0;t<10000;t++){
  if(t===5000 || t===w.periods[1].end || (!restoredActive && path.masks[t]!==path.slow[t])){
    const s=a.snapshot()
    archived ||= s.run.includes(128)
    restoredActive ||= path.masks[t]!==path.slow[t]
    a=restore(JSON.parse(JSON.stringify(s)))
    assert.deepEqual(a.snapshot(),s)
  }
  const v=a.decide()
  assert.deepEqual(v,{choices:path.choices[t],links:path.masks[t],slow:path.slow[t]})
  a.resolve(v,path.grades[t],w.signals[128].subarray(32*t,32*t+32))
}
assert(archived && restoredActive)
for(const k of ['grades','masks','choices','slow']){
  path[k][2500]^=1
  assert.throws(()=>verify(w,policy,path),/mismatch/)
  path[k][2500]^=1
}
// All skipped grades can change without affecting a single ticket.
const alternate=w.potential.map((v,i)=>v.map((g,t)=>g^(i?~path.choices[t]:path.choices[t])))
assert.deepEqual(simulate({...w,potential:alternate},policy),path)

// Boundary fixtures catch off-by-one errors, flickers and censored failures.
const fixture={periods:[{end:100,truth:7,start:0},{end:200,truth:0,start:100},{start:200,end:1200,truth:7}]}
const masks=new Uint32Array(1200).fill(7,0,100).fill(1,216).fill(3,229)
masks[219]=3
const example={masks,grades:new Uint8Array(1200),hits:0}
const m=measure(fixture,example,example)
assert.equal(m.direct,2)
assert.equal(m.strict,1)
assert.deepEqual(m.delay,[80,93,null])
masks[282]=2
assert.equal(measure(fixture,example,example).strict,0)
assert.deepEqual(delays(masks,200,1,true,0),[null])

const result=require('./results/score.json')
assert.deepEqual(result.methods,methods)
assert.equal(network(160000).trace,result.first)
console.log('Checked evidence timing, archive gating, stale tickets, restored paths and the first 32 held-out histories.')
