// Independent of the Fari runtime, training code and production scheduler.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {readFileSync,writeFileSync}=require('node:fs')
const {availableParallelism}=require('node:os')
const {Worker,isMainThread,workerData,parentPort}=require('node:worker_threads')
const {scenario,replay}=require('../renewal/audit.cjs')
const follow=process.argv.includes('--longer')||Boolean(workerData?.longer)
const dir=follow?'build/intrinsic-long/':'build/intrinsic/',size=8*10064
const names=longer=>['alarm','hybrid','oldestTrial',longer?'learned':'noAgeTrial',longer?'lifelong':'learned']
const methods=names(follow)
const worlds=['stable','abrupt','gradual','silent']
const pop=Array.from({length:256},(_,n)=>n.toString(2).replaceAll('0','').length)
const {cells}=require('./results/model.json')
function score([n,sum,sq]){
  if(n<64)return 0
  return Math.floor(0.5+1e6*(sum-Math.sqrt((sq-sum*sum/n)*n/(n-1)))/(n+128))
}
const ranked=cells.map(score)
const earned=require('./results/longer.json').cells.map(score)
const pooled=Array.from({length:18},(_,i)=>{
  const four=cells.slice(4*i,4*i+4)
  return score([0,1,2].map(k=>four.reduce((n,r)=>n+r[k],0)))
})

function verification(method){
  const hits=new Int32Array(32),seen=new Int32Array(32)
  const peak=new Uint8Array(32),old=method==='oldestTrial'
  let chosen=-1,limit=0,tries=0,visits=0
  function pick(t,bits,stamp,ready,leader,interrupted){
    if(interrupted)chosen=-1
    if(chosen<0&&!interrupted&&(t-160)%(old?64:8)===0){
      let best=0,oldest=0
      for(let id=0;id<32;id++){
        const d=id>>2,age=t-stamp[id]
        if(ready[d]>t||age<32||leader[d]===id%4)continue
        const w=pop[bits[4*d+leader[d]]],v=pop[bits[id]]
        const group=6*((w>=5)+(w>=7))+2*((v>=3)+(v>=5))+peak[id]
        const k=4*group+(age>=128)+(age>=256)+(age>=512)
        let value=old?1:method==='learned'?ranked[k]:pooled[group]
        if(method==='lifelong'){
          const a=4*d+leader[d],top=(hits[a]+2)/(seen[a]+4),rival=(hits[id]+2)/(seen[id]+4)
          const x=(top>=0.62)+(top>=0.71)+(top>=0.82)
          const y=(rival>=0.46)+(rival>=0.65)+(rival>=0.75)
          value=earned[x*48+y*12+6*(seen[id]>=64)+3*(w>=6)+(age>=128)+(age>=512)]
        }
        if(value<=0||value<best||value===best&&age<=oldest)continue
        best=value
        oldest=age
        chosen=id
      }
      if(chosen>=0){
        limit=8
        tries++
      }
    }
    if(chosen>=0)visits++
    return chosen
  }
  function grade(id,hit,bits){
    seen[id]++
    hits[id]+=hit
    if(pop[bits[id]]>=7)peak[id]=1
    if(chosen!==id)return
    let promoted=true
    for(let j=id-id%4;j<id-id%4+4;j++){
      if(pop[bits[j]]>pop[bits[id]]||j<id&&pop[bits[j]]===pop[bits[id]])promoted=false
    }
    if(--limit===0||!hit||promoted)chosen=-1
  }
  return {pick,grade,counts:()=>({tries,visits})}
}

// Define the cohort once from the alarm-only reader, never from a treatment.
function promotions(env,ref,log){
  const rows=[]
  for(const {t,pair,state} of env.events.slice(1))for(const d of pair){
    if(!state[d])continue
    const improved=s=>env.roles[d*4+(s&3)]===3
    let discarded=1,first=-1,window=0,adopted=0,late=0
    for(let k=-32;k<0;k++)if(improved(ref[(t+k)*8+d]))discarded=0
    for(let k=0;k<256;k++){
      const visit=Number(improved(log[(t+k)*8+d]))
      if(k>=128)late+=visit
      else{
        if(first<0&&visit)first=k
        window=(window*2+visit)%256
        if(k>=7&&pop[window]>=5)adopted=1
      }
    }
    rows.push([discarded,first,adopted,late])
  }
  return rows
}
function network(i,data,longer=follow){
  assert.equal(data.length,20*size)
  const env=scenario((longer?30000:20000)+i),out=[]
  for(const w of worlds){
    const ref=data.subarray(out.length*size,(out.length+1)*size)
    for(const method of names(longer)){
      const j=out.length,log=data.subarray(j*size,(j+1)*size)
      assert(log.subarray(0,1280).equals(ref.subarray(0,1280)))
      const extra=method==='alarm'||method==='hybrid'?null:verification(method)
      const {hits,probes}=replay(env,w,method,log,new Int8Array(9904),extra)
      const counts=extra?extra.counts():{tries:0,visits:0}
      assert(counts.tries<=counts.visits&&counts.visits<=8*counts.tries&&counts.visits<=probes)
      out.push({hits,probes,...counts,promotions:w==='silent'?promotions(env,ref,log):[]})
    }
  }
  return out
}
async function main(){
  const jobs=Math.min(availableParallelism(),4)
  const results=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((ok,fail)=>{
    const workerData={longer:follow,span:[Math.floor(256*id/jobs),Math.floor(256*(id+1)/jobs)]}
    const w=new Worker(__filename,{workerData})
    w.once('error',fail)
    w.once('message',ok)
    w.once('exit',code=>{if(code)fail(Error('worker exit '+code))})
  })))
  const networks=results.flat()
  assert.equal(networks.length,256)
  const hash=createHash('sha256')
  for(let i=0;i<256;i++)hash.update(readFileSync(dir+i+'.bin'))
  const trace=hash.digest('hex')
  assert.equal(trace,readFileSync(dir+'trace.txt','utf8').trim())
  writeFileSync(dir+'audit.json',JSON.stringify({trace,methods,worlds,networks}))
  console.log('Verified all 5,120 held-out histories, each action and selected grade across 409,600,000 scored choices.')
  console.log('Verified one-probe cap, alarm priority, trial choices, promotion, early prefixes and trace',trace)
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else{
    const [a,b]=workerData.span,out=[]
    for(let i=a;i<b;i++)out.push(network(i,readFileSync(dir+i+'.bin')))
    parentPort.postMessage(out)
  }
}
module.exports={network,promotions,verification}
