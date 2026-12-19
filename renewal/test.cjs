'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {network}=require('./run.cjs')
const {scenario,replay}=require('./audit.cjs')
const {reader,learn}=require('../budget/bank.cjs')
const bank=learn(require('../budget/results/model.json'))
const options={method:'alarm',count:1,bank}
const a=reader(options)
const round=(r,hits)=>{
  const batch=r.open()
  r.resolve(batch,hits)
  return batch
}
const ok=Array(8).fill(1),fail=[0,0,1,1,1,1,1,1]
for(let t=0;t<160;t++)round(a,ok)
for(let i=0;i<6;i++)assert.equal(round(a,fail).probes.indexOf(1),-1)
assert.deepEqual(a.freeze().alarm[0],[0,12,166,0])
assert.deepEqual(a.freeze().alarm[1],[0,12,166,0])
const b=reader({...options,snapshot:JSON.parse(JSON.stringify(a.freeze()))})
const token=a.open()
assert.throws(()=>a.open())
assert.throws(()=>a.freeze())
assert.throws(()=>a.resolve(token,[...fail,0]))
a.resolve(token,fail)
assert.throws(()=>a.resolve(token,fail))
assert.deepEqual(token,round(b,fail))
for(let t=167;t<190;t++){
  const batch=round(a,fail)
  assert.deepEqual(batch,round(b,fail))
  assert.equal(batch.probes.indexOf(1),t<178?0:1)
}
assert.deepEqual(a.freeze().alarm[0],[0,0,0,242])
for(let t=190;t<248;t++)assert.equal(round(a,fail).probes.indexOf(1),-1)
assert.equal(round(a,ok).probes.indexOf(1),0)
const control=require('../runtime/renewal.cjs')()
for(let t=160;t<166;t++)control.grade(0,t,1,0)
assert.equal(control.debt(0),0)
assert.equal(control.oldest(),-1)
for(const method of ['hybrid','periodic','alarm']){
  const r=reader({...options,method})
  for(let t=0;t<300;t++){
    const {probes}=round(r,ok)
    if(t>=160)assert.equal(probes.includes(1),method!=='alarm'&&(t-160)%64===0)
  }
}
const log=network(0)
assert.equal(createHash('sha256').update(log).digest('hex'),'c65a9db6895f6d196ee6f6d4edbb50d8bb5ae2a85bc98ffd6b749b251016ec25')
const env=scenario(0),block=log.subarray(4*80512,5*80512)
const check=()=>replay(env,'stable','alarm',block,new Int8Array(9904))
check()
block[4000]^=4
assert.throws(check,/grade divergence/)
block[4000]^=12
assert.throws(check,/policy divergence/)
console.log('PASS: sealed feedback, error threshold, queue, restarts, cooldown, sensing, restoration and tamper checks')
// The offline report and regular CI use the published multi-network summary.
const saved=require('./results/score.json')
const groups=['abrupt','gradual','silent']
for(const [method,r] of Object.entries(saved.changing.metrics)){
  const others=groups.map(g=>saved[g].metrics[method])
  for(const k of ['hits','probes','bursts','unaffectedEarly','detectedEvents','multiple'])
    assert.equal(r[k],others.reduce((n,x)=>n+x[k],0))
  for(const k of ['before','early','topics','adopted','hits128'])
    assert.equal(r.aligned[k],others.reduce((n,x)=>n+x.aligned[k],0))
  for(let i=0;i<10;i++)
    assert.equal(r.aligned.probesBy32[i],others.reduce((n,x)=>n+x.aligned.probesBy32[i],0))
  const silent=saved.silent.metrics[method]
  for(const k of ['before','early','topics','adopted','hits128'])
    assert.equal(silent.aligned[k],silent.improved[k]+silent.reverted[k])
}
for(const key of ['changing','stable',...groups]){
  const {runs,metrics,pairedPoints}=saved[key]
  assert.equal(metrics.alarm.probes,metrics.shifted.probes)
  assert.equal(metrics.alarm.aligned.topics,30*runs)
  assert.equal(metrics.risk.probes,10000*runs)
  const delta=(metrics.alarm.hits-metrics.stop96.hits)*100/(runs*80000)
  assert(Math.abs(pairedPoints['alarm-stop96'][0]-delta)<0.00000051)
}
console.log('Verified paired counts, probe use and published chart inputs')
