'use strict'
const {createHash}=require('node:crypto')
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {availableParallelism}=require('node:os')
const {Worker,workerData,isMainThread,parentPort}=require('node:worker_threads')
const {environment}=require('../renewal/run.cjs')
const {simulate,lifelong}=require('./simulate.cjs')
const {compileRank}=require('./reader.cjs')
const {audit,worlds,methods}=require('./audit.cjs')
const digest=bytes=>createHash('sha256').update(bytes).digest('hex')
const file=fs.readFileSync('targeting/results/model.json')
assert.equal(digest(file),'ff5ae3a40a3ab862af03149ada75ec24a00789b92dcb1e7ea5a8d57b5b57f9f6')
const spec=Object.freeze({period:8,minimum:60000,gate:4})
const bank=compileRank(lifelong,JSON.parse(file))
for(const [key,value] of Object.entries(spec))assert.equal(bank[key],value)
function network(seed){
  assert(Number.isInteger(seed)&&seed>=60000&&seed<60256)
  const env=environment(seed),logs={},trace=createHash('sha256')
  for(const w of worlds){
    logs[w]={}
    for(const m of methods){
      const log=simulate(env,w,m,m==='lifelong'?lifelong:bank)
      trace.update(log)
      logs[w][m]=log
    }
  }
  return {seed,trace:trace.digest('hex'),...audit(seed,logs,spec)}
}
async function main(){
  const jobs=Math.min(availableParallelism(),4)
  const parts=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const worker=new Worker(__filename,{workerData:{id,jobs}})
    worker.once('message',resolve)
    worker.once('error',reject)
    worker.once('exit',code=>{if(code)reject(Error('worker exit '+code))})
  })))
  const networks=parts.flat().sort((a,b)=>a.seed-b.seed)
  assert.equal(networks.length,256)
  networks.forEach((net,i)=>assert.equal(net.seed,60000+i))
  const trace=digest(networks.map(n=>n.trace).join(''))
  fs.mkdirSync('build/targeting',{recursive:true})
  fs.writeFileSync('build/targeting/audit.json',JSON.stringify({trace,spec,worlds,methods,networks})+'\n')
  console.log('Reconstructed 4,096 histories with 327,680,000 scored choices and warm-ups.',trace)
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else{
    const rows=[]
    for(let i=workerData.id;i<256;i+=workerData.jobs)rows.push(network(60000+i))
    parentPort.postMessage(rows)
  }
}
module.exports={network}
