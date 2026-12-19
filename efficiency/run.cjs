'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const {fixed,variable,worlds,histories}=require('./sim.cjs')
const {verify}=require('../recall/audit.cjs')
const {parallel}=require('../recall/parallel.cjs')
const names=['return','stay','partial','echo','quiet']
const policies={
  fixed16:fixed(16), fixed32:fixed(32), fixed64:fixed(64), fixed96:fixed(96), fixed128:fixed(128),
  adaptive:variable(32,96,512), spend:variable(32,96,16384), switch40:variable(40,40,512),
  cautious:variable(32,96,2048), switch96:variable(96,96,512)
}
function network(seed){
  assert(Number.isInteger(seed)&&seed>=190000&&seed<190128)
  const w=worlds(seed,names)
  const result={seed}, hash=createHash('sha256')
  for(const [id,p] of Object.entries(policies)){
    result[id]=histories(w,p,(source,path)=>{
      verify(source,p,path)
      const packed=Buffer.alloc(path.masks.length*4)
      path.masks.forEach((v,i)=>packed.writeUInt32LE(v,i*4))
      hash.update(path.choices).update(path.grades).update(path.bought).update(packed)
    })
  }
  result.trace=hash.digest('hex')
  return result
}
function finish(rows){
  assert.equal(rows.length,128)
  rows.forEach((r,i)=>assert.equal(r.seed,190000+i))
  fs.mkdirSync('build/efficiency',{recursive:true})
  fs.writeFileSync('build/efficiency/audit.json',JSON.stringify({policies,names,rows})+'\n')
  console.log('Verified 6,400 trajectories, peer budgets and paired prefixes.')
}
if(require.main===module) parallel(__filename,190000,128,network,finish)
module.exports={network,policies,names}
