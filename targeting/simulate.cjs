// Training and evaluation use different seeds. No simulator object enters the reader.
'use strict'
const {learn,reader}=require('../budget/bank.cjs')
const {compileBank}=require('../intrinsic/reader.cjs')
const bank=learn(require('../budget/results/model.json'))
const lifelong=compileBank(require('../intrinsic/results/longer.json'))
const size=10064*8
function simulate(env,world,method,interest=lifelong){
  const agent=reader({method,bank,interest,count:1}),log=Buffer.alloc(size)
  for(let t=0;t<10064;t++){
    const batch=agent.open()
    const hits=batch.sources.map((j,d)=>env.grade(world,8*t+d,j))
    agent.resolve(batch,hits)
    for(let d=0;d<8;d++)log[8*t+d]=batch.sources[d]+4*hits[d]+8*batch.probes[d]
  }
  return log
}
module.exports={simulate,lifelong,size}
