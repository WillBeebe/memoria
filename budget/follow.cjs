'use strict'
const fs=require('node:fs')
const {worlds,environment,simulate}=require('./lab.cjs')
const {learn}=require('./bank.cjs')
const bank=learn(require('../build/budget/model.json'))
const methods=['none','cycle','risk','rise','riskFlat','optional','sparse']
const fd=fs.openSync('build/budget/follow.bin','w')
for(let i=0;i<256;i++){
  const env=environment('follow',i)
  for(const world of worlds)for(const method of methods)
    fs.writeFileSync(fd,simulate(env,world,method,method==='none'?0:1,bank))
}
fs.closeSync(fd)
console.log('Follow-up replay finished with frozen bank',bank.id)
