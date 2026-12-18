// Run locally only after sealing search choices. Strip IDs before model inference.
'use strict'
const assert=require('node:assert/strict')
const {load,save}=require('./infer.cjs')
const {traces}=load('paths'),targets=load('targets'),{cards}=load('library')
assert.equal(traces.length,384)
const turns=[...traces.map(r=>r.path),...targets].map(path=>path.map(i=>cards[i].turn))
save('turns',turns)
