// The environment supplies only one grade for each sealed action.
'use strict'
const {createHash}=require('node:crypto')
const fs=require('node:fs')
const {availableParallelism}=require('node:os')
const {Worker,workerData,isMainThread}=require('node:worker_threads')
const {reader,learn}=require('../budget/bank.cjs')
const bank=learn(require('../budget/results/model.json'))
if(bank.id!=='df9464c38d6f9749f313c1635d9d7c363bf30f6e56c4cbd9789b76adfced45ed')throw Error('wrong bank')
const worlds=['stable','abrupt','gradual','silent']
const policies=['none','stop96','risk','periodic','alarm','hybrid','shifted']
const size=10064*8,root='build/renewal/'
function environment(i){
  const raw=createHash('shake256',{outputLength:4096+16*size}).update('memoria-renew-v1/'+i).digest()
  let p=0
  function draw(n){
    while(p<4096){
      const x=raw.readUInt32BE(p)
      p+=4
      if(x<2**32-2**32%n)return x%n
    }
    throw Error('exhausted schedule randomness')
  }
  const roles=[]
  for(let d=0;d<8;d++){
    const ids=[0,1,2,3]
    while(ids.length)roles.push(ids.splice(draw(ids.length),1)[0])
  }
  const first=16+draw(24)
  const offsets=Array.from({length:15},()=>draw(10000-first-16*256+1)).sort((a,b)=>a-b)
  const levels=new Uint8Array(size),targets=new Uint8Array(size)
  for(const [j,x] of [0,...offsets].entries()){
    const t=64+first+256*j+x,a=draw(8),b=(a+1+draw(7))%8
    for(const d of [a,b]){
      const dir=targets[8*t+d]?-1:1
      for(let k=8*t+d;k<size;k+=8){
        targets[k]=dir>0?16:0
        levels[k]+=dir*Math.min(16,1+Math.floor(k/8)-t)
      }
    }
  }
  const shift=1+draw(9903)
  function grade(world,idx,source){
    const role=roles[(idx%8)*4+source]
    const amount=world==='stable'?0:world==='gradual'?levels[idx]:targets[idx]
    const change=role===3?56:role===0&&world!=='silent'?-38:0
    const rate=16*[78,55,58,38][role]+amount*change
    return Number(raw.readUInt32BE(4096+16*idx+4*source)*1600<rate*2**32)
  }
  return {grade,shift}
}
function simulate(env,world,method,calendar){
  const agent=reader({method,count:Number(method!=='none'),bank})
  const log=Buffer.alloc(size)
  for(let t=0;t<10064;t++){
    const fixed=method==='shifted'&&t>=160?calendar[t-160]:undefined
    const batch=agent.open(fixed)
    const hits=batch.sources.map((s,d)=>env.grade(world,8*t+d,s))
    agent.resolve(batch,hits)
    if(method==='alarm'&&t>=160)calendar[(t-160+env.shift)%9904]=batch.probes.indexOf(1)
    for(let d=0;d<8;d++)log[8*t+d]=batch.sources[d]+4*hits[d]+8*batch.probes[d]
  }
  return log
}
function network(i){
  const env=environment(i),logs=[]
  for(const world of worlds){
    const calendar=new Int8Array(9904).fill(-1)
    for(const method of policies)logs.push(simulate(env,world,method,calendar))
  }
  return Buffer.concat(logs)
}
async function main(){
  fs.mkdirSync(root,{recursive:true})
  const jobs=Math.min(4,availableParallelism())
  await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(__filename,{workerData:{id,jobs}})
    w.once('error',reject)
    w.once('exit',code=>code?reject(Error('worker exit '+code)):resolve())
  })))
  const hash=createHash('sha256')
  for(let i=0;i<256;i++)hash.update(fs.readFileSync(root+i+'.bin'))
  fs.writeFileSync(root+'trace.txt',hash.digest('hex')+'\n')
  console.log('Generated 7,168 histories of 10,000 rounds')
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else for(let i=workerData.id;i<256;i+=workerData.jobs)fs.writeFileSync(root+i+'.bin',network(i))
}
module.exports={network,environment,simulate}
