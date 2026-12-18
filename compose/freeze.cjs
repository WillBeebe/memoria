'use strict'
// No training labels, test questions or truth file are opened here.
const fs=require('node:fs')
const {save,states,outputs,top,dir}=require('./design.cjs')
const {sha,snapshot}=require('../handoff/reader.cjs')
const machine=require('../runtime/votes.cjs')
const {rows,input,output}=outputs('teacher')
const banks=states.map(()=>machine())
if(rows.length!==3456)throw Error('incomplete teacher')
for(const [key,,z] of rows){
  const row=Math.floor(Number(key.slice(1))/8)
  const b=Math.floor(row/27), s=Math.floor(row/9)%3
  if(banks[s].add(9*b+row%9,top(z),1)!==1)throw Error('bad vote')
}
const snapshots=banks.map((bank,stage)=>{
  bank.freeze()
  const bytes=snapshot(bank,sha([input,output,stage].join('/')))
  const file='stage-'+(stage+1)+'.json'
  save(file,bytes)
  return {file,digest:sha(bytes),bytes:bytes.length}
})
save('manifest.json',JSON.stringify({input,output,snapshots},null,2)+'\n')
console.log('Frozen',snapshots.length,'banks from',rows.length,'local forecasts')
