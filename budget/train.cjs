'use strict'
const fs=require('node:fs')
const {worlds,environment,simulate}=require('./lab.cjs')
const {learn}=require('./bank.cjs')
const model={kind:'memoria-budget-v1',cells:Array.from({length:72},()=>[[0,0,0],[0,0,0]])}
fs.mkdirSync('build/budget',{recursive:true})
const fd=fs.openSync('build/budget/train.bin','w')
for(let i=0;i<2048;i++){
  const log=simulate(environment('learn',i),worlds[i%4],'random',1,null,null,model.cells)
  fs.writeFileSync(fd,log)
}
fs.closeSync(fd)
fs.writeFileSync('build/budget/model.json',JSON.stringify(model)+'\n')
console.log('Fitted budget on 2,048 networks',learn(model).id)
