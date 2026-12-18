'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const {ledger,restore}=require('../trust/bank.cjs')
const recent=require('../runtime/recent.cjs')
const kind='memoria-recent-v1'
const digest=(base,tails)=>createHash('sha256').update(JSON.stringify([kind,base.digest,tails])).digest('hex')
function adaptive(snapshot){
  const tails=new Map()
  const base=snapshot?restore(snapshot.base,{resume:true}):ledger()
  let sealed=false
  if(snapshot){
    const {base:state,tails:rows}=snapshot
    assert(snapshot.kind===kind&&rows.length===state.rows.length)
    assert.equal(digest(state,rows),snapshot.digest,'invalid recent snapshot')
    for(const [i,[scope,id,hits,misses]] of state.rows.entries()){
      const bits=rows[i]
      assert(scope.startsWith('domain.')&&scope.length>7)
      assert(typeof bits==='string'&&/^[01]+$/.test(bits)&&bits.length===Math.min(32,hits+misses))
      const good=bits.split('1').length-1
      assert(good<=hits&&bits.length-good<=misses)
      const q=recent()
      for(const bit of bits)q.push(Number(bit))
      tails.set(scope+'/'+id,q)
    }
  }
  function record(topic,id,expected,correct){
    assert(!sealed&&typeof topic==='string'&&topic.length>0)
    assert(correct===1||correct===0,'use a resolved 0 or 1')
    const scope='domain.'+topic,key=scope+'/'+id
    base.record(scope,id,expected,correct,1-correct)
    if(!tails.has(key))tails.set(key,recent())
    tails.get(key).push(correct)
  }
  function profile(topic,id,width=16){
    if(width==='all')return base.profile(topic,id)
    assert(Number.isInteger(width)&&width>=1&&width<=32)
    const scope='domain.'+topic
    assert(typeof topic==='string'&&topic.length>0)
    base.counts(scope,id)
    const q=tails.get(scope+'/'+id)
    if(!q)return base.profile(topic,id)
    return {source:id,basis:'recent',hits:q.correct(width),total:q.trials(width),rate:q.rate(width)}
  }
  function choose(topic,sources,width=16){
    assert(Array.isArray(sources)&&new Set(sources).size===sources.length)
    let best=null
    for(const s of sources.slice().sort()){
      const row=profile(topic,s,width)
      if(row.rate!==null&&(!best||row.rate>best.rate))best=row
    }
    return best
  }
  function guarded(topic,sources,incumbent,width=8,margin=2){
    assert(Number.isInteger(width)&&width>=1&&width<=32)
    assert(Number.isInteger(margin)&&margin>=1&&margin<=width)
    const challenger=choose(topic,sources,width)
    if(!challenger||!sources.includes(incumbent)||challenger.source===incumbent)return challenger
    const current=profile(topic,incumbent,width)
    if(current.basis!=='recent')return challenger
    const q=tails.get('domain.'+topic+'/'+incumbent)
    return challenger.basis==='recent'&&challenger.total===width&&
      q.displace(width,challenger.hits,margin)===1?challenger:current
  }
  function freeze(){
    sealed=true
    const state=base.freeze()
    const rows=state.rows.map(([scope,id])=>{
      const q=tails.get(scope+'/'+id)
      return Array.from({length:q.trials(32)},(_,i)=>q.atAge(i)).reverse().join('')
    })
    return {kind,base:state,tails:rows,digest:digest(state,rows)}
  }
  return {record,profile,choose,guarded,freeze}
}
module.exports={adaptive}
