// Standalone selective-feedback replay. No training, simulator or Fari imports.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {readFileSync,writeFileSync}=require('node:fs')
const {availableParallelism}=require('node:os')
const {Worker,isMainThread,workerData,parentPort}=require('node:worker_threads')
const methods=['none','cycle','risk','rise','riskFlat','optional','sparse','stop96']
const worlds=['stable','silent','abrupt','gradual']
const steps=[96,250,500,1000,2000,5000,10000]
const warm=64,horizon=10000,size=(warm+horizon)*8
const pop=Array.from({length:256},(_,i)=>i.toString(2).replaceAll('0','').length)
const root='build/horizon/'
const file=i=>root+'network-'+i+'.bin'

function estimates(){
  const raw=readFileSync('budget/results/model.json')
  assert.equal(createHash('sha256').update(raw).digest('hex'),require('./results/score.json').digests['model.json'])
  const {cells}=JSON.parse(raw)
  function pooled(rows,action,col){
    return rows.reduce((sum,row)=>sum+row[action][col],0)
  }
  function mean(rows,action,col){
    const prior=pooled(cells,action,col)/pooled(cells,action,0)
    return (pooled(rows,action,col)+64*prior)/(pooled(rows,action,0)+64)
  }
  return cells.map((row,i)=>{
    const start=i-i%3
    return [1-mean([row],0,1),1-mean(cells.slice(start,start+3),0,1),
      mean([row],1,2)-mean([row],0,2)]
  })
}
const scores=estimates()

function scenario(i){
  const raw=createHash('shake256',{outputLength:4096+16*size})
    .update('memoria-budget-follow-v1/'+i).digest()
  let pos=0
  function draw(n){
    while(raw[pos]>=Math.floor(256/n)*n)pos++
    assert(pos<4096)
    return raw[pos++]%n
  }
  function permutation(n){
    const left=Array.from({length:n},(_,j)=>j)
    return Array.from({length:n},(_,j)=>left.splice(draw(n-j),1)[0])
  }
  const onset=80+draw(24),pair=permutation(8).slice(0,2)
  const marked=Array.from({length:8},(_,j)=>pair.includes(j))
  const roles=marked.flatMap(()=>permutation(4))
  return {raw,onset,marked,roles}
}

