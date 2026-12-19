'use strict'
const {Worker,workerData,isMainThread,parentPort}=require('node:worker_threads')
const {availableParallelism}=require('node:os')
function parallel(file,start,n,network,finish) {
  if(!isMainThread) {
    const rows=[]
    for(let i=workerData.id;i<n;i+=workerData.jobs) rows.push(network(start+i))
    parentPort.postMessage(rows)
    return
  }
  const jobs=Math.min(5,availableParallelism())
  Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(file,{workerData:{id,jobs},argv:process.argv.slice(2)})
    w.once('message',resolve).once('error',reject)
    w.once('exit',code=>{if(code)reject(Error('exit '+code))})
  }))).then(parts=>finish(parts.flat().sort((a,b)=>a.seed-b.seed)))
    .catch(err=>{console.error(err);process.exitCode=1})
}
module.exports={parallel}
