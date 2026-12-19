'use strict'
const {createHash}=require('node:crypto')
const {reader}=require('./bank.cjs')
const worlds=['stable','silent','abrupt','gradual']
const {methods}=require('./bank.cjs')
const arms=[[0,'none'],...methods.slice(1,8).map(m=>[1,m]),...methods.slice(1,8).map(m=>[2,m])]
const topics=Array.from({length:8},(_,i)=>i)
function environment(split,network,rounds=96){
  if(!Number.isSafeInteger(rounds)||rounds<96)throw RangeError('need at least 96 rounds')
  const ticks=64+rounds
  const entropy=createHash('shake256',{outputLength:4096+ticks*8*4*4})
    .update('memoria-budget-'+split+'-v1/'+network).digest()
  let pos=0
  function uniform(n){
    while(pos<4096){
      const x=entropy[pos++]
      if(x<256-256%n)return x%n
    }
    throw Error('exhausted random stream')
  }
  function shuffle(a){
    const out=[]
    while(a.length)out.push(a.splice(uniform(a.length),1)[0])
    return out
  }
  const onset=64+16+uniform(24),affected=shuffle(topics.slice()).slice(0,2)
  const roles=topics.map(()=>shuffle([0,1,2,3]))
  // Never consume outcome bytes to extend the independent random schedule.
  const schedule=Array.from({length:96},()=>{
    const i=uniform(8)
    return [i,(i+1+uniform(7))%8]
  })
  if(rounds>96){
    const extra=createHash('shake256',{outputLength:4*rounds})
      .update('memoria-budget-schedule-'+split+'-v1/'+network).digest()
    for(const byte of extra){
      if(byte>=224)continue
      const i=byte%8
      schedule.push([i,(i+1+Math.floor(byte/8)%7)%8])
      if(schedule.length===rounds)break
    }
    if(schedule.length!==rounds)throw Error('exhausted schedule')
  }
  function grade(world,t,d,s){
    const role=roles[d][s]
    let rate=[78,55,58,38][role]*16
    if(t>=onset&&affected.includes(d)&&world!=='stable'){
      const steps=world==='gradual'?Math.min(16,t-onset+1):16
      if(role===3)rate+=56*steps
      if(role===0&&world!=='silent')rate-=38*steps
    }
    return Number(entropy.readUInt32BE(4096+((t*8+d)*4+s)*4)*1600<rate*2**32)
  }
  return {schedule,grade,ticks}
}
// One byte per observed consultation, low bits first: slot (2), hit, probe.
// During training, compute returns solely from these selected observations.
function simulate(env,world,method,count,bank,votes,training){
  const agent=reader({method,count,bank,votes})
  const log=Buffer.alloc(env.ticks*8),cells=[]
  for(let t=0;t<env.ticks;t++){
    const ticket=agent.open(method==='random'&&t>=64?env.schedule[t-64].slice(0,count):undefined)
    const hits=ticket.sources.map((s,i)=>env.grade(world,t,i,s))
    agent.resolve(ticket,hits)
    for(let i=0;i<8;i++)log[t*8+i]=ticket.sources[i]+4*hits[i]+8*ticket.probes[i]
    if(training)cells.push(ticket.cells)
  }
  if(training)for(let t=64;t<=152;t++)for(let i=0;i<8;i++){
    const offset=t*8+i,b=log[offset],row=training[cells[t][i]][b>>3]
    row[0]++
    row[1]+=b>>2&1
    for(let k=0;k<8;k++)row[2]+=log[offset+k*8]>>2&1
  }
  return log
}
module.exports={worlds,arms,environment,simulate}
