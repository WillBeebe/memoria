'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {reader,learn}=require('../budget/bank.cjs')
const {compileBank,trial}=require('./reader.cjs')
const bank=learn(require('../budget/results/model.json'))
const interest=compileBank(require('./results/model.json'))
const scores=require('../runtime/interest.cjs')()
assert.equal(scores.priority(63,63,63),0)
assert(scores.priority(64,64,64)>0)
assert.equal(scores.cell(4,2,0,127),0)
assert.equal(scores.cell(5,3,1,128),37)
assert.equal(scores.cell(7,6,1,512),71)
assert.throws(()=>compileBank({kind:'memoria-interest-v1',cells:[]}))
const mock=Object.freeze({id:'test',learned:Object.freeze(Array(72).fill(1))})
const states=Array.from({length:8},()=>({leader:()=>0,wins:()=>4,age:()=>31}))
const alarm={oldest:()=>-1,ready:()=>0}
const scheduler=trial('learned',mock)
assert.equal(scheduler.select(160,states,alarm),-1)
states[1].age=()=>32
assert.equal(scheduler.select(161,states,alarm),-1)
assert.equal(scheduler.select(168,states,alarm),5)
scheduler.observe(1,states[1],1,1)
assert.equal(scheduler.select(169,states,alarm),5)
scheduler.observe(1,states[1],1,0)
assert.equal(scheduler.select(170,states,alarm),-1)
assert.equal(scheduler.select(176,states,alarm),5)
scheduler.observe(1,{leader:()=>1,wins:()=>7},1,1)
assert.equal(scheduler.select(177,states,alarm),-1)
assert.equal(scheduler.select(184,states,{...alarm,ready:()=>185}),-1)
for(let t=192;t<200;t++){
  assert.equal(scheduler.select(t,states,alarm),5)
  scheduler.observe(1,states[1],1,1)
}
assert.equal(scheduler.freeze().remaining,0)
assert.equal(scheduler.select(200,states,alarm),5)
scheduler.observe(1,states[1],1,1)
assert.equal(scheduler.select(201,states,{...alarm,oldest:()=>4}),-1)
assert.equal(scheduler.freeze().remaining,0)

const config={method:'learned',bank,count:1,interest:mock}
const a=reader(config),grades=Array(8).fill(1)
for(let t=0;t<177;t++)a.resolve(a.open(),grades)
const snapshot=JSON.parse(JSON.stringify(a.freeze()))
assert.equal(snapshot.trial.remaining,7)
const b=reader({...config,snapshot})
assert.throws(()=>reader({...config,snapshot,interest}))
for(let t=177;t<280;t++){
  const x=a.open(),y=b.open()
  assert.deepEqual(x,y)
  assert(x.probes.filter(Boolean).length<=1)
  assert.throws(()=>a.open())
  assert.throws(()=>a.freeze())
  assert.throws(()=>a.resolve(x,[...grades,1]))
  const row=t<195?Array(8).fill(0):grades
  a.resolve(x,row)
  b.resolve(y,row)
  assert.throws(()=>a.resolve(x,row))
}
assert.deepEqual(a.freeze(),b.freeze())
const log=require('./run.cjs').network(0)
assert.equal(createHash('sha256').update(log).digest('hex'),'ea522a0e00417ca1997abdd76a54089cbae647e0b8df6cd9a6305f9324409a81')
const verify=()=>require('./audit.cjs').network(0,log)
verify()
log[2000]^=4
assert.throws(verify,/grade divergence/)
log[2000]^=12
assert.throws(verify,/policy divergence/)
console.log('PASS: eligibility, sealed feedback, trial termination and interruption, persistence, tamper rejection and complete sample')
const lifelong=compileBank(require('./results/longer.json'))
const lifeConfig={...config,method:'lifelong',interest:lifelong}
const life=reader(lifeConfig)
for(let t=0;t<240;t++)life.resolve(life.open(),t%5===0?Array(8).fill(0):grades)
const stored=JSON.parse(JSON.stringify(life.freeze()))
const resumed=reader({...lifeConfig,snapshot:stored})
assert.equal(stored.trial.seen.reduce((x,y)=>x+y),8*240)
for(let t=0;t<200;t++){
  const actual=life.open(),restored=resumed.open()
  assert.deepEqual(actual,restored)
  life.resolve(actual,grades)
  resumed.resolve(restored,grades)
}
assert.deepEqual(life.freeze(),resumed.freeze())
const second=require('./run.cjs').network(0,true)
assert.equal(createHash('sha256').update(second).digest('hex'),'415bab0b3c2180d88ba47539a353e56c3ee86f9371f0a406b362f4ddbf2b0530')
require('./audit.cjs').network(0,second,true)
for(const [file,key] of [['score','learned'],['long-score','lifelong']]){
  const report=require('./results/'+file+'.json')
  const {changing,discarded}=report
  for(const [m,r] of Object.entries(changing.metrics)){
    for(const field of ['hits','probes','tries','visits'])
      assert.equal(r[field],['abrupt','gradual','silent'].reduce((sum,k)=>sum+report[k].metrics[m][field],0))
    const x=discarded.metrics[m]
    assert(x.adopted<=x.contact&&x.contact<=discarded.cases&&x.late<=discarded.cases*128)
    assert(r.tries<=r.visits&&r.visits<=r.probes&&r.probes<=changing.rounds)
  }
  const diff=100*(changing.metrics[key].hits-changing.metrics.alarm.hits)/(8*changing.rounds)
  assert(Math.abs(diff-changing.learnedMinus.alarm[0])<0.00000051)
  const adoption=100*(discarded.metrics[key].adopted-discarded.metrics.alarm.adopted)/discarded.cases
  assert(Math.abs(adoption-discarded.adoptionLearnedMinus.alarm[0])<0.00000051)
  assert.equal(report.bothGoals,[changing.learnedMinus.alarm,discarded.adoptionLearnedMinus.alarm]
    .every(([mean,lo])=>mean>0&&lo>=0))
}
console.log('Lifetime state, second network, cohort counts, paired accuracy and decision checks passed')
