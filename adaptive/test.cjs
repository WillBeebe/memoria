'use strict'
const assert=require('node:assert/strict')
const {compile}=require('./reader.cjs')
const model=require('./results/model.json')
const {reader}=require('../budget/bank.cjs')
const {world}=require('./world.cjs')
const {simulate,config}=require('./simulate.cjs')
const {audit,calendar}=require('./audit.cjs')
const {network,transition}=require('./run.cjs')
const make=require('../runtime/adapt.cjs')
const f=make()
const bank=compile(model)
assert.deepEqual([bank.evidence[0],bank.evidence[11]],[1046,-1576])
assert.throws(()=>compile({...model,R:{cells:[],events:[]}}))
assert.throws(()=>compile(model,{keep:1001}))
assert.throws(()=>compile(model,{period:7}))
assert(Object.isFrozen(bank.evidence)&&Object.isFrozen(bank.r))
assert.equal(f.weight(),500)
f.update(6000)
assert.equal(f.signal(),4000)
assert.equal(f.weight(),1000)
f.update(-5001)
assert.equal(f.weight(),0)
f.fade(850)
assert.equal(f.signal(),-851)
f.update(851)
assert.equal(f.weight(),500)
assert.equal(f.score(1000,-500,500),250000)
function block(id,n,h){
  let event
  for(let i=1;i<=64;i++){
    event=f.observe(id,64*n+i,Number(i<=h))
    if(i<64)assert.equal(event,-1)
  }
  return event
}
assert.equal(block(0,0,58),-1)
assert.equal(block(0,1,59),8)
assert.equal(block(0,2,64),-1)
assert.equal(block(0,3,53),-1)
assert.equal(block(0,4,60),-1)
assert.equal(block(0,5,52),-1)
assert.equal(block(0,6,59),9)
assert.equal(block(1,0,59),10)
assert.equal(block(4,0,59),8)
// At identical counts and grades, a changed signal can change the trial.
// A synthetic bank makes the two preferred candidates unambiguous.
const {create}=require('./reader.cjs')
const sample={...bank,r:Array(120).fill(0),u:Array(120).fill(0)}
sample.r[24]=1000001
sample.u[25]=1000001
const fake=Object.freeze(sample)
const states=Array.from({length:8},()=>({leader:()=>0,wins:()=>2,age:j=>[1,32,64,31][j]}))
for(const [signal,winner] of [[1000,1],[-1000,2]]){
  const rule=create('adaptive',fake),snapshot=rule.freeze()
  rule.restore({...snapshot,signal},0)
  assert.equal(rule.select(160,states,{oldest:()=>-1,ready:()=>0}),winner)
}
const flat=new Uint16Array(10064).fill(1000)
assert.equal(transition(flat,flat,3000,6600,'R').crossed,0)
flat.fill(2000)
flat.fill(0,3000)
assert.deepEqual(transition(flat,flat,3000,6600,'U'),
  {to:'U',pre:1,post:0,lag:128,crossed:1,initiallyOld:1,placebo:1})
flat.fill(2000,3000)
assert.equal(transition(flat,flat,3000,6600,'U').lag,2000)

// Changing hidden dates alone cannot change the reader's actions. Replay
// identical grades through two different schedules until their first rise
// with a different recipient, then restore during an active trial.
const seed=90002,path='RUR',opt={period:8,floor:500000,keep:850}
const env=world(seed,path),constant=world(seed,'R'),schedule=calendar(seed,path)
const cfg=config('adaptive',opt),other=config('adaptive',{...opt,keep:950})
const reference=simulate(env,'adaptive',opt)
const steady=simulate(constant,'adaptive',opt)
const until=env.env.events.find((e,i)=>e.pair.some(d=>e.slots[d]!==constant.env.events[i].slots[d]))?.t??10064
assert(until>=env.bounds[1])
assert(reference.log.subarray(0,8*until).equals(steady.log.subarray(0,8*until)))
assert.deepEqual(reference.weights.slice(0,until+1),steady.weights.slice(0,until+1))
let agent=reader(cfg),savedTrial=false
for(let t=0;t<10064;t++){
  const b=agent.open(),hits=[]
  if(t===0){
    assert.throws(()=>agent.open())
    assert.throws(()=>agent.freeze())
    assert.throws(()=>agent.resolve(b,[1]))
  }
  assert.equal(Math.round(b.recurring*2000),reference.weights[t])
  for(let j=0;j<8;j++){
    const x=reference.log[8*t+j]
    assert.equal(x&3,b.sources[j])
    assert.equal(x>>3,b.probes[j])
    hits.push(x>>2&1)
  }
  agent.resolve(b,hits)
  if(t%317===0||(!savedTrial&&b.probes.includes(1)&&t>=160)){
    const snapshot=agent.freeze()
    savedTrial||=snapshot.trial.remaining>0
    agent=reader({...cfg,snapshot})
    assert.deepEqual(agent.freeze(),snapshot)
    assert.throws(()=>reader({...other,snapshot}))
    snapshot.trial.signal++
    assert.throws(()=>reader({...cfg,snapshot}))
  }
}
assert(savedTrial)
const ref=simulate(env,'alarm').log
audit(schedule.env,'adaptive',opt,reference,ref)
for(const mask of [1,4,8]){
  reference.log[8012]^=mask
  assert.throws(()=>audit(schedule.env,'adaptive',opt,reference,ref))
  reference.log[8012]^=mask
}
reference.weights[5400]^=1
assert.throws(()=>audit(schedule.env,'adaptive',opt,reference,ref))
console.log('Conditional evidence, repeated signals, cooldown, deadlines, prefix equality, mid-trial restore and tamper rejection passed.')
if(!process.argv.includes('--development')){
  const result=require('./results/score.json')
  const first=network(100000)
  assert.equal(first.trace,result.firstTrace)
  for(const d of ['R','U']){
    const s=result['to'+d]
    assert.equal(s.all.n,512)
    assert(s.initiallyOld.n<=512&&s.all.within<=512)
  }
  assert.equal(result.mixed.rounds,5120000)
  assert.equal(result.mixed.totals.adaptive.hits,result.duringR.totals.adaptive.hits+result.duringU.totals.adaptive.hits)
  console.log('First held-out network matched all 28 histories and published aggregate checks.')
}
