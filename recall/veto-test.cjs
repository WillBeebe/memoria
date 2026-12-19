'use strict'
const assert=require('node:assert/strict')
const {reader,restore}=require('./reader.cjs')
const {network,vetoMethods}=require('./run.cjs')
const {scenarios}=require('./world.cjs')

// A mature link can be dormant even if the ordinary graph still favors it.
// An equally scored pair that has never matured follows the slow graph.
const stored=reader(vetoMethods.veto).snapshot()
stored.original.steps=500
stored.original.mask=3
stored.original.scores[0]=stored.original.scores[1]=6144
stored.run[0]=128
stored.run[1]=127
assert.equal(restore(stored).decide().links,2)
stored.overlay=1
stored.strength[0]=16384
assert.equal(restore(stored).decide().links,3)
stored.original.mask=2
stored.original.scores[0]=0
assert.equal(restore(stored).decide().links,3)
assert.throws(()=>restore({...stored,continuous:'no'}))
const alt=new Uint32Array(32)
alt.fill(0xffffffff,4,8)
const agent=restore(stored)
agent.resolve(agent.decide(),0,alt)
assert.equal(agent.snapshot().overlay&1,0)
assert.equal(agent.decide().links&1,0)

const w=scenarios(150012,'echo')
const a=reader(vetoMethods.veto)
let b=reader(vetoMethods.veto)
for(let t=0;t<w.potential[0].length;t++){
  if(t%997===0) b=restore(JSON.parse(JSON.stringify(b.snapshot())))
  const u=a.decide(), v=b.decide()
  assert.deepEqual(u,v)
  const grades=(w.potential[0][t]&~u.choices)|(w.potential[1][t]&u.choices)
  const words=w.signals[128].subarray(t*32,t*32+32)
  a.resolve(u,grades,words)
  b.resolve(v,grades,words)
}
assert.deepEqual(a.snapshot(),b.snapshot())
const result=require('./results/veto.json')
assert.deepEqual(result.methods,vetoMethods)
assert.equal(network(170000,vetoMethods).trace,result.first)
console.log('Continuous evidence, veto authority, snapshot continuation and 16 matched follow-up histories verified.')
