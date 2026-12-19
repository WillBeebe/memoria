// Training-only simulation of a single topic with no competing alarm.
'use strict'
const pop=Array.from({length:256},(_,i)=>i.toString(2).split('1').length-1)
function leader(bits){
  let a=0
  for(let j=1;j<4;j++)if(pop[bits[j]]>pop[bits[a]])a=j
  return a
}
function forecast(env,world,d,start,history,stamps,loss,candidate,windowSize){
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
module.exports={leader,forecast}
