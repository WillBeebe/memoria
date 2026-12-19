'use strict'
const assert=require('node:assert/strict')
const fs=require('node:fs')
const {createHash}=require('node:crypto')
const {parallel}=require('./parallel.cjs')
const {scenarios,endings}=require('./world.cjs')
const {simulate}=require('./simulate.cjs')
const {simulate:original}=require('../links/simulate.cjs')
const {config}=require('../links/reader.cjs')
const {measure}=require('./measures.cjs')
const {verify}=require('./audit.cjs')
const methods={original:null}
for(const peers of [0,32,128]) for(const gated of [true,false])
  methods[(gated?'memory':'any')+peers]={peers,gated,high:128}
methods.cautious={peers:128,gated:true,high:2048}

const vetoMethods={
  original:null,
  add:{peers:128,high:16384,gated:true},
  veto:{peers:128,high:16384,gated:true,continuous:true},
  fresh:{peers:128,high:16384,gated:false,continuous:true}
}
const follow=process.argv.includes('--veto')
const suite=follow?vetoMethods:methods, firstSeed=follow?170000:160000, size=follow?128:256
function network(seed,policies=suite) {
  assert(Number.isInteger(seed) && ((policies===methods && seed>=160000 && seed<160256) || (policies===vetoMethods && seed>=170000 && seed<170128)))
  const trace=createHash('sha256'), row={seed}, first={}
  for(const ending of endings){
    const w=scenarios(seed,ending)
    const baseline=original(w.potential,'live',config)
    const shift=w.periods[1].end
    const prefix=shift+(ending==='echo'?19:0)
    row[ending]={}
    for(const [name,policy] of Object.entries(policies)){
      const path=policy ? simulate(w,policy) : baseline
      verify(w,policy,path)
      if(ending==='return') first[name]=path
      else {
        for(const key of ['choices','grades','masks']){
          assert.deepEqual(path[key].subarray(0,prefix),first[name][key].subarray(0,prefix))
        }
        if(ending==='echo') {
          assert.equal(path.masks[prefix],first[name].masks[prefix])
          assert.equal(path.choices[prefix],first[name].choices[prefix])
        }
      }
      const bytes=Buffer.alloc(path.masks.length*4)
      path.masks.forEach((v,i)=>bytes.writeUInt32LE(v,i*4))
      trace.update(path.choices).update(path.grades).update(bytes)
      row[ending][name]=measure(w,path,baseline)
    }
  }
  row.trace=trace.digest('hex')
  return row
}
function finish(rows){
  assert.equal(rows.length,size)
  rows.forEach((r,i)=>assert.equal(r.seed,firstSeed+i))
  fs.mkdirSync('build/recall',{recursive:true})
  fs.writeFileSync(follow?'build/recall/veto-audit.json':'build/recall/audit.json',JSON.stringify({methods:suite,endings,rows})+'\n')
  console.log('Verified histories and matching prefixes across four endings for',size,'networks.')
}
if(require.main===module) parallel(__filename,firstSeed,size,network,finish)
module.exports={network,methods,vetoMethods}
