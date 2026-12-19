// Post-study transfer check. Keep each topic's baseline rates, coin draws
// and calendar. On each rising edge choose a fresh slot BEFORE any grades.
'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {scenario}=require('../renewal/audit.cjs')
const {simulate,lifelong,size}=require('./simulate.cjs')
const {delays}=require('./audit.cjs')
const {compileRank}=require('./reader.cjs')
const bank=compileRank(lifelong,require('./results/model.json'))
function alternate(seed){
  const env=scenario(seed)
  const draws=createHash('sha256').update('memoria-new-recipient-v1/'+seed).digest()
  const active=new Int8Array(size).fill(-1)
  for(const [j,event] of env.events.entries()){
    event.slots={}
    for(const [k,d] of event.pair.entries()){
      const slot=event.state[d]?draws[2*j+k]%4:-1
      event.slots[d]=slot
      for(let i=8*event.t+d;i<size;i+=8)active[i]=slot
    }
  }
  function grade(world,i,s){
    assert.equal(world,'rotating')
    const p=s===active[i]?94:[78,55,58,38][env.roles[4*(i%8)+s]]
    return Number(env.raw.readUInt32BE(4096+16*i+4*s)*100<p*2**32)
  }
  return {grade,env}
}
function network(seed){
  const world=alternate(seed)
  const row={seed},hash=createHash('sha256')
  let ref
  for(const method of ['alarm','lifelong','targeted']){
    const log=simulate(world,'rotating',method,method==='targeted'?bank:lifelong)
    if(!ref)ref=log
    assert(log.subarray(0,1280).equals(ref.subarray(0,1280)))
    hash.update(log)
    let hits=0,probes=0
    for(let i=512;i<size;i++){
      hits+=log[i]>>2&1
      probes+=log[i]>>3
    }
    row[method]={hits,probes,cases:delays(world.env,ref,log)}
  }
  return {...row,trace:hash.digest('hex')}
}
if(require.main===module){
  const networks=Array.from({length:256},(_,i)=>network(70000+i))
  fs.mkdirSync('build/targeting',{recursive:true})
  fs.writeFileSync('build/targeting/transfer.json',JSON.stringify(networks)+'\n')
  console.log('Simulated 256 new networks with a uniformly redrawn recipient per rising edge')
}
module.exports={network,alternate}
