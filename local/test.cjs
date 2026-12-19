'use strict'
const assert=require('node:assert/strict')
const {reader,restore,policy}=require('./reader.cjs')
const {dither,options}=require('./graph.cjs')
const {experiment,tree}=require('./scale.cjs')
const {schedule}=require('./serve.cjs')
const {background}=require('./background.cjs')
const nullRuns=require('./results/background.json')
assert.deepEqual(background(1023,'local'),nullRuns[0])
for(const trial of nullRuns){
  assert.equal(trial.groups,trial.rounds*Math.ceil(trial.n/8))
  assert(trial.signs<=8*trial.packed&&trial.packed<trial.groupCost)
  assert(trial.peakRaised<trial.n)
}
const {cfg:matched}=require('./direct.cjs')
const {network,policies}=require('./run.cjs')
const {advance}=require('../runtime/attention.cjs')()
const {pairs}=require('../links/world.cjs')
const result=require('./results/score.json')

assert.deepEqual(policies.local,policy)
assert.deepEqual(result.policies,policies)
assert.throws(()=>reader(2,[[0,1],[0,1]]))
for(const e of [[0,2],[1,0],[0,0],[0,1.5]]) assert.throws(()=>reader(2,[e]))
for(const cfg of [{low:128},{pilot:5},{region:1},{jitter:4000},{peak:129},{opening:4}])
  assert.throws(()=>options(cfg))
assert.equal(experiment(31).raisedNodes,6)
assert.equal(experiment(31,policies.direct).raisedNodes,2)
assert.equal(experiment(31,matched).raisedNodes,2)
assert.equal(advance(12400,100,0,10,4200,2048,0,1,0),12400)
assert.equal(advance(12400,100,0,10,4200,2048,0,1,1),12600)

// The local scheduler must preserve IDs, budgets and shard boundaries.
const counts=Uint8Array.from({length:521},(_,i)=>[128,32,10,0,10][i%5])
const delivered=new Uint8Array(counts.length)
let batches=0,work=0
const actual=schedule(counts,(q,ids)=>{
  batches++
  work+=q
  assert(ids.length>0&&ids.length<=8)
  for(const i of ids){
    assert.equal(i>>>8,ids[0]>>>8)
    assert.equal(delivered[i],0)
    delivered[i]=q
  }
})
assert.deepEqual(delivered,counts)
assert.deepEqual(actual,{batches,work})
assert.throws(()=>schedule(Uint8Array.of(129),()=>{}))
assert.throws(()=>schedule(counts,()=>{},0))
assert.deepEqual(schedule(new Uint8Array(9).fill(10),()=>{}),{batches:2,work:20})
assert.deepEqual(schedule(new Uint8Array(4),()=>assert.fail()),{batches:0,work:0})
assert.deepEqual(experiment(1023),require('./results/scale.json')[0])

// Threshold, hysteresis, and a decision that stays local when invited.
assert.equal(advance(8000,200,0,2,4200,2048,0,0,1),12400)
assert.equal(advance(8000,200,0,2,4200,2048,1,0,1),8398)
assert.equal(advance(8000,199,0,2,4200,2048,-1,0,1),12400)
assert.equal(advance(8000,9000,9000,2,4200,2048,0,1,1),8000)
assert.equal(advance(8000,9000,9000,2048,4200,2048,0,1,1),1)
assert.equal(advance(12401,-2001,0,4,4200,2048,0,1,1),1)
assert.equal(advance(12401,0,0,3,4200,2048,0,1,1),0)
const offsets=Array.from({length:100},(_,t)=>dither(3,t,7,1200))
assert(offsets.every(x=>Number.isInteger(x)&&Math.abs(x)<=1200))
assert(offsets.some(x=>x<0)&&offsets.some(x=>x>0))
assert(offsets.some((x,t)=>x!==dither(3,t,8,1200)))

const edges=tree(31), grades=new Uint8Array(31)
const start=reader(31,edges).snapshot()
start.state.tick=256
start.state.streak.fill(128)
start.state.state[2]=2*(policy.trigger-1)
const a=restore(start), ticket=a.decide()
assert(ticket.counts.every(q=>q===10))
assert.throws(()=>a.decide())
assert.throws(()=>a.snapshot())
const empty=new Uint32Array(ticket.words)
assert.throws(()=>a.resolve({...ticket},grades,empty))
assert.throws(()=>a.resolve(ticket,grades.slice(1),empty))
assert.throws(()=>a.resolve(ticket,grades,empty.slice(1)))
assert.throws(()=>a.resolve(ticket,grades,empty.map(()=>1024)),/padding/)
ticket.counts.fill(0)
ticket.requested.fill(0)
ticket.offsets.fill(0)
ticket.choices.fill(1)
a.resolve(ticket,grades,empty)
assert.throws(()=>a.resolve(ticket,grades,empty))
const hot=a.snapshot()
assert.equal(hot.state.state[2],12400)
for(const bad of [{tick:-1},{keep:[9]},{prior:grades.map(()=>5)}, {state:edges.map(()=>999999)}])
  assert.throws(()=>restore({...hot,state:{...hot.state,...bad}}))
const b=restore(JSON.parse(JSON.stringify(hot)))
const u=a.decide(), v=b.decide()
assert.deepEqual(u,v)
assert.equal(u.requested[2],32)
assert.equal(u.requested[1],10) // 0–2 did not receive an invitation from 1–3.
assert.equal(u.counts[0],32)
assert.throws(()=>a.resolve(v,grades,empty))
const other=new Uint32Array(u.words)
other[u.offsets[0]]=0xfffffc00
a.resolve(u,grades,new Uint32Array(u.words))
b.resolve(v,grades,other)
// A difference only in node 0's extra 22 signs changes the adjacent 0–1
// likelihood. The quiet link 0–2 must not be able to consume those signs.
assert.notEqual(a.snapshot().state.strength[0],b.snapshot().state.strength[0])
assert.equal(a.snapshot().state.strength[1],b.snapshot().state.strength[1])

// Check public ticket decisions against the fast batch runner, including
// unaligned signs and a process restart mid-history, without the hidden roles.
let checked=0
const row=network(210000,(world,cfg,path)=>{
  if(cfg!==policies.noisy||checked++) return
  let r=reader(8,pairs,cfg)
  const packed=x=>x.reduce((a,v,i)=>a|(v<<i),0)
  for(let t=0;t<10000;t++){
    if(t===5000) r=restore(JSON.parse(JSON.stringify(r.snapshot())))
    const x=r.decide(), w=new Uint32Array(x.words), y=new Uint8Array(8)
    assert.equal(packed(x.choices),path.choices[t])
    assert.equal(packed(x.links),path.masks[t])
    assert.equal(packed(x.requested.map(q=>Number(q>cfg.low))),path.probes[t])
    for(let i=0;i<8;i++){
      const count=x.counts[i]
      assert.equal(count,path.asks[8*t+i])
      y[i]=path.grades[t]>>i&1
      for(let bit=0;bit<count;bit++){
        const sign=world.signals[128][32*t+4*i+(bit>>5)]>>>(bit%32)&1
        w[x.offsets[i]+(bit>>5)]|=sign<<(bit%32)
      }
    }
    r.resolve(x,y,w)
  }
})
assert.equal(checked,7)
assert.equal(row.trace,result.first)
assert.notDeepEqual(row.local,row.noisy)
console.log('Local curiosity passed replay, sparse fanout, partial reads, restart and noisy decisions.')
