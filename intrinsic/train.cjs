// Matched training simulations. A fork receives only its own slot's grade.
// The evaluator and production reader never import these continuation rules.
'use strict'
const fs=require('node:fs')
const {environment,simulate}=require('../renewal/run.cjs')
const policy=require('../runtime/interest.cjs')()
const pop=Array.from({length:256},(_,i)=>i.toString(2).split('1').length-1)
const longer=process.argv.includes('--longer'),windowSize=longer?512:128
const cells=Array.from({length:longer?192:72},()=>[0,0,0])
function leader(bits){
  let a=0
  for(let j=1;j<4;j++)if(pop[bits[j]]>pop[bits[a]])a=j
  return a
}
function forecast(env,world,d,start,history,stamps,loss,candidate){
  const bits=history.slice(),last=stamps.slice()
  let total=0,left=0,resume=0,trial=candidate>=0?8:0
  for(let t=start;t<start+windowSize;t++){
    const a=leader(bits)
    let s=a
    if(left){
      s=a===0?1:0
      for(let j=0;j<4;j++)if(j!==a&&last[j]<last[s])s=j
      if(!--left)resume=t+65
    }else if(trial)s=candidate
    const hit=env.grade(world,8*t+d,s)
    total+=hit
    bits[s]=(2*bits[s]+hit)&255
    last[s]=t
    if(trial){
      trial--
      if(!hit||leader(bits)===s)trial=0
    }else if(s===a&&t>=resume){
      loss=Math.max(0,loss+3-5*hit)
      if(loss>=18){left=12;loss=0}
    }
  }
  return total
}
function collect(env,world,log,d){
  const bits=[0,0,0,0],last=[0,0,0,0],peak=[0,0,0,0]
  const successes=[0,0,0,0],visits=[0,0,0,0]
  const alarm=require('../runtime/renewal.cjs')()
  for(let t=0;t<10064;t++){
    if(t>=160&&(t-160)%64===0&&t+windowSize<=10064&&!alarm.remaining(d)&&t>=alarm.ready(d)){
      const a=leader(bits)
      let stay
      for(let j=0;j<4;j++)if(j!==a&&t-last[j]>=32){
        const k=longer?policy.lifelong(pop[bits[a]],successes[a],visits[a],successes[j],visits[j],t-last[j]):
          policy.cell(pop[bits[a]],pop[bits[j]],peak[j],t-last[j])
        if(stay===undefined)stay=forecast(env,world,d,t,bits,last,alarm.debt(d),-1)
        const diff=forecast(env,world,d,t,bits,last,alarm.debt(d),j)-stay
        cells[k][0]++
        cells[k][1]+=diff
        cells[k][2]+=diff*diff
      }
    }
    const b=log[8*t+d],s=b&3,h=b>>2&1
    bits[s]=(bits[s]*2+h)&255
    last[s]=t
    successes[s]+=h
    visits[s]++
    if(pop[bits[s]]>=7)peak[s]=1
    if(t>=160)alarm.grade(d,t,b>>3,h)
  }
}
for(let i=0;i<256;i++){
  const env=environment(10000+i),world=['stable','abrupt','gradual','silent'][i%4]
  const log=simulate(env,world,'alarm',new Int8Array(9904))
  for(let d=0;d<8;d++)collect(env,world,log,d)
}
fs.mkdirSync('build/intrinsic',{recursive:true})
const kind=longer?'memoria-lifelong-v1':'memoria-interest-v1'
fs.writeFileSync(longer?'build/intrinsic/longer.json':'build/intrinsic/model.json',JSON.stringify({kind,cells})+'\n')
console.log('Fit 256 training networks 10000–10255,',cells.reduce((n,r)=>n+r[0],0),'paired selective continuations')
