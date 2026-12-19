'use strict'
const assert=require('node:assert/strict')
const {createHash}=require('node:crypto')
const make=require('../runtime/curiosity.cjs')
const kind='memoria-choice-v1'
const policies=Object.freeze({
  greedy:[0,1], revisit8:[8,1], trial8:[8,3], trial16:[16,3], refresh8:[8,8],
  qwen:[0,1], noAge:[0,1]
})
const sha=data=>createHash('sha256').update(JSON.stringify(data)).digest('hex')
function reader({sources,policy,snapshot,select}){
  assert(Object.hasOwn(policies,policy))
  assert(Array.isArray(sources)&&sources.length===4&&new Set(sources).size===4)
  assert(sources.every(x=>typeof x==='string'&&x.length>0))
  const ids=sources.slice().sort(),[period,span]=policies[policy]
  const external=policy==='qwen'||policy==='noAge'
  assert(!external||typeof select==='function','supply a selection function')
  const state=make()
  let ticket=null
  if(snapshot){
    const {digest,...data}=snapshot
    assert.equal(sha(data),digest,'corrupt snapshot')
    assert.equal(data.kind,kind)
    assert.deepEqual(data.sources,ids)
    assert.equal(data.policy,policy)
    const {turn,left,slots}=data
    assert(Number.isSafeInteger(turn)&&turn>=0&&Number.isInteger(left)&&left>=0&&left<span)
    assert(slots.length===4)
    state.resume(turn,left)
    for(const [i,[bits,last]] of slots.entries()){
      assert(Number.isInteger(bits)&&bits>=0&&bits<=255)
      assert(Number.isSafeInteger(last)&&last>=0&&last<=Math.max(0,turn-1))
      state.seed(i,bits,last)
    }
    if(turn>=4)assert(new Set(slots.map(v=>v[1])).size===4&&slots.some(v=>v[1]===turn-1))
  }
  function open(){
    assert.equal(ticket,null,'resolve the outstanding consultation first')
    const turn=state.clock()
    let probe=false
    if(external&&turn>=64){
      const best=state.leader(),other=state.alternative()
      probe=select({turn,best:state.wins(best),other:state.wins(other),
        bucket:policy==='noAge'?-1:state.bucket()})
      assert.equal(typeof probe,'boolean')
    }
    const slot=state.open(period,span,Number(probe))
    assert(slot>=0)
    ticket=Object.freeze({turn,source:ids[slot]})
    return ticket
  }
  function resolve(token,hit){
    assert(ticket!==null&&token===ticket,'wrong or stale consultation')
    assert(hit===0||hit===1,'provide only the selected source’s binary grade')
    assert.equal(state.resolve(token.turn,ids.indexOf(token.source),hit),1)
    ticket=null
  }
  function freeze(){
    assert.equal(ticket,null,'unresolved consultation')
    const data={kind,sources:ids.slice(),policy,turn:state.clock(),left:state.remaining(),
      slots:ids.map((_,i)=>[state.history(i),state.stamp(i)])}
    return {...data,digest:sha(data)}
  }
  function scores(){
    return ids.map((source,i)=>({source,hits:state.wins(i),age:state.age(i)}))
  }
  return {open,resolve,freeze,scores}
}
module.exports={reader,policies}
