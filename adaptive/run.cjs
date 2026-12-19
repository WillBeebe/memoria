'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const {availableParallelism}=require('node:os')
const {Worker,workerData,isMainThread,parentPort}=require('node:worker_threads')
const {world,paths}=require('./world.cjs')
const {calendar,audit}=require('./audit.cjs')
const {simulate,config}=require('./simulate.cjs')
const methods=['alarm','lifelong','targeted','fixedR','fixedU','fixedHalf','adaptive']
const options=Object.freeze({period:8,floor:500000,keep:850})
const hash=x=>createHash('sha256').update(x).digest('hex')
assert.equal(hash(fs.readFileSync('adaptive/results/model.json')),'a4773ad3d65f7002cd7ebb3ce5ae3be6c2f53e45e539b5154b5b4a4b8c400d0c')
const bank=config('adaptive').interest
for(const [k,v] of Object.entries(options))assert.equal(bank[k],v)

function mean(weights,end){
  let s=0
  for(let t=end-512;t<end;t++)s+=weights[t]
  return s/(512*2000)
}
function transition(weights,placebo,start,end,to){
  const pre=mean(weights,start),post=mean(weights,end),sign=to==='R'?1:-1
  let window=0,lag=2000,crossed=0
  for(let k=0;k<2000;k++){
    window+=weights[start+k]
    if(k>=128)window-=weights[start+k-128]
    if(k>=127&&sign*(window-128000)>0){
      lag=k+1
      crossed=1
      break
    }
  }
  return {to,pre,post,lag,crossed,initiallyOld:Number(sign*(pre-0.5)<0),
    placebo:sign*(mean(placebo,end)-mean(placebo,start))}
}
function network(seed){
  assert(Number.isInteger(seed)&&seed>=100000&&seed<100256)
  const row={seed},weights={},trace=createHash('sha256')
  for(const path of paths){
    const sim=world(seed,path),{env,bounds}=calendar(seed,path)
    assert.deepEqual(sim.bounds,bounds)
    assert.deepEqual(sim.env.events,env.events)
    const metrics={}
    let ref
    for(const method of methods){
      const data=simulate(sim,method,options)
      const {log}=data
      if(!ref)ref=log
      trace.update(log)
      if(data.weights){
        const encoded=Buffer.alloc(data.weights.length*2)
        data.weights.forEach((w,i)=>encoded.writeUInt16LE(w,i*2))
        trace.update(encoded)
      }
      if(method==='adaptive')weights[path]=data.weights
      const checked=audit(env,method,options,data,ref)
      const phases=[]
      for(let i=0;i<path.length;i++){
        let hits=0,probes=0
        for(let k=bounds[i]*8;k<bounds[i+1]*8;k++){
          hits+=log[k]>>2&1
          probes+=log[k]>>3
        }
        phases.push({hits,probes})
      }
      for(const key of ['hits','probes'])assert.equal(checked[key],phases.reduce((s,r)=>s+r[key],0))
      assert.equal(checked.cases,metrics.alarm?.cases??checked.cases)
      metrics[method]={...checked,phases}
    }
    row[path]={bounds,metrics}
  }
  for(const path of ['RUR','URU']){
    const {bounds}=row[path]
    row[path].switches=[1,2].map(i=>transition(weights[path],weights[path[i-1]],bounds[i],bounds[i+1],path[i]))
    // Same observations and decisions imply identical pre-decision weights
    // right up to and including the first hidden boundary.
    assert.deepEqual(weights[path].slice(0,bounds[1]+1),weights[path[0]].slice(0,bounds[1]+1))
  }
  row.trace=trace.digest('hex')
  return row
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
  networks.forEach((r,i)=>assert.equal(r.seed,100000+i))
  const trace=hash(networks.map(n=>n.trace).join(''))
  fs.mkdirSync('build/adaptive',{recursive:true})
  fs.writeFileSync('build/adaptive/audit.json',JSON.stringify({trace,methods,paths,options,networks})+'\n')
  console.log('Reconstructed 7,168 histories including selected grades, probes and weights.',trace)
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else{
    const rows=[]
    for(let i=workerData.id;i<256;i+=workerData.jobs){
      rows.push(network(100000+i))
      if(workerData.id===0&&rows.length%4===0)console.log('Completed',rows.length,'networks on worker 0 of',workerData.jobs)
    }
    parentPort.postMessage(rows)
  }
}
module.exports={network,transition}
