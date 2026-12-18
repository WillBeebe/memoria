'use strict'
// This stage runs after all the 8B choices have been recorded.
const assert=require('node:assert/strict')
const {dir,save,load,outputs,states,cell,top,rng,draw}=require('./design.cjs')
const machine=require('../runtime/route.cjs')
const {tables}=require('./library.cjs')
const maps=tables(dir)
const {local,cases}=load('index.json')
const readout=outputs('student')
const decisions=new Map(readout.rows.map(([k,,z])=>[k,top(z)]))
const votes=outputs('teacher')
const meta=load('manifest.json')
assert.equal(votes.output,meta.output)
assert.equal(votes.input,meta.input)
const truth=load('truth.json')
const sample=rng(1710351)
const predictions=cases.map(({b,h,choices,start})=>{
  const stored=machine(),reader=machine(),oracle=machine()
  let event=start
  for(const [j,v] of choices.entries()){
    const s=3-h+j
    for(const i of states){
      const at=cell(b,s,v,i)
      assert.equal(stored.put(s,i,maps[s][b][v][i]),1)
      assert.equal(reader.put(s,i,decisions.get(local[at])),1)
      assert.equal(oracle.put(s,i,truth[at]),1)
    }
    event=draw(sample,truth[cell(b,s,v,event)])
  }
  return [oracle.follow(start,h),stored.follow(start,h),reader.follow(start,h),event]
})
save('paths.json',JSON.stringify(predictions))
save('student-hashes.json',JSON.stringify({input:readout.input,output:readout.output}))
