// This module belongs to the simulator. No part of it is imported by a reader.
'use strict'
const {createHash}=require('node:crypto')
const {scenario}=require('../renewal/audit.cjs')
const paths=['RUR','URU','R','U']
const size=10064*8
function world(seed,path){
  if(!paths.includes(path))throw Error('unknown schedule')
  const env=scenario(seed)
  const raw=createHash('shake256',{outputLength:256}).update('memoria-pattern-v1/'+seed).digest()
  let p=32
  function jitter(){
    let x
    do{x=raw.readUInt16BE(p);p+=2}while(x>=64800)
    return x%800
  }
  const bounds=path.length===1?[64,10064]:[64,2864+jitter(),6464+jitter(),10064]
  const active=new Int8Array(size).fill(-1)
  for(const [j,e] of env.events.entries()){
    const regime=path[bounds.findLastIndex(t=>t<=e.t)]
    e.slots={}
    for(const [k,d] of e.pair.entries()){
      const chosen=regime==='R'?env.roles.slice(4*d,4*d+4).indexOf(3):raw[2*j+k]%4
      const s=e.state[d]?chosen:-1
      e.slots[d]=s
      for(let i=8*e.t+d;i<size;i+=8)active[i]=s
    }
  }
  function grade(_,i,s){
    const rate=active[i]===s?94:[78,55,58,38][env.roles[4*(i%8)+s]]
    return Number(env.raw.readUInt32BE(4096+16*i+4*s)*100<rate*4294967296)
  }
  return {grade,env,bounds}
}
module.exports={world,paths}
