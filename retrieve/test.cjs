'use strict'
const search=require('../runtime/search.cjs')
const assert=require('node:assert/strict')
const addresses=new Set()
for(let i=0;i<4096;i++){
  const g=search()
  for(let j=0;j<3;j++){
    assert.equal(g.menu(),0)
    assert.equal(g.link(0),-1)
    for(const x of [-1,16,0.1])assert.equal(g.select(x),-1)
    assert.equal(g.card(j),-1)
    assert.equal(g.select(i>>8),i>>8)
    assert.equal(g.menu(),1+(i>>8))
    assert.equal(g.select(i>>4&15),i>>4)
    assert.equal(g.menu(),17+(i>>4))
    assert.equal(g.select(i&15),i)
    assert.equal(g.menu(),-1)
    assert.equal(g.card(j),i)
    addresses.add(g.card(j))
    assert.equal(g.select(6),-1)
    assert.equal(g.link(2),-1)
    assert.equal(g.link(j%2),j===2?-1:j%2)
  }
  assert.equal(g.menu(),-1)
}
assert.equal(addresses.size,4096)
console.log('Fari reached all 4096 addresses and rejected premature, invalid and extra actions.')
