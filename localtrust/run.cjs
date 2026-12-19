'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const {availableParallelism}=require('node:os')
const {Worker,workerData,isMainThread,parentPort}=require('node:worker_threads')
const {world,panels}=require('./world.cjs')
const {simulate,methods}=require('./simulate.cjs')
const {design,inspect}=require('./audit.cjs')
const {switches,weight}=require('./measures.cjs')
const options=Object.freeze({keep:925,scale:200,reset:5})
const hash=x=>createHash('sha256').update(x).digest('hex')
assert.equal(hash(fs.readFileSync('adaptive/results/model.json')),'a4773ad3d65f7002cd7ebb3ce5ae3be6c2f53e45e539b5154b5b4a4b8c400d0c')
function network(seed){
  assert(Number.isInteger(seed)&&seed>=120000&&seed<120256)
  const result={seed},trace=createHash('sha256')
  for(const panel of panels){
    const sim=world(seed,panel),plan=design(seed,panel)
    const {env,bounds,regimes}=plan
    assert.deepEqual(sim.regimes,regimes)
    assert.deepEqual(sim.bounds,bounds)
    assert.deepEqual(sim.env.events,env.events)
    const metrics={}
    let ref
    for(const m of methods){
      const data=simulate(sim,m,options),{log,weights}=data
      ref??=log
      trace.update(log)
      const r=inspect(env,m,data,ref)
      if(weights){
        const encoded=Buffer.alloc(weights.length*2)
        weights.forEach((w,i)=>encoded.writeUInt16LE(w,i*2))
        trace.update(encoded)
        r.endWeights=regimes.map((_,i)=>bounds.slice(1).map(t=>weight(weights,i,t)))
        if(panel!=='shared')r.switches=switches(weights,plan)
      }
      const hits=[0,0,0,0],probes=[0,0,0,0]
      for(let k=512;k<log.length;k++){
        const d=(k%8)>>1
        hits[d]+=log[k]>>2&1
        probes[d]+=log[k]>>3
      }
      assert.equal(r.hits,hits.reduce((a,b)=>a+b))
      assert.equal(r.probes,probes.reduce((a,b)=>a+b))
      assert.equal(r.cases,metrics.alarm?.cases??r.cases)
      metrics[m]={...r,domainHits:hits,domainProbes:probes}
    }
    result[panel]={bounds,regimes,metrics}
  }
  result.trace=trace.digest('hex')
  return result
}
async function main(){
  const jobs=Math.min(6,availableParallelism())
  const groups=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(__filename,{workerData:{id,jobs}})
    w.once('message',resolve)
    w.once('error',reject)
    w.once('exit',code=>{if(code)reject(Error('worker exit '+code))})
  })))
  const networks=groups.flat().sort((a,b)=>a.seed-b.seed)
  assert.equal(networks.length,256)
  networks.forEach((n,i)=>assert.equal(n.seed,120000+i))
  const trace=hash(networks.map(n=>n.trace).join(''))
  fs.mkdirSync('build/localtrust',{recursive:true})
  fs.writeFileSync('build/localtrust/audit.json',JSON.stringify({methods,panels,options,networks,trace})+'\n')
  console.log('Verified 5,376 histories, 430,080,000 scored choices plus warm-up.',trace)
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else{
    const rows=[]
    for(let i=workerData.id;i<256;i+=workerData.jobs){
      rows.push(network(120000+i))
      if(!workerData.id&&rows.length%8===0)console.log('Worker 0 finished',rows.length,'networks')
    }
    parentPort.postMessage(rows)
  }
}
module.exports={network,options}
