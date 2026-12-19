'use strict'
const assert=require('node:assert/strict')
const {reader}=require('../budget/bank.cjs')
const {byDomain,local}=require('./reader.cjs')
const {config}=require('../adaptive/simulate.cjs')
const {settings,simulate,groups,crossed}=require('./simulate.cjs')
const {network,options}=require('./run.cjs')
const {inspect,design}=require('./audit.cjs')
const {world}=require('./world.cjs')
const {switches}=require('./measures.cjs')
const base=config('adaptive').interest
for(const bad of [[],[0,0,1,1,2,2,4,4],Array(8),Array(8).fill(-1)])
  assert.throws(()=>byDomain(base,bad))
const cfg=settings('local',options),bank=cfg.interest,f=local(bank)
const neutral=f.current()
assert(Object.isFrozen(neutral)&&neutral.every(w=>w===0.5))
f.update(1,3000)
f.update(2,-3000)
assert.deepEqual(f.current(),[.8,.8,.2,.2,.5,.5,.5,.5])
assert(neutral.every(w=>w===.5))
f.update(3,-3000)
assert.deepEqual(f.freeze(),[3000,-4000,0,0])
f.fade()
assert.deepEqual(f.freeze(),[2775,-3700,0,0])
assert.throws(()=>f.restore([0,0,0]))
assert.throws(()=>f.restore([0,0,0,4001]))
assert.throws(()=>reader({...cfg,method:'adaptive'}))
assert.throws(()=>reader({...cfg,interest:base}))
// Only the group whose observed grades changed can get a different signal.
// Supply identical slot choices so shared trial competition cannot intervene.
const {create}=require('../adaptive/reader.cjs')
for(const changed of [0,1,2,3,4,5,6,7]){
  const a=create('domainAdaptive',bank),b=create('domainAdaptive',bank)
  for(let t=1;t<=64;t++)for(let d=0;d<8;d++){
    const state={wins:()=>8,clock:()=>t}
    a.observe(d,state,0,Number(d===changed))
    b.observe(d,state,0,0)
  }
  for(let d=0;d<8;d++){
    assert.equal(b.weights()[d],.5)
    if(groups[d]===groups[changed])assert(a.weights()[d]<.5)
    else assert.equal(a.weights()[d],b.weights()[d])
  }
}
// A short decline re-arms the slot. Only the next complete block can vote.
for(const wins of [5,6]){
  const rule=create('domainAdaptive',bank)
  for(let t=1;t<=64;t++)rule.observe(0,{wins:()=>8},0,1)
  const before=rule.freeze()
  rule.observe(0,{wins:()=>wins},0,0)
  assert.deepEqual(rule.freeze().signal,before.signal)
  assert.equal(rule.freeze().slots[0][4],wins===5?1:2)
}
const latch=require('../runtime/adapt.cjs')()
for(let t=1;t<=64;t++)latch.observe(0,t,1)
latch.rearm(0)
assert.equal(latch.stage(0),1)
for(let t=65;t<128;t++)assert.equal(latch.observe(0,t,1),-1)
assert.equal(latch.observe(0,128,1),9)

// A single group with the original settings reproduces global choices.
const seed=110005,sim=world(seed,'simultaneous'),plan=design(seed,'simultaneous')
assert.deepEqual(plan.env.events,sim.env.events)
const global=simulate(sim,'adaptive'),one=simulate(sim,'pooled',{keep:850,scale:1000,reset:0})
assert.deepEqual(one,global)
const ref=simulate(sim,'alarm'),expected=simulate(sim,'local',options)
let agent=reader(cfg),restarted=false
for(let t=0;t<10064;t++){
  const ticket=agent.open()
  assert(Object.isFrozen(ticket.recurringByTopic)&&ticket.probes.reduce((s,v)=>s+v)<=1)
  if(t===160){
    assert.throws(()=>agent.open())
    assert.throws(()=>agent.freeze())
    assert.throws(()=>agent.resolve(ticket,[]))
  }
  const hits=[]
  for(let d=0;d<8;d++){
    const i=8*t+d
    assert.equal(ticket.recurringByTopic[d],expected.weights[i]/2000)
    assert.equal(ticket.sources[d]+8*ticket.probes[d],expected.log[i]&11)
    hits.push(expected.log[i]>>2&1)
  }
  agent.resolve(ticket,hits)
  if(t%509===0||(!restarted&&ticket.probes.includes(1)&&t>160)){
    const snapshot=agent.freeze()
    restarted||=snapshot.trial.remaining>0
    agent=reader({...cfg,snapshot})
    assert.deepEqual(agent.freeze(),snapshot)
    assert.throws(()=>reader({...settings('crossed',options),snapshot}))
    assert.throws(()=>reader({...settings('local',{...options,scale:300}),snapshot}))
    snapshot.trial.signal[1]++
    assert.throws(()=>reader({...cfg,snapshot}))
  }
}
assert(restarted)
assert.notDeepEqual(groups,crossed)
inspect(plan.env,'local',expected,ref.log)
for(const [buffer,mask] of [[expected.weights,1],[expected.log,1],[expected.log,4],[expected.log,8]]){
  buffer[40521]^=mask
  assert.throws(()=>inspect(plan.env,'local',expected,ref.log))
  buffer[40521]^=mask
}
const flat=new Uint16Array(80512).fill(1000)
assert(switches(flat,plan).every(e=>e.joint===0&&e.strong===0&&e.all===0))
console.log('Passed signal isolation, single-group equivalence, shared cap, persistence and trace checks.')
if(!process.argv.includes('--development')){
  const report=require('./results/score.json')
  assert.equal(network(120000).trace,report.firstTrace)
  for(const panel of ['simultaneous','sparse']){
    const {trust,domains,counts}=report[panel]
    assert.equal(trust.byMethod.adaptive.joint,0)
    assert.equal(trust.byMethod.pooled.postGap,0)
    assert.equal(Object.values(domains).reduce((s,d)=>s+d.metrics.local.hits,0),counts.local.hits)
  }
  console.log('First reserved network matched all 21 histories and aggregate checks.')
}
