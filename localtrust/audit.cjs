// Independent reconstruction from seeds and the prior training counts.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {calendar,audit}=require('../adaptive/audit.cjs')
function design(seed,panel){
  const {env,bounds}=calendar(seed,'RUR')
  const bytes=createHash('shake256',{outputLength:512}).update('memoria-domains-v1/'+seed).digest()
  let k=0
  function next(n){
    let v
    do{v=bytes[k++]*256+bytes[k++]}while(v>=Math.floor(65536/n)*n)
    return v%n
  }
  const order=['RUR','URU','RRR','UUU'],regimes=[]
  while(order.length)regimes.push(...order.splice(next(order.length),1))
  const common=next(2)?'URU':'RUR'
  if(panel==='shared')regimes.fill(common)
  if(panel!=='sparse'){
    env.events=[]
    for(let i=0;i<3;i++){
      const halves=[bounds[i],(bounds[i+1]+bounds[i])>>1,bounds[i+1]]
      const order=[next(2),next(2),next(2),next(2)]
      for(let j=0;j<2;j++){
        const group=order.map((x,d)=>2*d+Number(j!==x))
        for(const t of [halves[j]+128+next(128),halves[j+1]-256-next(128)])
          env.events.push({t,pair:group})
      }
    }
  }
  const active=Array(8).fill(false)
  for(const e of env.events){
    const phase=Number(e.t>=bounds[1])+Number(e.t>=bounds[2])
    e.slots={}
    for(const topic of e.pair){
      active[topic]=!active[topic]
      const random=next(4)
      const outsider=env.roles.findIndex((x,i)=>x===3&&(i>>2)===topic)%4
      const r=regimes[Math.floor(topic/2)][phase]
      e.slots[topic]=active[topic]?(r==='U'?random:outsider):-1
    }
    e.state=active.slice()
  }
  return {bounds,regimes,env}
}
function inspect(env,method,data,ref){
  const defaults={keep:850,period:8,floor:500000}
  const opts=method==='originalDecay'?{...defaults}:{...defaults,keep:925,scale:200,reset:5}
  if(['adaptive','fixedHalf','alarm'].includes(method)){
    const weights=method==='alarm'?null:new Uint16Array(10064)
    if(weights)for(let t=0;t<10064;t++){
      weights[t]=data.weights[8*t]
      for(let d=1;d<8;d++)assert.equal(data.weights[8*t+d],weights[t])
    }
    return audit(env,method,defaults,{log:data.log,weights},ref)
  }
  opts.topics=Array.from({length:8},(_,i)=>method==='pooled'?0:method==='crossed'?((i+1)>>1)%4:i>>1)
  return audit(env,method,opts,data,ref)
}
module.exports={design,inspect}
