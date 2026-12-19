// Wrap a frozen adaptive bank. The group assignment is a public input,
// independent of the hidden conditions used by the experiment.
'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const make=require('../runtime/localtrust.cjs')
function byDomain(bank,topics,scale=1000,reset=0){
  assert(Object.isFrozen(bank)&&bank.id&&bank.evidence.length===12&&!bank.topics)
  assert(Array.isArray(topics)&&topics.length===8)
  const map=Object.freeze(Array.from(topics))
  const count=new Set(map).size
  assert(map.every(d=>Number.isInteger(d)&&d>=0&&d<count),'use consecutive domain indices from zero')
  assert(Number.isInteger(scale)&&scale>=1&&scale<=4000)
  assert([0,3,4,5].includes(reset))
  const id=createHash('sha256').update(JSON.stringify(['memoria-domains-v1',bank.id,map,scale,reset])).digest('hex')
  return Object.freeze({...bank,id,topics:map,count,scale,reset})
}
function local({topics,count,scale,keep}){
  const f=make()
  topics.forEach((d,i)=>f.assign(i,d))
  let weights
  function current(){
    if(!weights)weights=Object.freeze(topics.map((_,i)=>f.weight(i,scale)/1000))
    return weights
  }
  function update(topic,delta){
    f.learn(topic,delta)
    weights=null
  }
  function fade(){
    f.fade(keep)
    weights=null
  }
  function freeze(){
    return Array.from({length:count},(_,i)=>f.signal(i))
  }
  function restore(values){
    assert(Array.isArray(values)&&values.length===count)
    for(const [i,v] of values.entries()){
      assert(Number.isInteger(v)&&Math.abs(v)<=4000)
      f.restore(i,v)
    }
    weights=null
  }
  return {current,update,fade,freeze,restore,weight:i=>f.weight(i,scale)}
}
module.exports={byDomain,local}
