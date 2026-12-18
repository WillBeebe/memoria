'use strict'
const assert=require('node:assert/strict')
const frontier=require('../runtime/frontier.cjs')
const {candidates,search,support}=require('./search.cjs')
const f=frontier()
for(const n of [0,13,1.5])assert.equal(f.begin(n),0)
for(let width=1;width<=12;width++){
  f.begin(width)
  const rows=Array.from({length:140},(_,id)=>[id,-(id*7%19)])
  for(const [id,v] of rows.slice().reverse())f.offer(id,v)
  const expected=rows.sort((a,b)=>b[1]-a[1]||a[0]-b[0]).slice(0,width)
  expected.forEach(([id],i)=>assert.equal(f.pick(i),id))
  assert.equal(f.pick(width),-1)
}
assert.equal(f.bound(-7,1,2,-1,0,2,6,31),-38)
assert.equal(f.bound(-7,1,2,3,-1,-1,-1,31),-7)
assert.deepEqual(candidates(Array(3).fill(Array(16).fill(0))).map(r=>r.id),Array.from({length:24},(_,i)=>i))
assert.throws(()=>candidates([[1],[2],[3]]))

// The first 12 roots all contradict a late observation. Only rank 13 can win.
// A reranker that discards alternate roots cannot recover this path.
async function test(){
  let inflight=0,peak=0
  const roots=Array.from({length:24},(_,i)=>({id:i,cost:-100000*i}))
  const options={first:null,hints:[4,4,4],delayAll:true,
    rank:k=>k===null?roots:[{id:k+100,cost:0}],
    open:async id=>{
      peak=Math.max(++inflight,peak)
      await new Promise(resolve=>setImmediate(resolve))
      --inflight
      return {id,lane:id%100===12?4:0}
    },next:r=>r.id}
  const pruned=await search({...options,backtrack:false})
  assert.deepEqual(pruned.path,[0,100,200])
  assert(pruned.unresolved)
  const result=await search(options)
  assert.equal(peak,12)
  assert.deepEqual(result.path,[12,112,212])
  assert.equal(result.waves.length,6)
  assert.equal(result.unresolved,false)
  assert(result.waves[3].opened.some(p=>p.length===1&&p[0]===12))
  assert(Math.abs(support(result).reduce((s,r)=>s+r.share,0)-1)<1e-10)
  const noHint=await search({...options,hints:undefined})
  assert.deepEqual(noHint.path,pruned.path)
  assert.equal(noHint.reads,36)
  const noisy=await search({...options,accuracy:1/8})
  assert.deepEqual(noisy.path,pruned.path)
  await assert.rejects(search({...options,width:13}))
  await assert.rejects(search({...options,hints:[1,1,8]}))
  await assert.rejects(search({...options,rank:()=>[roots[0],roots[0]]}))
  await assert.rejects(search({...options,open:async()=>{throw Error('missing')}}),/missing/)
  console.log('Twelve concurrent opens verified. Recovered an archived root at rank 13.')
}
test().catch(e=>{console.error(e);process.exitCode=1})
