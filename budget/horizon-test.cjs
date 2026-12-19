'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {environment,simulate,worlds}=require('./lab.cjs')
const {learn}=require('./bank.cjs')
const bank=learn(require('./results/model.json'))
const recorded=require('./results/horizon.json')
const short=require('./results/follow.json')
const methods=['none','cycle','risk','rise','riskFlat','optional','sparse','stop96']
// Run a complete network in ordinary CI. The large replay is opt-in.
const env=environment('follow',0,10000),digest=createHash('sha256')
for(const world of worlds){
  for(const method of methods){
    const log=simulate(env,world,method,method==='none'?0:1,bank)
    assert.equal(log.length,10064*8)
    digest.update(log)
  }
}
assert.equal(digest.digest('hex'),'65e770a57ca3262a3c804350e13b6d86a8acf38b7697cb0ab882e655256d5671')
for(const [name,{networkFutures,metrics,curve}] of Object.entries(recorded.conditions)){
  const n=name==='all'?1024:256
  assert.equal(networkFutures,n)
  for(const key of methods){
    const {progress,vsNone,last1000Visits}=metrics[key]
    const prev=short.conditions[name].metrics[key==='stop96'?'risk':key]
    assert.equal(progress[0][0],prev.hits)
    assert.equal(progress[0][2],prev.probes)
    assert(last1000Visits<=n*2000)
    for(const [i,[hits,marked,probes,adopted]] of progress.entries()){
      const t=recorded.steps[i]
      assert(marked<=n*t*2&&hits-marked<=n*t*6&&adopted<=n*2&&probes<=n*t)
      if(key==='stop96')assert.equal(probes,96*n)
      if(name==='all')for(let j=0;j<4;j++)
        assert.equal(progress[i][j],worlds.reduce((s,w)=>s+recorded.conditions[w].metrics[key].progress[i][j],0))
    }
    if(key!=='none'){
      const diff=progress.at(-1)[0]-metrics.none.progress.at(-1)[0]
      assert(Math.abs(100*diff/(n*80000)-vsNone[0])<=0.000000501)
    }
  }
  for(const [i,t] of recorded.steps.entries()){
    assert.deepEqual(curve.find(x=>x[0]===t),[t,...['none','risk','stop96'].map(k=>metrics[k].progress[i][0])])
  }
  const crossing=metrics.stop96.lasting
  const near=curve.filter(([t])=>t===crossing-1||t===crossing)
  if(crossing!==null){
    assert.equal(near.length,2)
    assert(near[0][3]<=near[0][1]&&near[1][3]>near[1][1])
  }
}
console.log('10,000-round sample, checkpoints, paired estimates and early probe cutoff passed')
