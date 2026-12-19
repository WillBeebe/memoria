// Run the unmodified 96-round panel further down the same random streams.
'use strict'
const fs=require('node:fs')
const {Worker,workerData,isMainThread}=require('node:worker_threads')
const {availableParallelism}=require('node:os')
const {createHash}=require('node:crypto')
const assert=require('node:assert/strict')
const {worlds,environment,simulate}=require('./lab.cjs')
const {learn}=require('./bank.cjs')
const methods=['none','cycle','risk','rise','riskFlat','optional','sparse','stop96']
const root='build/horizon',rounds=10000,length=(rounds+64)*8
const path=i=>root+'/network-'+i+'.bin'
const bank=learn(require('./results/model.json'))
assert.equal(bank.id,'df9464c38d6f9749f313c1635d9d7c363bf30f6e56c4cbd9789b76adfced45ed')
function network(i){
  const env=environment('follow',i,rounds)
  const out=[]
  for(const world of worlds)for(const method of methods){
    const log=simulate(env,world,method,method==='none'?0:1,bank)
    assert.equal(log.length,length)
    out.push(log)
  }
  fs.writeFileSync(path(i),Buffer.concat(out))
}
async function run(){
  fs.mkdirSync(root,{recursive:true})
  const jobs=Math.min(4,availableParallelism())
  await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(__filename,{workerData:{id,jobs}})
    w.on('error',reject)
    w.on('exit',code=>code?reject(Error('worker exit '+code)):resolve())
  })))
  const prefix=createHash('sha256'),trace=createHash('sha256')
  for(let i=0;i<256;i++){
    const data=fs.readFileSync(path(i))
    trace.update(data)
    for(let j=0;j<32;j++){
      const start=j*length,first=data.subarray(start,start+160*8)
      if(j%8<7)prefix.update(first)
      else assert(first.equals(data.subarray(start-5*length,start-5*length+160*8)))
    }
  }
  const digest=prefix.digest('hex')
  assert.equal(digest,require('./results/follow.json').digest)
  console.log('All 96-round prefixes preserved',digest)
  fs.writeFileSync(root+'/trace.txt',trace.digest('hex')+'\n')
}
if(isMainThread)run().catch(e=>{console.error(e);process.exitCode=1})
else {
  const {id,jobs}=workerData
  for(let i=id;i<256;i+=jobs){
    network(i)
    if(id===0&&i%32===0)console.log('Completed network',i)
  }
}
