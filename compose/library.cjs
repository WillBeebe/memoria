'use strict'
const fs=require('node:fs')
const {open}=require('../handoff/reader.cjs')
const {states}=require('./design.cjs')
function tables(folder){
  const meta=JSON.parse(fs.readFileSync(folder+'manifest.json'))
  return states.map(s=>{
    const {file,digest}=meta.snapshots[s]
    if(file!=='stage-'+(s+1)+'.json')throw Error('invalid stage')
    const bank=open(fs.readFileSync(folder+file),digest)
    return Array.from({length:16},(_,b)=>states.map(v=>states.map(i=>{
      const out=bank.read(b,'ABC'[v]+'ABC'[i],[0,0,0])
      if(out.votes.reduce((a,b)=>a+b,0)!==8)throw Error('incomplete context')
      return 'ABC'.indexOf(out.prediction)
    })))
  })
}
module.exports={tables}
