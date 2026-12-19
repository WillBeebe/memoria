'use strict'
const {reader,learn}=require('../budget/bank.cjs')
const {lifelong,size}=require('../targeting/simulate.cjs')
const {compileRank}=require('../targeting/reader.cjs')
const {compile,methods}=require('./reader.cjs')
const budget=learn(require('../budget/results/model.json'))
const targeted=compileRank(lifelong,require('../targeting/results/model.json'))
const model=require('./results/model.json')
function config(method,options){
  const interest=methods.includes(method)?compile(model,options):method==='targeted'?targeted:lifelong
  return {bank:budget,method,count:1,interest}
}
function simulate(env,method,options){
  const agent=reader(config(method,options)),log=Buffer.alloc(size)
  const weights=methods.includes(method)?new Uint16Array(size/8):null
  for(let t=0;t<size/8;t++){
    const b=agent.open()
    if(weights)weights[t]=Math.round(2000*b.recurring)
    const hits=b.sources.map((s,d)=>env.grade(null,t*8+d,s))
    agent.resolve(b,hits)
    for(let d=0;d<8;d++)log[8*t+d]=b.sources[d]+4*hits[d]+8*b.probes[d]
  }
  return {log,weights}
}
module.exports={config,simulate}
