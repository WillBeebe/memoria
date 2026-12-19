'use strict'
const assert=require('node:assert/strict')
const {reader,restore}=require('../recall/reader.cjs')
const {scenarios}=require('../recall/world.cjs')
const {world}=require('../links/world.cjs')
const {pop}=require('../links/simulate.cjs')
const {variable,fixed,prefix}=require('./sim.cjs')
const {network,policies}=require('./run.cjs')
const {verify}=require('../recall/audit.cjs')
const dev=require('./results/dev.json')
const best=dev.grid.filter(r=>r.pass).sort((a,b)=>a.tasks-b.tasks)[0]
assert.deepEqual(dev.selected,best)
assert.deepEqual(variable(best.peers,best.peak,best.opening),policies.adaptive)
assert.equal(policies.switch40.peers,Math.ceil(best.mean/8)*8)
for (const bad of [variable(32,29,512),variable(32,16,512),variable(0,64,512),
                   variable(32,64,20000),fixed(136),fixed(4)])
  assert.throws(()=>reader(bad))
const w=world(180002,'reunion','quiet')
const former=w.periods[0].truth & ~w.periods[1].truth
assert.equal(pop(former),8)
assert.equal(pop(former&w.periods[2].truth),1)

// One mature absent link receiving 32 identical signs contributes 30,560.
// The third resolution crosses the trigger. The next 48 decisions buy 96.
const s=reader(policies.adaptive).snapshot()
s.original.steps=200
s.run[0]=128
const cold=restore(s)
for(let i=0;i<3;i++){
  const u=cold.decide()
  assert.equal(u.peers,32)
  cold.resolve(u,0,new Uint32Array(8))
}
const hot=cold.snapshot()
assert.equal(hot.left,48)
assert.equal(hot.drift,0)
assert.throws(()=>restore({...hot,left:49}))
assert.throws(()=>restore({...hot,drift:1}))
assert.throws(()=>restore({...hot,burst:null}))
const b=restore(JSON.parse(JSON.stringify(hot)))
for(let t=0;t<49;t++){
  const u=cold.decide(),v=b.decide()
  assert.equal(u.peers,t<48?96:32)
  assert.deepEqual(u,v)
  assert.throws(()=>b.resolve(v,0,new Uint32Array(32)),/peer/)
  const words=new Uint32Array(u.peers/4)
  b.resolve(v,0,words)
  cold.resolve(u,0,words)
}
assert.deepEqual(cold.snapshot(),b.snapshot())
const short=reader(variable(8,64,512)), u=short.decide()
assert.throws(()=>short.resolve(u,0,new Uint32Array(8).fill(256)),/padding/)
short.resolve(u,0,new Uint32Array(8))

// Complement every unpurchased bit in one copy of a complete peer tape.
// Even when the final word is partial, the purchased response must be identical.
const source=scenarios(180003,'echo'), tape=source.signals[128], changed=tape.slice()
for(const policy of [policies.adaptive,policies.switch40]){
  let a=reader(policy), c=reader(policy)
  const choices=new Uint8Array(10000), grades=new Uint8Array(10000), masks=new Uint32Array(10000)
  const bought=new Uint8Array(10000), slow=new Uint32Array(10000)
  let hits=0
  for(let t=0;t<10000;t++){
    const v=a.decide(), z=c.decide()
    assert.deepEqual(v,z)
    const n=v.peers
    for(let j=0;j<32;j++){
      const kept=Math.min(32,Math.max(0,n-(j%4)*32))
      changed[32*t+j]=tape[32*t+j]^~(2**kept-1)
    }
    const width=8*Math.ceil(n/32)
    const pick=v.choices, g=(source.potential[0][t]&~pick)|(source.potential[1][t]&pick)
    a.resolve(v,g,prefix(tape,t,n,new Uint32Array(width)))
    c.resolve(z,g,prefix(changed,t,n,new Uint32Array(width)))
    if(t%401===0) c=restore(JSON.parse(JSON.stringify(c.snapshot())))
    bought[t]=n
    choices[t]=pick
    grades[t]=g
    masks[t]=v.links
    slow[t]=v.slow
    hits+=pop(g)
  }
  assert.deepEqual(a.snapshot(),c.snapshot())
  const path={choices,grades,masks,slow,bought,hits}
  verify(source,policy,path)
  bought[100]=128
  assert.throws(()=>verify(source,policy,path),/budget mismatch/)
}
// The 20-decision hit counter must start at the hidden boundary, not at tick zero.
const {measure}=require('../recall/measures.cjs')
const fixture={masks:new Uint32Array(10000),grades:new Uint8Array(10000),hits:160}
fixture.grades.fill(255,w.periods[1].end,w.periods[1].end+20)
assert.equal(measure(w,fixture,fixture).earlyHits,160)

const score=require('./results/score.json')
assert.deepEqual(score.policies,policies)
assert.equal(network(190000).trace,score.first)
console.log('Verified budgets, 48-round trigger, signal isolation, restarts and first 50 held-out trajectories.')
