'use strict'
const assert = require('node:assert/strict')
const {reader,restore,methods,config,all} = require('./reader.cjs')
const {world,pairs,panels} = require('./world.cjs')
const {network} = require('./run.cjs')
const {audit} = require('./audit.cjs')
const {simulate,pop} = require('./simulate.cjs')
const {lag,stable} = require('./measures.cjs')
const result = require('./results/score.json')
const dev = require('./results/dev.json')

assert.deepEqual(config,result.config)
const best = dev.grid.filter(r => 20*r.falseLinks <= r.unrelated).sort((a,b)=>b.hits-a.hits)[0]
assert.deepEqual(dev.selected,best)
for (const key of Object.keys(config)) assert.equal(best[key],config[key])

const r = reader(), empty = r.snapshot(), ticket = r.decide()
assert(Object.isFrozen(ticket))
assert.deepEqual(ticket,{choices:0,links:0})
assert.throws(()=>r.decide(),/active/)
assert.throws(()=>r.snapshot(),/active/)
assert.throws(()=>r.resolve({...ticket},0),/foreign/)
for (const grades of [null,-1,1.5,256,NaN,[1,0]]) assert.throws(()=>r.resolve(ticket,grades),/binary/)
r.resolve(ticket,1)
assert.throws(()=>r.resolve(ticket,1),/stale/)
assert.deepEqual(r.snapshot().traces,[-45,55,55,55,55,55,55,55])
assert.deepEqual(r.snapshot().scores,empty.scores) // no prediction before the first observation
assert.equal(r.decide().choices,254)
for (const bad of [{version:2},{steps:-1},{mask:1},{traces:[1]},{scores:Array(28)},
                   {scores:Array(28).fill(1e5)},{high:3},{method:'other'}])
  assert.throws(()=>restore({...empty,...bad}))

// A link in the hysteresis interval needs its saved on/off bit. No two-hop borrowing.
const saved = {...empty,steps:3000,traces:[5,-9,40,0,0,0,0,0], scores:[...empty.scores]}
saved.scores[0] = saved.scores[7] = 4096 // AB, BC
assert.equal(restore(saved).decide().choices,5)
assert.equal(restore({...saved,mask:129}).decide().choices,6)
const {potential,periods,canonical} = world(130001,'reunion')
assert.equal(new Set(canonical).size,28)
const labels = ['00001112','00120122','00001112']
periods.forEach(({truth},p)=>pairs.forEach(([i,j],k)=>
  assert.equal(Boolean(truth & canonical[k]), labels[p][i] === labels[p][j])))
assert.equal(pop(periods[0].truth & ~periods[1].truth),8)
assert.equal(pop(periods[1].truth & ~periods[0].truth),6)
assert.equal(world(130001,'independent').periods[0].truth,0)
assert.equal(world(130001,'common').periods[0].truth,all)
assert(world(130001,'rapid').periods.every(p=>pop(p.truth)===12 && p.end-p.start===400))

for (const method of methods) {
  const a = reader(method)
  let b = reader(method)
  for (let t = 0; t < potential[0].length; t++) {
    if (t === 1999 || t === 2000 || t === 3250 || t === 6750) b = restore(JSON.parse(JSON.stringify(b.snapshot())))
    const u = a.decide(), v = b.decide()
    assert.deepEqual(u,v)
    const grades = (potential[0][t] & ~u.choices) | (potential[1][t] & u.choices)
    a.resolve(u,grades)
    b.resolve(v,grades)
  }
  assert.deepEqual(a.snapshot(),b.snapshot())
}
// Altering every unselected grade cannot affect the path. Corruptions must fail replay.
const path = simulate(potential,'live',config)
const alternate = potential.map((a,i)=>a.map((g,t)=>g ^ (i ? ~path.choices[t] : path.choices[t])))
assert.deepEqual(simulate(alternate,'live',config),path)
for (const key of ['choices','grades','masks']) {
  path[key][300] ^= 1
  assert.throws(()=>audit(potential,'live',config,path),/mismatch/)
  path[key][300] ^= 1
}
const history = new Uint32Array(1064).fill(3,0,64).fill(2,64)
const before = {end:64,truth:3}, after = {start:64,truth:0}
assert.deepEqual(lag(history,before,after,false),{possible:2,delays:[64,null]})
history[63] = 1
assert.equal(stable(history,64,true),1)
history[999] = 3
assert.deepEqual(lag(history,before,after,false),{possible:2,delays:[64]})
history.fill(3,64,1000)
assert.deepEqual(lag(history,before,after,false),{possible:2,delays:[1000]})

const first = network(140000)
assert.equal(first.trace,result.first)
for (const panel of panels) assert.equal(result[panel].decisions,20480000)
assert.equal(result.reunion.trip[0],2048)
assert.equal(result.reunion.latency.join[2].possible,3584)
console.log('Domain links verified across four policies, restarts and hidden panels.')
