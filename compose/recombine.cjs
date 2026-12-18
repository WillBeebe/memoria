'use strict'
// Build questions with disjoint displayed row orders. No access to the answer key.
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {dir,load,save,encode,chat,rng,states}=require('./design.cjs')
const {sha}=require('../handoff/reader.cjs')
const {tables}=require('./library.cjs')
const maps=tables(dir),orders=load('orders.json'),r=rng(993721)
const original=new Set(fs.readFileSync(dir+'student.in','utf8').trim().split('\n').map(s=>JSON.parse(s)[0]))
const used=new Set(Array.from({length:16},(_,b)=>orders.slice(3*b,3*b+3).flat().join('')))
const letters=['123','PQR','XYZ','ABC']
const order=()=>{
  const x=states.slice()
  for(let k=2;k;k--){let j=r(k+1);[x[k],x[j]]=[x[j],x[k]]}
  return x
}
const jobs=[],cases=[]
for(let b=0;b<8;b++){
  const sources=[b,(b+5)%16,(b+10)%16]
  let layout
  do {layout=states.map(order)} while(used.has(layout.flat().join('')))
  used.add(layout.flat().join(''))
  for(let id=0;id<27;id++){
    const variants=states.map(s=>Math.floor(id/3**s)%3)
    const lines=states.map(s=>'Stage '+(s+1)+': '+layout[s].map(i=>
      letters[s][i]+' -> '+letters[s+1][maps[s][sources[s]][variants[s]][i]]).join(', '))
    for(const start of states){
      const text=chat('Follow the maps in stage number order.\n'+lines.join('\n')+'\nStart at '+letters[0][start]+'. Where do you end after stage 3? Answer only A, B or C.')
      const key=sha(text).slice(0,20)
      assert(!original.has(key))
      jobs.push([key,text])
      cases.push({b,sources,variants,start,key})
    }
  }
}
assert.equal(new Set(jobs.map(x=>x[0])).size,648)
fs.mkdirSync(dir+'holdout',{recursive:true})
save('holdout/student.in',encode(jobs.sort(([a],[b])=>a<b?-1:1)))
save('holdout/cases.json',JSON.stringify(cases))
console.log('648 new three-step prompts. No complete input repeated.')