function replay(env,world,method,log,stable,daily){
  const {raw,onset,marked,roles}=env
  const bits=new Uint8Array(32),stamp=new Int32Array(32),last=new Int32Array(8).fill(-1)
  const best=new Int32Array(8),other=new Int32Array(8),prior=new Float64Array(32)
  const recent=new Uint8Array(8),adopted=new Uint8Array(8)
  const rows=[]
  let contact=false,hits=0,focus=0,probes=0,adoptions=0,lateVisits=0
  for(let t=0;t<warm+horizon;t++){
    const k=t-warm,base=t*8
    let probe=-1,top=-Infinity
    const reserve=k%4===0
    const active=k>=0&&method!=='none'&&!(method==='stop96'&&k>=96)&&
      (method!=='sparse'||reserve)
    if(k>=0)for(let d=0;d<8;d++){
      const start=4*d
      let a=start
      for(let j=start+1;j<start+4;j++)if(pop[bits[j]]>pop[bits[a]])a=j
      let b=a===start?start+1:start
      for(let j=start;j<start+4;j++)if(j!==a&&stamp[j]<stamp[b])b=j
      best[d]=a-start
      other[d]=b-start
      if(!active)continue
      const w=pop[bits[a]],g=w-pop[bits[b]],delta=2*pop[bits[a]&15]-w
      const cell=18*((w>=5)+(w>=6)+(w>=7))+6*((g>=2)+(g>=4))+
                 3*(t-stamp[b]>=24)+1+Math.sign(delta)
      const row=scores[cell],index=8*(k%4)+d
      let value=row[0]
      if(method==='rise'){
        value-=prior[index]
        prior[index]=row[0]
      }
      if(method==='riskFlat')value=row[1]
      if(method==='optional')value=row[2]
      const score=reserve||method==='cycle'?0:Math.floor(value*1e6+0.5)
      if(score>top||(score===top&&last[d]<last[probe])){
        probe=d
        top=score
      }
    }
    if(method==='optional'&&!reserve&&top<=0)probe=-1
    if(probe>=0){
      last[probe]=t
      probes++
    }
    // Verify all eight actions against pre-round state before reading rewards.
    for(let d=0;d<8;d++){
      const src=k<0?t%4:d===probe?other[d]:best[d]
      const action=src+(d===probe?8:0)
      if((log[base+d]&251)!==action)throw Error('action mismatch '+[world,method,t,d])
      if(stable&&!contact&&(stable[base+d]&251)!==action)throw Error('silent branch leaked')
    }
    let correct=0
    for(let d=0;d<8;d++){
      const byte=log[base+d],slot=4*d+(byte&3),role=roles[slot]
      const changed=marked[d]&&t>=onset
      const rate=role===0?78:role===1?55:role===2?58:38
      const target=role===3?94:role===0&&world!=='silent'?40:rate
      const span=changed&&world!=='stable'?(world==='gradual'?Math.min(16,t-onset+1):16):0
      const threshold=(rate*(16-span)+target*span)*2**32
      const hit=Number(1600*raw.readUInt32BE(4096+4*(32*t+slot))<threshold)
      if(((byte>>2)&1)!==hit)throw Error('incorrect selected grade')
      bits[slot]=bits[slot]*2+hit
      stamp[slot]=t
      if(k<0)continue
      correct+=hit
      if(!marked[d])continue
      focus+=hit
      if(!changed)continue
      if(role===3){
        contact=true
        if(k>=9000)lateVisits++
      }
      recent[d]=recent[d]*2+Number(role===3)
      if(!adopted[d]&&t>=onset+7&&pop[recent[d]]>=5){
        adopted[d]=1
        adoptions++
      }
    }
    if(k>=0){
      hits+=correct
      daily[k]+=correct
      if(k+1===steps[rows.length])rows.push([hits,focus,probes,adoptions])
    }
  }
  return {rows,lateVisits}
}

function chunk(start,end){
  const daily=Array.from({length:32},()=>new Uint32Array(horizon))
  const networks=[]
  for(let i=start;i<end;i++){
    const env=scenario(i),data=readFileSync(file(i)),results=[]
    assert.equal(data.length,32*size)
    for(const world of worlds)for(const method of methods){
      const j=results.length,log=data.subarray(size*j,size*(j+1))
      const ref=world==='silent'?data.subarray((j-8)*size,(j-7)*size):null
      if(method==='stop96')assert(log.subarray(0,1280).equals(data.subarray((j-5)*size,(j-5)*size+1280)))
      results.push(replay(env,world,method,log,ref,daily[j]))
    }
    networks.push(results)
  }
  return {networks,daily}
}
async function run(){
  const jobs=Math.min(4,availableParallelism()),digest=createHash('sha256'),prefix=createHash('sha256')
  const chunks=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const workerData=[Math.floor(id*256/jobs),Math.floor((id+1)*256/jobs)]
    const w=new Worker(__filename,{workerData})
    w.once('message',resolve)
    w.once('error',reject)
    w.once('exit',code=>{if(code)reject(Error('audit worker exit '+code))})
  })))
  const networks=chunks.flatMap(c=>c.networks)
  const daily=chunks[0].daily.map((series,j)=>Array.from(series,(_,t)=>chunks.reduce((n,c)=>n+c.daily[j][t],0)))
  for(let i=0;i<256;i++){
    const data=readFileSync(file(i))
    digest.update(data)
    for(let j=0;j<32;j++)if(j%8!==7)prefix.update(data.subarray(j*size,j*size+1280))
  }
  const trace=digest.digest('hex')
  assert.equal(trace,readFileSync(root+'trace.txt','utf8').trim())
  assert.equal(prefix.digest('hex'),require('./results/follow.json').digest)
  writeFileSync(root+'audit.json',JSON.stringify({trace,worlds,methods,steps,networks,daily}))
  console.log('Verified 8,192 histories and 655,360,000 scored choices',trace)
}
if(isMainThread)run().catch(e=>{console.error(e);process.exitCode=1})
else parentPort.postMessage(chunk(...workerData))
