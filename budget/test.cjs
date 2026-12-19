'use strict'
const assert=require('node:assert/strict')
const {reader,learn,methods}=require('./bank.cjs')
const {environment}=require('./lab.cjs')
const model=require('./results/model.json')
const bank=learn(model)
const f=require('../runtime/budget.cjs')()
assert.equal(f.cell(4,1,23,1),0)
assert.equal(f.cell(7,4,24,4),71)
assert.equal(f.cell(5,2,24,2),27)
assert.equal(f.cell(6,3,23,3),43)
assert.equal(f.risk(0,0,0.25),0.75)
assert.equal(f.value(0,0,2,0,0,3),-1)
for(const [score,want] of [[0,0],[0.0000004,0],[0.0000006,1],[-1,0]]){
  for(let d=0;d<8;d++)f.offer(d,score,-1)
  f.allocate(1,0,1)
  assert.equal(f.probe(0),want)
}
for(let d=0;d<8;d++)f.offer(d,d,d)
f.allocate(2,1,0)
assert(f.probe(0)&&f.probe(1))
const opts={method:'rise',count:1,bank}
const r=reader(opts),token=r.open(),hits=Array(8).fill(1)
assert.throws(()=>r.open())
assert.throws(()=>r.freeze())
assert.throws(()=>{token.sources[0]=3})
assert.throws(()=>r.resolve({...token},hits))
for(const bad of [hits.slice(1),[...hits,0],Array(8),[...hits.slice(1),2],Array(8).fill([1,0])])
  assert.throws(()=>r.resolve(token,bad))
r.resolve(token,hits)
assert.throws(()=>r.resolve(token,hits))
assert.equal(r.freeze().turn,1)
assert.throws(()=>reader({...opts,count:2}))
assert.throws(()=>reader({...opts,method:'qwen'}))
const env=environment('test',1,101)
for(const method of methods.filter(m=>m!=='qwen')){
  const count=method==='none'?0:1
  const options={method,count,bank}
  let agent=reader(options),original
  for(let t=0;t<165;t++){
    if([3,64,67,80,160].includes(t)){
      const snapshot=JSON.parse(JSON.stringify(agent.freeze()))
      original=agent
      agent=reader({...options,snapshot})
      assert.throws(()=>reader({...options,snapshot:{...snapshot,turn:t+1}}))
      if(method==='rise')assert.throws(()=>reader({...options,method:'risk',snapshot}))
    }
    const draw=method==='random'&&t>=64?env.schedule[t-64].slice(0,count):undefined
    const batch=agent.open(draw),n=batch.probes.reduce((a,b)=>a+b)
    if(t<64||method==='stop96'&&t>=160)assert.equal(n,0)
    else if(method==='optional'&&t%4)assert(n<=1)
    else assert.equal(n,method==='sparse'&&t%4?0:count)
    const grades=batch.sources.map((s,d)=>env.grade('abrupt',t,d,s))
    if(original){
      const old=original.open(draw)
      assert.deepEqual(batch,old)
      original.resolve(old,grades)
    }
    agent.resolve(batch,grades)
  }
  assert.deepEqual(agent.freeze(),original.freeze())
}
console.log('Budget boundaries, sealed feedback and resumed histories passed')
