'use strict'
const fs=require('node:fs')
const {worlds,arms,environment,simulate}=require('./lab.cjs')
const {learn}=require('./bank.cjs')
const bank=learn(require('../build/budget/model.json'))
const keys=require('../build/curiosity/keys.json')
const replies=new Map(fs.readFileSync('curiosity/results/policy.jsonl','utf8').trim().split('\n')
  .map(line=>{const [id,,,answer]=JSON.parse(line);return [id,answer]}))
const votes={}
for(const [k,id] of Object.entries(keys)){
  const [a,b,age,r]=k.split('/')
  if(age==='-1')continue
  const label=[a,b,age].join('/'),answer=replies.get(id)
  if(answer!=='A'&&answer!=='B')throw Error('missing recorded reply')
  votes[label]=(votes[label]||0)+Number(answer==='BA'[r])/2
}
Object.freeze(votes)
const fd=fs.openSync('build/budget/eval.bin','w')
for(let i=0;i<256;i++){
  const env=environment('eval',i)
  for(const world of worlds)for(const [count,method] of arms)
    fs.writeFileSync(fd,simulate(env,world,method,count,bank,votes))
}
fs.closeSync(fd)
console.log('Held-out replay finished with frozen bank',bank.id)
