'use strict'
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const bank=require('../runtime/votes.cjs')
const sha=bytes=>createHash('sha256').update(bytes).digest('hex')
const cells=288, kind='memoria-qwen3-votes-v1'
const letters=[0,1,2]
function check(ok,msg){if(!ok)throw Error(msg)}
function address(room,history){
  check(Number.isInteger(room)&&room>=0&&room<32,'invalid room')
  check(typeof history==='string'&&/^[ABC]{2,6}$/.test(history),'invalid history')
  return 9*room+3*'ABC'.indexOf(history.at(-2))+'ABC'.indexOf(history.at(-1))
}
function proposal(logits,temperature=1){
  check(Number.isFinite(temperature)&&temperature>0,'expected positive temperature')
  check(Array.isArray(logits)&&logits.length===3&&logits.every(Number.isFinite),'expected A,B,C logits')
  const peak=Math.max(...logits)
  return logits.map(x=>Math.exp((x-peak)/temperature))
}
function snapshot(g,source){
  const counts=Array.from({length:cells},(_,i)=>letters.map(k=>g.count(i,k)))
  return Buffer.from(JSON.stringify({kind,source,counts})+'\n')
}
function open(bytes,digest){
  check(sha(bytes)===digest,'vote snapshot digest mismatch')
  const data=JSON.parse(bytes)
  check(data.kind===kind&&/^[a-f0-9]{64}$/.test(data.source)&&Array.isArray(data.counts)&&data.counts.length===cells,'invalid vote schema')
  const g=bank()
  data.counts.forEach((row,i)=>{
    check(Array.isArray(row)&&row.length===3,'invalid vote row')
    row.forEach((n,k)=>check(Number.isSafeInteger(n)&&g.add(i,k,n)===1,'invalid votes'))
  })
  g.freeze()
  return Object.freeze({digest,source:data.source,read(room,history,logits,temperature=1){
    const i=address(room,history),p=proposal(logits,temperature)
    const votes=letters.map(k=>g.count(i,k))
    const probabilities=letters.map(k=>g.posterior(i,k,...p))
    return {votes,probabilities,prediction:'ABC'[probabilities.indexOf(Math.max(...probabilities))]}
  }})
}
module.exports={address,open,snapshot,sha,proposal}
if(require.main===module){
  try{
    const [file,digest,room,history,...z]=process.argv.slice(2)
    const temperature=z.length===4?Number(z.pop()):1
    check(/^(0|[1-9][0-9]?)$/.test(room)&&z.length===3&&z.every(v=>v.trim()),'usage: FILE SHA256 ROOM HISTORY LOGIT_A LOGIT_B LOGIT_C [TEMPERATURE]')
    console.log(JSON.stringify(open(fs.readFileSync(file),digest).read(Number(room),history,z.map(Number),temperature)))
  } catch(e){console.error(e.message);process.exitCode=1}
}
