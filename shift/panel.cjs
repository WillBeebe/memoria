'use strict'
// One draw per source, tick and topic. Matched forks use the very same draws.
const {save,topics,sites,ids,random,shuffle}=require('./common.cjs')
const r=random(1379107)
let order
const networks=sites.map((_,world)=>{
  if(world%4===0)order=shuffle(ids,r)
  const roles=order.slice()
  order.push(order.shift())
  const draws=Array.from({length:120},()=>topics.map(()=>({outcome:r(2),noise:ids.map(()=>r(100))})))
  function block(start,length,mode){
    return draws.slice(start,start+length).map(tick=>tick.map(({outcome,noise},d)=>{
      const expert=roles[d],next=roles[(d+1)%3],generalist=roles[3]
      const best=mode==='rotate'?next:mode==='fail'?generalist:expert
      const reports=ids.map((s,i)=>{
        const accuracy=s===generalist?74:s===best?92:mode==='fail'&&s===expert?20:54
        return noise[i]<accuracy?outcome:1-outcome
      })
      return {best,outcome,reports}
    }))
  }
  return {history:block(0,64),before:block(64,8),stable:block(72,24),
    rotate:block(72,24,'rotate'),fail:block(72,24,'fail'),recover:block(96,24)}
})
save('held',networks)
// Only past resolutions are consumed by the online learner, one round at a time.
const grades=networks.map(p=>Object.fromEntries(Object.entries(p).map(([phase,ticks])=>[phase,
  ticks.map(tick=>tick.map(({reports,outcome})=>reports.map(x=>Number(x===outcome))))])))
save('grades',grades)
