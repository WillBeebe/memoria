'use strict'
const {reader}=require('../budget/bank.cjs')
const {config}=require('../adaptive/simulate.cjs')
const {byDomain}=require('./reader.cjs')
const groups=Object.freeze([0,0,1,1,2,2,3,3])
const crossed=Object.freeze([0,1,1,2,2,3,3,0])
const methods=['alarm','fixedHalf','adaptive','pooled','crossed','originalDecay','local']
function settings(method,options){
  if(!methods.includes(method))throw Error('unknown reader')
  if(['alarm','fixedHalf','adaptive'].includes(method))return config(method)
  const {scale,keep,reset}=method==='originalDecay'?{keep:850,scale:1000}:options
  const cfg=config('adaptive',{keep})
  const topics=method==='pooled'?Array(8).fill(0):method==='crossed'?crossed:groups
  return {...cfg,method:'domainAdaptive',interest:byDomain(cfg.interest,topics,scale,reset)}
}
function simulate(env,method,options){
  const agent=reader(settings(method,options)),log=Buffer.alloc(80512)
  const weights=method==='alarm'?null:new Uint16Array(80512)
  for(let t=0;t<10064;t++){
    const b=agent.open()
    const hits=b.sources.map((s,d)=>env.grade(null,t*8+d,s))
    agent.resolve(b,hits)
    for(let d=0;d<8;d++){
      const i=8*t+d
      if(weights)weights[i]=Math.round(2000*(b.recurringByTopic?.[d]??b.recurring))
      log[i]=b.sources[d]+4*hits[d]+8*b.probes[d]
    }
  }
  return {log,weights}
}
module.exports={simulate,settings,groups,crossed,methods}
