'use strict'
const assert=require('node:assert/strict')
const {reader,learn}=require('../budget/bank.cjs')
const {environment}=require('../renewal/run.cjs')
const {scenario}=require('../renewal/audit.cjs')
const {network}=require('./run.cjs')
const {simulate,lifelong,size}=require('./simulate.cjs')
const {compileRank,ranking}=require('./reader.cjs')
const {audit,methods,worlds,delays,diagnostic}=require('./audit.cjs')
const transfer=require('./transfer.cjs')
const make=require('../runtime/rank.cjs')
const scores=require('./results/score.json'),model=require('./results/model.json')
const interest=compileRank(lifelong,model)
assert.throws(()=>compileRank(lifelong,{...model,cells:[]}))
assert.throws(()=>compileRank(lifelong,{...model,cells:[[1,2],...model.cells.slice(1)]}))
assert(Object.isFrozen(interest.rank))
const f=make()
for(const [i,h] of [26,27,32,40,41].entries()){
  f.seed(i*4,h,h,0,0)
  assert.equal(f.cell(i*4,64,0,32),18*[0,1,2,2,3][i])
}
for(const [i,age] of [32,63,64,95,96,127,128,191,192,383,384].entries())
  assert.equal(f.cell(0,64,2,age),Math.floor(i/2))
assert.deepEqual([2,3,4,5].map(w=>f.cell(0,64,w,32)),[0,6,6,12])
assert.equal(f.priority(0,0),0)
assert.equal(f.priority(64,1),7813)
const history=make()
for(let n=1;n<=32;n++)history.observe(1,n,Number(n<=26))
for(let n=1;n<=127;n++)history.observe(0,n,Number(n<=118))
assert.equal(history.active(),0)
history.observe(0,128,0)
assert.equal(history.evidence(),4)
assert.equal(history.cell(0,128,1,32),72)
assert.equal(history.cell(1,32,5,400),107)
assert.equal(history.cell(4,32,2,32),0) // different topic
history.observe(4,1,1)
assert.equal(history.current(4),1)
assert.equal(history.current(0),0)
for(let n=129;n<=256;n++)history.observe(0,n,1)
assert.equal(history.evidence(),4) // at most one vote per topic
for(const h of [115,116,117]){
  const s=make()
  for(let n=1;n<=128;n++)s.observe(0,n,Number(n<=h))
  assert.equal(s.high(0),Number(h>=116))
  assert.equal(s.signal(0),0)
}
// Threshold applies to the same pool for both selectors. Exclude leaders,
// cooling topics and slots that have not been absent long enough.
const states=Array.from({length:8},()=>({leader:()=>0,wins:()=>2,age:j=>[999,32,31,64][j]}))
const seen=Array(32).fill(64),alarm={ready:d=>d===0?161:0}
for(const min of [60000,60001])for(const oldest of [false,true]){
  const config=Object.freeze({...interest,minimum:min,rank:Object.freeze([60000,...Array(107).fill(0)])})
  const rule=ranking(config,oldest)
  const pick=()=>rule.select(160,states,alarm,seen,require('../runtime/interest.cjs')())
  assert.equal(pick(),min===60000?(oldest?7:5):-1)
}
const tie=ranking(Object.freeze({...interest,rank:Object.freeze(Array(108).fill(60000))}),false)
assert.equal(tie.select(160,states,alarm,seen,require('../runtime/interest.cjs')()),7)
// Score only the affected topic and source, enforce the 32-round exclusion,
// require a full 8-round window, and censor even an eventual late recovery.
const event={pair:[1,2],state:[false,true,false],t:200}
const labels={roles:[0,1,2,3,0,1,2,3],events:[{},event]}
const ref=Buffer.alloc(size),log=Buffer.alloc(size)
for(let k=0;k<5;k++)log[8*(200+k)+1]=3
ref[8*167+1]=3
assert.deepEqual(delays(labels,ref,log),[[1,0,7]])
ref[8*168+1]=3
log.fill(0)
for(let k=124;k<=128;k++)log[8*(200+k)+1]=3
assert.deepEqual(delays(labels,ref,log),[[0,124,128]])
const d=diagnostic([{t:90,pair:[0],state:[true]},event],labels.roles)
d.score(210,[5,7],7,5,new Int32Array(32))
assert.equal(d.totals.uniform,0.5)
assert.equal(d.totals.unseenPicks,1)
const cfg={method:'targeted',count:1,bank:learn(require('../budget/results/model.json')),interest}
const env=environment(60000)
let agent=reader(cfg),restarts=0
const continued=Buffer.alloc(size)
for(let t=0;t<10064;t++){
  const batch=agent.open()
  if(t===170){
    assert.throws(()=>agent.freeze())
    assert.throws(()=>agent.resolve(batch,[1]))
  }
  const hits=batch.sources.map((s,i)=>env.grade('silent',8*t+i,s))
  for(let i=0;i<8;i++)continued[8*t+i]=batch.sources[i]+4*hits[i]+8*batch.probes[i]
  agent.resolve(batch,hits)
  if(t%311===0){
    const snapshot=agent.freeze()
    if(snapshot.trial.rank.votes.some(v=>v>0))restarts++
    const resumed=reader({...cfg,snapshot})
    assert.deepEqual(resumed.freeze(),snapshot)
    assert.throws(()=>reader({...cfg,snapshot,interest:compileRank(lifelong,model,8,61000)}))
    const a=agent.open(),b=resumed.open()
    assert.deepEqual(a,b)
    agent=reader({...cfg,snapshot})
  }
}
assert(restarts>0)
const rotating=transfer.alternate(70000),changed=Array(8).fill(false)
for(const e of rotating.env.events){
  for(const d of e.pair){
    changed[d]=!changed[d]
    const s=e.slots[d]
    assert(changed[d]?s>=0&&s<4:s===-1)
    for(let j=0;j<4;j++){
      const k=8*e.t+d
      const rate=j===s?94:[78,55,58,38][rotating.env.roles[4*d+j]]
      const u=rotating.env.raw.readUInt32BE(4096+16*k+4*j)/4294967296
      assert.equal(rotating.grade('rotating',k,j),Number(u<rate/100))
    }
  }
  assert.deepEqual(e.state,changed)
}
assert.equal(transfer.network(70000).trace,scores.transfer.firstTrace)
const logs={}
for(const w of worlds){
  logs[w]={}
  for(const m of methods)logs[w][m]=simulate(env,w,m,m==='lifelong'?lifelong:interest)
}
assert(continued.equals(logs.silent.targeted))
const checked=audit(60000,logs,scores.spec)
const result=network(60000)
assert.equal(result.trace,scores.firstTrace)
assert.deepEqual(result.ranking,checked.ranking)
for(const mask of [1,4,8]){
  logs.silent.targeted[8*9376]^=mask
  assert.throws(()=>audit(60000,logs,scores.spec))
  logs.silent.targeted[8*9376]^=mask
}
assert(scenario(60000).events.every((e,j,a)=>e.t>=64&&e.t<=10064-256&&(!j||e.t-a[j-1].t>=256)))
assert(scores.passed&&scores.discarded.change.adoption[1]>0&&scores.discarded.change.contactDelay[2]<0)
assert(scores.changing.change[1]>=0&&scores.ranking.picksVsUniform[1]>0&&scores.transfer.accuracy.change[2]<0)
console.log('Targeting thresholds, restoration, censoring, two replays and independent trace checks passed.')
