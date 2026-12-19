'use strict'
const {environment}=require('../renewal/run.cjs')
const {scenario}=require('../renewal/audit.cjs')
const {promotions}=require('../intrinsic/audit.cjs')
const {simulate,lifelong}=require('./simulate.cjs')
const {compileRank}=require('./reader.cjs')
const model=require('./results/model.json')
const exploratory=[[8,0],[8,35000],[8,60000],[8,90000],[16,0],[16,60000],[24,0],[32,0]]
const gated=[[8,35000,4],[8,60000,4],[8,90000,4],[8,60000,6],[8,90000,6],[16,60000,4]]
const options=process.argv.includes('--gated')?gated:exploratory
const worlds=['silent','abrupt','gradual','stable']
const totals={}
for(let i=50000;i<50064;i++){
  const env=environment(i),labels=scenario(i)
  const ref=simulate(env,'silent','alarm')
  for(const [period,min,gate=-32] of [[0,0],...options]){
    const key=(gate===-32?[period,min]:[period,min,gate]).join('/')
    const s=totals[key]??={n:0,adopted:0,delay:0,probes:0,hits:[0,0,0,0]}
    const rank=period?compileRank(lifelong,model,period,min,gate):lifelong
    for(const [k,world] of worlds.entries()){
      const log=simulate(env,world,period?'targeted':'lifelong',rank)
      for(let j=512;j<log.length;j++){
        s.hits[k]+=log[j]>>2&1
        if(k<3)s.probes+=log[j]>>3
      }
      if(k===0)for(const [discarded,lag,adopted] of promotions(labels,ref,log))if(discarded){
        s.n++
        s.adopted+=adopted
        s.delay+=lag<0?128:lag
      }
    }
  }
}
console.log(JSON.stringify(totals,null,2))
