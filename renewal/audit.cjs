// Reconstruct the experiment from the seed and the selected observations.
// This process imports neither the simulator nor the Fari policies.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {readFileSync,writeFileSync}=require('node:fs')
const {availableParallelism}=require('node:os')
const {Worker,isMainThread,workerData,parentPort}=require('node:worker_threads')
const methods=['none','stop96','risk','periodic','alarm','hybrid','shifted']
const worlds=['stable','abrupt','gradual','silent']
const size=10064*8,root='build/renewal/'
const pop=Array.from({length:256},(_,i)=>i.toString(2).replaceAll('0','').length)
const {cells}=require('../budget/results/model.json')
const total=col=>cells.reduce((n,row)=>n+row[0][col],0)
const prior=total(1)/total(0)
const risk=cells.map(([[n,h]])=>Math.floor(1e6*(1-(h+64*prior)/(n+64))+0.5))

function scenario(i){
  const raw=createHash('shake256',{outputLength:4096+128*10064}).update('memoria-renew-v1/'+i).digest()
  let pos=0
  function draw(n){
    let r
    do{r=raw.readUInt32BE(pos);pos+=4}while(r>=Math.floor(4294967296/n)*n)
    assert(pos<=4096)
    return r%n
  }
  const roles=[]
  for(let d=0;d<8;d++){
    const slots=[0,1,2,3]
    for(let j=4;j>0;j--)roles.push(...slots.splice(draw(j),1))
  }
  const first=draw(24)+80,slack=10064-first-4096,offsets=[]
  for(let j=0;j<15;j++)offsets.push(draw(slack+1))
  offsets.sort((a,b)=>a-b)
  const events=[],state=Array(8).fill(false)
  for(let j=0;j<16;j++){
    const t=first+256*j+(j?offsets[j-1]:0)
    const a=draw(8),b=(a+draw(7)+1)%8
    state[a]=!state[a]
    state[b]=!state[b]
    events.push({t,pair:[a,b],state:state.slice()})
  }
  assert(events.at(-1).t<=10064-256)
  return {raw,roles,events,shift:draw(9903)+1}
}

function replay(env,world,m,log,calendar,extra=null){
  const {raw,roles,events,shift}=env
  const bits=new Uint8Array(32),stamp=new Int32Array(32)
  const last=new Int32Array(8).fill(-1),best=new Int32Array(8),other=new Int32Array(8)
  const bad=new Int32Array(8),ready=new Int32Array(8),pending=new Int32Array(8)
  const starts=new Uint8Array(size),queue=[],changed=new Array(8).fill(false)
  const onset=new Int32Array(8),recipient=new Int8Array(8).fill(-1)
  const enabled=m==='alarm'||m==='hybrid'||extra!==null
  const perTopic=Array(8).fill(0)
  let hits=0,probes=0,event=0,bursts=0
  for(let t=0;t<10064;t++){
    const base=t*8
    if(event<events.length&&events[event].t===t){
      for(const d of events[event].pair){
        changed[d]=!changed[d]
        onset[d]=t
        if(world==='adaptive')recipient[d]=events[event].slots[d]
      }
      event++
    }
    let target=-1,oldest=0,rank=-1
    const ranked=m!=='none'&&(m==='risk'||t<160)
    if(t>=64)for(let d=0;d<8;d++){
      const start=d*4
      let a=start
      for(let s=start+1;s<start+4;s++)if(pop[bits[s]]>pop[bits[a]])a=s
      let b=start+(a===start?1:0)
      for(let s=start;s<start+4;s++)if(s!==a&&stamp[s]<stamp[b])b=s
      best[d]=a-start
      other[d]=b-start
      if(last[d]<last[oldest])oldest=d
      if(ranked){
        const w=pop[bits[a]],g=w-pop[bits[b]],trend=Math.sign(2*pop[bits[a]&15]-w)
        const cell=18*((w>=5)+(w>=6)+(w>=7))+6*((g>=2)+(g>=4))+3*(t-stamp[b]>=24)+trend+1
        const value=t%4?risk[cell]:0
        if(value>rank||value===rank&&last[d]<last[target]){
          target=d
          rank=value
        }
      }
    }
    if(t>=160){
      if(enabled&&queue.length)target=queue[0]
      else if((m==='periodic'||m==='hybrid')&&(t-160)%64===0)target=oldest
      if(extra){
        const slot=extra.pick(t,bits,stamp,ready,best,queue.length>0)
        if(slot>=0){
          assert.equal(target,-1)
          target=Math.floor(slot/4)
          other[target]=slot%4
        }
      }
      if(m==='shifted')target=calendar[(t-160+9904-shift)%9904]
      if(m==='alarm')calendar[t-160]=target
    }
    if(target>=0){
      last[target]=t
      probes++
      perTopic[target]++
    }
    for(let d=0;d<8;d++){
      const expected=t<64?t%4:d===target?other[d]+8:best[d]
      if((log[base+d]&251)!==expected)throw Error('policy divergence '+[world,m,t,d])
    }
    for(let d=0;d<8;d++){
      const byte=log[base+d],s=byte&3,role=roles[4*d+s]
      const lo=[78,55,58,38][role]
      const hi=world==='adaptive'?(recipient[d]===s?94:lo):role===3?94:role===0&&world!=='silent'?40:lo
      let strength=changed[d]?16:0
      if(world==='stable')strength=0
      if(world==='gradual'&&onset[d]&&t-onset[d]<16)
        strength=changed[d]?t-onset[d]+1:15-t+onset[d]
      const correct=Number(raw.readUInt32BE(4096+4*(4*(base+d)+s))*1600<(lo*(16-strength)+hi*strength)*2**32)
      if((byte>>2&1)!==correct)throw Error('grade divergence '+[world,m,t,d])
      const slot=d*4+s
      stamp[slot]=t
      bits[slot]=bits[slot]*2+correct
      if(extra)extra.grade(slot,correct,bits)
      if(t>=64)hits+=correct
      if(t<160||!enabled)continue
      if(pending[d]){
        if(target===d&&--pending[d]===0){
          assert.equal(queue.shift(),d)
          ready[d]=t+65
        }
      }else if(t>=ready[d]&&d!==target){
        bad[d]=Math.max(0,bad[d]+3-5*correct)
        if(bad[d]>=18){
          bad[d]=0
          pending[d]=12
          queue.push(d)
          if(t+1<10064){
            starts[base+8+d]=1
            bursts++
          }
        }
      }
    }
  }
  if(m==='none')assert.equal(probes,0)
  if(m==='stop96')assert.equal(probes,96)
  if(m==='risk')assert.equal(probes,10000)
  if(m==='periodic')assert.equal(probes,251)
  assert(probes<=10000)
  return {hits,probes,perTopic,bursts,windows:windows(env,log,starts)}
}

