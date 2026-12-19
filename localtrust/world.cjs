// Simulated world only. No regime, role or date enters the reader.
'use strict'
const {createHash}=require('node:crypto')
const {scenario}=require('../renewal/audit.cjs')
const {world:prior}=require('../adaptive/world.cjs')
const paths=['RUR','URU','RRR','UUU']
const panels=['simultaneous','sparse','shared']
function world(seed,panel){
  if(!panels.includes(panel))throw Error('unknown panel')
  const {bounds}=prior(seed,'RUR'),env=scenario(seed)
  const stream=createHash('shake256',{outputLength:512}).update('memoria-domains-v1/'+seed).digest()
  let pos=0
  function draw(n){
    let x
    do{x=stream.readUInt16BE(pos);pos+=2}while(x>=65536-65536%n)
    return x%n
  }
  const pool=paths.slice()
  const regimes=paths.map(()=>pool.splice(draw(pool.length),1)[0])
  const common=paths[draw(2)]
  if(panel==='shared')regimes.fill(common)
  if(panel!=='sparse'){
    env.events=[]
    for(let phase=0;phase<3;phase++){
      const a=bounds[phase],b=bounds[phase+1],middle=Math.floor((a+b)/2)
      const first=paths.map((_,i)=>i*2+draw(2))
      for(const cycle of [0,1]){
        const pair=first.map(d=>d^cycle)
        const rise=(cycle?middle:a)+128+draw(128)
        const fall=(cycle?b:middle)-256-draw(128)
        env.events.push({t:rise,pair},{t:fall,pair})
      }
    }
  }
  const state=Array(8).fill(false),active=new Int8Array(10064*8).fill(-1)
  for(const event of env.events){
    event.slots={}
    const phase=bounds.findLastIndex(t=>t<=event.t)
    for(const d of event.pair){
      state[d]=!state[d]
      const random=draw(4)
      const choice=regimes[d>>1][phase]==='R'?env.roles.slice(4*d,4*d+4).indexOf(3):random
      const s=state[d]?choice:-1
      event.slots[d]=s
      for(let i=8*event.t+d;i<active.length;i+=8)active[i]=s
    }
    event.state=state.slice()
  }
  function grade(_,i,s){
    const p=active[i]===s?94:[78,55,58,38][env.roles[4*(i%8)+s]]
    return Number(env.raw.readUInt32BE(4096+16*i+4*s)*100<p*4294967296)
  }
  return {grade,env,bounds,regimes}
}
module.exports={world,panels,paths}
