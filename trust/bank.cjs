'use strict'
const assert=require('node:assert/strict')
const make=require('../runtime/trust.cjs')
const policy=require('./policy_gen.cjs')
const {createHash}=require('node:crypto')
const sha=b=>createHash('sha256').update(b).digest('hex')
const kind='memoria-trust-v1'
function ledger(){
  const bank=make(),slots=new Map()
  let locked=false
  const key=(scope,source)=>{
    for(const s of [scope,source])assert(typeof s==='string'&&/^[a-zA-Z0-9_.-]{1,64}$/.test(s),'invalid source or scope')
    return scope+'/'+source
  }
  function slot(scope,source){return slots.get(key(scope,source))??-1}
  function counts(scope,source){
    const i=slot(scope,source)
    if(i<0)return [0,0]
    return [bank.won(i),bank.total(i)-bank.won(i)]
  }
  // expected is an optimistic cursor, not a time stamp. Only verified outcomes go here.
  function record(scope,source,expected,wins,losses){
    const k=key(scope,source),i=slots.get(k)??slots.size
    assert(!locked&&i<128,'sealed or full')
    assert([expected,wins,losses].every(Number.isSafeInteger))
    assert.equal(bank.add(i,expected,wins,losses),1,'stale or invalid history')
    slots.set(k,i)
  }
  function freeze(){
    locked=true
    bank.freeze()
    const rows=[...slots.keys()].sort().map(k=>{
      const id=k.split('/')
      return [...id,...counts(...id)]
    })
    return {kind,rows,digest:sha(JSON.stringify([kind,rows]))}
  }
  function lane(source){
    const i=slot('lanes',source)
    return i<0?1/8:bank.lane(i)
  }
  function prefer(reader,source){
    return reader!==source&&bank.prefer(slot('term.'+reader,source))===1
  }
  function reliance(reader,group){
    assert(group==='one'||group==='three','unknown reliance group')
    const ids=[0,1,2,3].map(n=>slot('path.'+reader+'.'+group,'level'+n))
    return [0,.25,.5,1][bank.best(...ids)]??0
  }
  // IDs travel with observations, even if a contributor skips a turn.
  function reports(reader,group,observations){
    const strength=reliance(reader,group)
    assert(observations.length<=policy.groupCapacity(group==='three'))
    assert.equal(new Set(observations.map(o=>o.id)).size,observations.length,'duplicate contributor')
    return observations.map(({id,hints})=>({id,hints,accuracy:lane(id),strength}))
  }
  function consult(reader,source,own,vote){
    return prefer(reader,source)?promote(own,vote):own
  }
  // A null topic explicitly requests pooled evidence. Never pool other tasks.
  function profile(topic,source){
    key('domain',source)
    if(topic!==null)key(topic,source)
    const local=topic===null?-1:slot('domain.'+topic,source)
    const pooled=[0,0]
    for(const [k,i] of slots){
      if(!k.startsWith('domain.')||!k.endsWith('/'+source))continue
      pooled[0]+=bank.won(i)
      pooled[1]+=bank.total(i)
    }
    const score=bank.expertise(local,...pooled)
    if(score<0)return {source,basis:'none',hits:0,total:0,rate:null}
    const [hits,total]=local<0?pooled:[bank.won(local),bank.total(local)]
    return {source,basis:local<0?'pooled':'domain',hits,total,rate:score}
  }
  function choose(topic,sources){
    assert(Array.isArray(sources)&&new Set(sources).size===sources.length,'duplicate source')
    let best=null
    for(const id of sources.slice().sort()){
      const row=profile(topic,id)
      if(row.rate!==null&&(!best||row.rate>best.rate))best=row
    }
    return best
  }
  return {record,counts,freeze,lane,prefer,reliance,reports,consult,profile,choose}
}
function restore(snapshot,{resume=false}={}){
  assert(snapshot.kind===kind&&Array.isArray(snapshot.rows))
  const b=ledger()
  for(const [s,id,good,bad] of snapshot.rows)b.record(s,id,0,good,bad)
  assert.deepEqual(b.freeze(),snapshot,'invalid trust snapshot')
  if(!resume)return b
  const copy=ledger()
  for(const [s,id,good,bad] of snapshot.rows)copy.record(s,id,0,good,bad)
  return copy
}
function promote(own,vote){
  const i=own.indexOf(vote)
  return i>0?[vote,...own.slice(0,i),...own.slice(i+1)]:own
}
module.exports={ledger,restore,promote}