// Only the scorer sees this event alignment. A start is the first round
// eligible for a burst, even if another topic is currently being served.
function windows({events,roles},log,starts){
  return events.slice(1).map(({t,pair,state})=>{
    let unaffected=0
    const topics=[]
    for(let d=0;d<8;d++){
      if(!pair.includes(d)){
        for(let r=0;r<64;r++)if(starts[(t+r)*8+d]){unaffected++;break}
        continue
      }
      let before=0,lag=-1,history=0,adopted=0,hits=0
      const probes=Array(10).fill(0)
      for(let r=-64;r<256;r++){
        const idx=8*(t+r)+d
        probes[Math.floor((r+64)/32)]+=log[idx]>>3
        if(r<0)before+=starts[idx]
        else{
          if(r<64&&starts[idx]&&lag===-1)lag=r
          if(r<128){
            hits+=log[idx]>>2&1
            const slot=log[idx]&3
            history=(2*history+Number(roles[d*4+slot]===(state[d]?3:0)))%256
            if(r>=7&&pop[history]>=5)adopted=1
          }
        }
      }
      assert(before<=1)
      topics.push([Number(state[d]),before,lag,hits,adopted,...probes])
    }
    return [unaffected,...topics]
  })
}

function network(i){
  const env=scenario(i),data=readFileSync(root+i+'.bin')
  assert.equal(data.length,size*28)
  const outcomes=[],stable=[]
  for(const w of worlds){
    const calendar=new Int8Array(9904),records={}
    for(const m of methods){
      const j=outcomes.length
      const log=data.subarray(j*size,(j+1)*size)
      if(w==='stable')stable.push(log)
      else{
        const until=env.events[0].t*8
        assert(log.subarray(0,until).equals(stable[j%7].subarray(0,until)))
        for(let d=0;d<8;d++)assert.equal(log[until+d]&11,stable[j%7][until+d]&11)
      }
      if(m==='stop96')records.initial=log.subarray(0,1280)
      else if(m!=='none')assert(log.subarray(0,1280).equals(records.initial))
      const row=replay(env,w,m,log,calendar)
      outcomes.push(row)
      if(m==='alarm')records.probes=row.perTopic
      if(m==='shifted')assert.deepEqual(row.perTopic,records.probes)
    }
  }
  return outcomes
}
async function main(){
  const jobs=Math.min(4,availableParallelism())
  const parts=await Promise.all(Array.from({length:jobs},(_,id)=>new Promise((resolve,reject)=>{
    const w=new Worker(__filename,{workerData:[Math.floor(id*256/jobs),Math.floor((id+1)*256/jobs)]})
    w.once('message',resolve)
    w.once('error',reject)
    w.once('exit',code=>{if(code)reject(Error('audit worker exit '+code))})
  })))
  const networks=parts.flat(),hash=createHash('sha256')
  assert.equal(networks.length,256)
  for(let i=0;i<256;i++)hash.update(readFileSync(root+i+'.bin'))
  const trace=hash.digest('hex')
  assert.equal(trace,readFileSync(root+'trace.txt','utf8').trim())
  writeFileSync(root+'audit.json',JSON.stringify({trace,methods,worlds,networks}))
  console.log('Verified 7,168 histories, every selected source and grade including 573,440,000 scored choices.')
  console.log('Verified every probe schedule, alarm, cooldown, per-round quota and matched per-topic budget.',trace)
}
if(require.main===module){
  if(isMainThread)main().catch(e=>{console.error(e);process.exitCode=1})
  else {
    const [start,end]=workerData,rows=[]
    for(let i=start;i<end;i++)rows.push(network(i))
    parentPort.postMessage(rows)
  }
}
module.exports={scenario,replay}
