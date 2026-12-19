'use strict'
const {createHash}=require('node:crypto')
const fs=require('node:fs')
const {availableParallelism}=require('node:os')
const {Worker,workerData,isMainThread}=require('node:worker_threads')
const {environment}=require('../renewal/run.cjs')
const {reader,learn}=require('../budget/bank.cjs')
const {compileBank}=require('./reader.cjs')
const bank=learn(require('../budget/results/model.json'))
const raw=fs.readFileSync('intrinsic/results/model.json')
if(createHash('sha256').update(raw).digest('hex')!=='598375b6b33976dac3e6ef3785452bda166b48b76707a908009a051ee27a0f42')
  throw Error('unrecognized training result')
const interest=compileBank(JSON.parse(raw))
const longRaw=fs.readFileSync('intrinsic/results/longer.json')
if(createHash('sha256').update(longRaw).digest('hex')!=='51231de390a4933c43222c5c3404da588e4f4eed84b92210650ca16afbf99b09')
  throw Error('unrecognized follow-up bank')
const lifetime=compileBank(JSON.parse(longRaw))
const follow=process.argv.includes('--longer')||Boolean(workerData?.longer)
const dir=follow?'build/intrinsic-long/':'build/intrinsic/'
function network(i,longer=false){
  if(!Number.isInteger(i)||i<0||i>=256)throw Error('invalid held-out network')
  const env=environment((longer?30000:20000)+i),logs=[]
  for(const w of ['stable','abrupt','gradual','silent']){
    for(const method of ['alarm','hybrid','oldestTrial',longer?'learned':'noAgeTrial',longer?'lifelong':'learned']){
      const agent=reader({method,count:1,bank,interest:method==='lifelong'?lifetime:interest}),log=Buffer.alloc(10064*8)
      for(let t=0;t<10064;t++){
        const b=agent.open()
        const hits=b.sources.map((s,d)=>env.grade(w,t*8+d,s))
        agent.resolve(b,hits)
        for(let d=0;d<8;d++)log[t*8+d]=b.sources[d]+hits[d]*4+b.probes[d]*8
      }
      logs.push(log)
    }
  }
  return Buffer.concat(logs)
}
async function main(){
  fs.mkdirSync(dir,{recursive:true})
  const jobs=Math.min(4,availableParallelism())
  await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((ok,fail)=>{
    const worker=new Worker(__filename,{workerData:{id,jobs,longer:follow}})
    worker.on('error',fail)
    worker.once('exit',code=>code?fail(Error('worker exit '+code)):ok())
  })))
  const hash=createHash('sha256')
  for(let i=0;i<256;i++)hash.update(fs.readFileSync(dir+i+'.bin'))
  fs.writeFileSync(dir+'trace.txt',hash.digest('hex')+'\n')
  console.log('Simulated 256 held-out networks',follow?'30000–30255':'20000–20255','with 5 policies and 4 matched worlds')
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else for(let i=workerData.id;i<256;i+=workerData.jobs)fs.writeFileSync(dir+i+'.bin',network(i,follow))
}
module.exports={network}
