'use strict'
const assert=require('node:assert/strict')
const {reader,policies}=require('./reader.cjs')
const sources=['d','a','c','b']
const opts={sources,policy:'trial8'}
const bank=reader(opts)
const t=bank.open()
assert.equal(t.source,'a')
assert.throws(()=>bank.open())
assert.throws(()=>bank.freeze())
assert.throws(()=>bank.resolve({...t,source:'b'},1))
assert.throws(()=>bank.resolve(t,[1,0,0,1]))
bank.resolve(t,1)
assert.throws(()=>bank.resolve(t,1))
for(let n=1;n<64;n++){
  const ticket=bank.open()
  assert.equal(ticket.source,'abcd'[n%4])
  bank.resolve(ticket,Number(ticket.source==='a'))
}
assert.deepEqual(bank.scores().map(r=>r.hits),[8,0,0,0])
const check=bank.open()
assert.equal(check.source,'b')
bank.resolve(check,1)
const snapshot=bank.freeze()
const resumed=reader({...opts,snapshot})
assert.equal(snapshot.left,2)
const next=resumed.open()
assert.equal(next.source,'b')
resumed.resolve(next,0)
assert.equal(resumed.open().source,'a')
assert.deepEqual(bank.scores().map(r=>r.hits),[8,1,0,0])
assert.throws(()=>reader({...opts,policy:'greedy',snapshot}))
assert.throws(()=>reader({...opts,snapshot:{...snapshot,turn:66}}))
assert.throws(()=>reader({...opts,sources:['a','a','b','c']}))
for(const policy of Object.keys(policies)){
  const config={sources,policy,select:({bucket})=>bucket>=2}
  const live=reader(config)
  const bits={a:[],b:[],c:[],d:[]}
  for(let i=0;i<220;i++){
    const loaded=reader({...config,snapshot:JSON.parse(JSON.stringify(live.freeze()))})
    const one=live.open(),two=loaded.open()
    assert.deepEqual(one,two)
    const hit=Number((i*31)%43<25)
    bits[one.source].push(hit)
    live.resolve(one,hit)
    loaded.resolve(two,hit)
    assert.deepEqual(live.freeze(),loaded.freeze())
    for(const {source,hits} of live.scores()){
      assert.equal(hits,bits[source].slice(-8).reduce((s,x)=>s+x,0))
    }
  }
}
console.log('Selective updates, single-use tickets, probe continuation and snapshot replay verified.')
