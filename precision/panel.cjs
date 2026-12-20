'use strict'
// Prepare synthetic prompts separately from the answer key. Run from the experiment root.
const fs = require('node:fs')
const assert = require('node:assert/strict')
const prompt = require('../format.cjs')
const {sha}=require('../memory.cjs')
const scoring=require('./scoring_gen.cjs')
const data = require('../build/scale/build/data.json')
const queries = require('../build/queries.json')
const answers = require('../build/answers.json')
const jobs = [], labels = []
function add(panel,index,prefix,counts,meta){
  const history=[...prefix].map(k=>'ABC'[k]).join('')
  const variants = []
  for(let digits=0;digits<=5;digits++) {
    const q=prompt(history,counts,digits)
    if(!digits && panel==='game') assert.equal(sha(q),data[index].key)
    variants.push(q)
  }
  const best=counts.indexOf(Math.max(...counts))
  jobs.push(variants)
  labels.push({panel,index,counts,best,...meta})
}
for(let i=0;i<data.length;i++){
  const {prefix,room}=queries[i]
  const c=data[i].bySize[4096].counts
  add('game',i,prefix,c,{actual:answers[i].natural,room})
}
assert.equal(data.length,256)
// Arithmetic stress test only. At precisions below "needed", the top two values tie.
// Cycle over all six ordered leader/runner-up combinations for counterbalancing.
let i=0
for(let needed=0;needed<=5;needed++) for(let repeat=0;repeat<8;repeat++)
  for(let leader=0;leader<3;leader++) for(const shift of [1,2]) {
    const c=[4000000,4000000,4000000]
    const delta=10**scoring.stressDeltaExp(needed)
    c[leader]+=delta
    c[(leader+shift)%3]=2000000-delta
    add('stress',i,queries[(repeat*31+needed*41)%256].prefix,c,{needed})
    i++
  }
fs.mkdirSync('build/precision',{recursive:true})
for (const [file,rows] of Object.entries({jobs,labels})) {
  const text=JSON.stringify(rows)+'\n'
  fs.writeFileSync('build/precision/'+file+'.json',text)
  console.log(file,rows.length,sha(text))
}
