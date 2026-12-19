'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const {parallel}=require('../recall/parallel.cjs')
const {scenarios}=require('../recall/world.cjs')
const {simulate,pop}=require('../links/simulate.cjs')
const {config}=require('../links/reader.cjs')
const {audit}=require('../links/audit.cjs')
const {verify}=require('../recall/audit.cjs')
const {policies:existing,names:primary}=require('../efficiency/run.cjs')
const {worlds,histories}=require('../efficiency/sim.cjs')
const {localHistories}=require('./sim.cjs')
const {options}=require('./graph.cjs')
const local=options({low:10,trigger:4200,opening:2048,region:1,pilot:32,star:true,hold:6,discount:256})
const policies={
  local, noisy:options({...local,jitter:1200,seed:7}),
  direct:options({...local,region:0,neighbors:false,star:false,hold:0,discount:0}),
  broad:options({low:8,trigger:4100,opening:1024,region:2,star:true,hold:8,discount:96}),
  fast:options({...local,low:16,trigger:3400}),
  fixed16:existing.fixed16,global:existing.adaptive,fixed128:existing.fixed128
}
const extra=['isolated','apart'], names=[...primary,...extra]
function isolation(seed) {
  const cases=extra.map(e=>scenarios(seed,e))
  const [a,b]=cases,split=a.periods[1].end
  assert.equal(pop(a.periods[2].truth^b.periods[2].truth),1)
  assert.equal(a.periods[2].truth & b.periods[2].truth,b.periods[2].truth)
  for(let i=0;i<2;i++)assert.deepEqual(a.potential[i].subarray(0,split),b.potential[i].subarray(0,split))
  assert.deepEqual(a.signals[128].subarray(0,split*32),b.signals[128].subarray(0,split*32))
  let changed=0
  for(let t=split;t<10000;t++){
    changed|=(a.potential[0][t]^b.potential[0][t])|(a.potential[1][t]^b.potential[1][t])
    for(let k=0;k<32;k++) if(a.signals[128][32*t+k]!==b.signals[128][32*t+k]) changed|=1<<(k>>2)
  }
  assert.equal(pop(changed),1)
  const base=simulate(a.potential,'live',config)
  audit(a.potential,'live',config,base)
  return {cases,names:extra,base,split}
}
function network(seed,extraCheck,readers=policies){
  assert(Number.isInteger(seed)&&seed>=210000&&seed<210128)
  const row={seed}, digest=createHash('sha256')
  for(const w of [worlds(seed,primary),isolation(seed)]){
    for(const [id,p] of Object.entries(readers)){
      const sparse=p.low!==undefined
      function inspect(world,path,name){
        if(sparse){
          audit(world.potential,'live',config,path,path.slow)
          const tape=path.asks
          for(let t=0;t<10000;t++){
            let cost=0, max=0, count=0
            for(let j=8*t;j<8*t+8;j++){
              const x=tape[j]
              cost+=x
              max=Math.max(x,max)
              if(x>p.low) count++
            }
            if(cost!==path.signs[t]||max!==path.width[t]||count!==path.awake[t]||max>p.peak)
              throw Error('charge mismatch')
          }
          if(extraCheck) extraCheck(world,p,path)
          digest.update(tape)
        }else{
          verify(world,p,path)
          digest.update(path.bought)
        }
        const packed=Buffer.alloc(path.masks.length*4)
        path.masks.forEach((v,i)=>packed.writeUInt32LE(v,4*i))
        digest.update(path.choices).update(path.grades).update(packed)
      }
      const result=(sparse?localHistories:histories)(w,p,inspect)
      if(!sparse) for(const m of Object.values(result)){
        m.earlySigns=8*m.earlyTasks
        m.signs=8*m.tasks
        m.all=m.any=m.boosted
        m.endpoints=8*m.boosted
      }
      row[id]={...row[id],...result}
    }
  }
  row.trace=digest.digest('hex')
  return row
}
function finish(rows){
  assert.equal(rows.length,128)
  rows.forEach((r,i)=>assert.equal(r.seed,210000+i))
  fs.mkdirSync('build/local',{recursive:true})
  fs.writeFileSync('build/local/audit.json',JSON.stringify({policies,names,rows})+'\n')
  console.log('Checked charges, choices, grades and matched prefixes across 7,168 trajectories.')
}
if(require.main===module) parallel(__filename,210000,128,network,finish)
module.exports={network,policies,names,isolation}
