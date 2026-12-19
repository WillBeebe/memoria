'use strict'
const {world}=require('./world.cjs')
const {simulate}=require('./simulate.cjs')
const {switches}=require('./measures.cjs')
const {Worker,isMainThread,workerData,parentPort}=require('node:worker_threads')
const {availableParallelism}=require('node:os')
const grid=(process.argv.includes('--tempered')||workerData?.tempered)?
  [925,965,985].flatMap(keep=>[200,350].map(scale=>({keep,scale,reset:5}))):
  (process.argv.includes('--reset')||workerData?.reset)?
  [3,4,5].flatMap(reset=>[925,965].flatMap(keep=>[500,1000].map(scale=>({keep,scale,reset})))):
  [850,925,965,985].flatMap(keep=>[500,1000,1500].map(scale=>({keep,scale})))
function run(seed){
  const env=world(seed,'simultaneous')
  return grid.map(options=>{
    const {log,weights}=simulate(env,'local',options)
    const pair=switches(weights,env)
    let hits=0,probes=0
    for(let i=512;i<log.length;i++){
      hits+=log[i]>>2&1
      probes+=log[i]>>3
    }
    return [hits,probes,...['joint','strong','all'].map(k=>pair[0][k]+pair[1][k]),
      Math.round(pair.reduce((s,r)=>s+r.up-r.down,0)*2048000)]
  })
}
async function main(){
  const jobs=Math.min(4,availableParallelism())
  const parts=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(__filename,{workerData:{id,jobs,tempered:process.argv.includes('--tempered'),reset:process.argv.includes('--reset')}})
    w.once('error',reject)
    w.once('message',resolve)
    w.once('exit',code=>{if(code)reject(Error('worker exit '+code))})
  })))
  const totals=grid.map((options,i)=>{
    const [hits,probes,joint,strong,all,gap]=parts.flat().reduce((s,r)=>s.map((v,k)=>v+r[i][k]),Array(6).fill(0))
    return {...options,hits,probes,joint,strong,all,gap:gap/(128*2048000)}
  })
  console.log(JSON.stringify(totals,null,2))
}
if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
else{
  const rows=[]
  for(let i=workerData.id;i<64;i+=workerData.jobs)rows.push(run(110000+i))
  parentPort.postMessage(rows)
}
