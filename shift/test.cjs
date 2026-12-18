'use strict'
const assert=require('node:assert/strict')
const {adaptive}=require('./bank.cjs')
const b=adaptive()
assert.equal(b.choose('cold',['new']),null)
const a=[1,1,0,1,1,1,1,0,0,1,1,1]
for(let i=0;i<75;i++){
  const bit=a[i%a.length]
  b.record('rain','x',i,bit)
  b.record('rain','y',i,1-bit)
  b.record('traffic','x',i,0)
  for(const w of [1,4,8,16,31,32]){
    const p=b.profile('rain','x',w)
    assert.equal(p.total,Math.min(i+1,w))
    const expected=Array.from({length:p.total},(_,k)=>a[(i-k)%a.length]).reduce((s,v)=>s+v,0)
    assert.equal(p.hits,expected)
    assert.equal(p.rate,(expected+1)/(p.total+2))
  }
}
assert.throws(()=>b.record('rain','x',74,1))
assert.throws(()=>b.record('rain','x',75,2))
assert.throws(()=>b.profile('rain','x',33))
assert.equal(b.profile('traffic','x').hits,0)
const snapshot=b.freeze()
const copy=adaptive(JSON.parse(JSON.stringify(snapshot)))
assert.throws(()=>b.record('rain','x',75,0))
for(const n of [1,8,16,32,'all'])assert.deepEqual(copy.profile('rain','x',n),b.profile('rain','x',n))
assert.equal(copy.profile('rain','x','all').total,75)
assert.equal(copy.profile('new','x').basis,'pooled')
for(let i=75;i<107;i++)for(const s of ['x','y'])copy.record('rain',s,i,Number(s==='y'))
assert.equal(copy.choose('rain',['x','y']).source,'y')
assert.equal(copy.choose('rain',['x','y'],'all').source,'x')
assert.equal(b.choose('rain',['x','y']).source,'x')
assert.deepEqual(adaptive(snapshot).freeze(),snapshot)
snapshot.tails.reverse()
assert.throws(()=>adaptive(snapshot))
const g=adaptive()
for(let i=0;i<9;i++){
  g.record('d','a',i,Number(i<7))
  g.record('d','b',i,1)
  assert.equal(g.guarded('d',['a','b'],'a').source,i===8?'b':'a')
}
assert.throws(()=>g.choose('d',['a','a']))
assert.throws(()=>g.guarded('d',['a','b'],'a',8,0))
console.log('Checked rolling tails, topic isolation, stale updates, restoration and switching guard.')
