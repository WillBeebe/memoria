'use strict'
const {world}=require('./world.cjs')
const {simulate}=require('./simulate.cjs')
const {delays}=require('../targeting/audit.cjs')
const {Worker,isMainThread,workerData,parentPort}=require('node:worker_threads')
const {availableParallelism}=require('node:os')
const options=[['lifelong'],['targeted'],...[
  [8,0,950],[8,250000,950],[8,500000,950],[8,750000,950],
  [16,0,950],[16,250000,950],[16,500000,950],
  [8,250000,850],[8,500000,850],[8,750000,850],
  [8,250000,990],[8,500000,990]
].map(([period,floor,keep])=>['adaptive',{period,floor,keep}])]
function run(seed){
  const rows=options.map(()=>[0,0,0,0,0,0])
  for(const path of ['RUR','URU']){
    const env=world(seed,path),ref=simulate(env,'alarm').log
    for(const [i,args] of options.entries()){
      const {log,weights}=simulate(env,...args),r=rows[i]
      for(const [dropped,,when] of delays(env.env,ref,log))if(dropped){
        r[0]++
        r[1]+=Number(when<128)
      }
      for(let t=64;t<10064;t++){
        const k=path[env.bounds.findLastIndex(x=>x<=t)]==='R'?2:3
        for(let j=8*t;j<8*t+8;j++){
          r[k]+=log[j]>>2&1
          r[4]+=log[j]>>3
        }
        if(weights)r[5]+=k===2?weights[t]:2000-weights[t]
      }
    }
  }
  return rows
}
async function main(){
  const jobs=Math.min(4,availableParallelism())
  const results=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(__filename,{workerData:{id,jobs}})
    w.once('error',reject)
    w.once('message',resolve)
    w.once('exit',code=>{if(code)reject(Error('worker exit '+code))})
  })))
  const report=options.map(([method,config],i)=>{
    const [cases,adopted,R,U,probes,aligned]=results.flat().reduce((s,r)=>s.map((v,j)=>v+r[i][j]),Array(6).fill(0))
    return {method,config,cases,adopted,R,U,probes,aligned}
  })
  console.log(JSON.stringify(report,null,2))
}
if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
else{
  const results=[]
  for(let i=workerData.id;i<64;i+=workerData.jobs)results.push(run(90000+i))
  parentPort.postMessage(results)
}
