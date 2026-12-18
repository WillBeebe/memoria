'use strict'
const a=require('node:assert/strict')
const fs=require('node:fs')
const os=require('node:os')
const path=require('node:path')
const {execFileSync}=require('node:child_process')
const {reader,writer,publish}=require('./memory.cjs')
const root=fs.mkdtempSync(path.join(os.tmpdir(),'tell-share-'))
const agent=(op,args=[],input='')=>JSON.parse(execFileSync(process.execPath,['share.cjs',op,root,'test',...args],{input,encoding:'utf8'}))
const events=Array.from({length:12},()=>['CABAAB','B'])
const packet=agent('learn',[],JSON.stringify({id:'alice',events}))
const packet2=agent('learn',[],JSON.stringify({id:'bob',events}))
const packets=[packet,packet2].map(p=>JSON.stringify(p)).join('\n')
const current=agent('publish',['initial'],packets)
const cold=agent('predict',['AB'])
a.equal(current.version,cold.version)
a.equal(cold.writers,2)
a.match(cold.prompt,/A 0%, B 100%, C 0%/)
a.equal(agent('predict',['CC']).prompt,null)
a.deepEqual(cold.counts,[0,24,0])
a.equal(cold.prediction,'B')
a.equal(agent('predict',['AA']).prediction,null)
a.equal(cold.probabilities[1],25/27)
const pinned=reader(root,'test')
const makePacket=(id,k)=>{
  const w=writer('test',id)
  for(let i=0;i<12;i++)w.observe(0,1,k)
  return w.finish()
}
const later=['c','d','e'].map(id=>makePacket(id,0))
const v1=current.version
a.throws(()=>publish(root,'test',[...later,packet],v1),/duplicate/)
a.equal(reader(root,'test').version,v1)
for (const p of [{group:'other'}, {schema:'bad'}, {counts:Array(27).fill(0)}, {counts:[12]}, {counts:[-1,...Array(25).fill(0),13]}]){
  a.throws(()=>publish(root,'test',[{...later[0],...p}],v1))
  a.equal(reader(root,'test').version,v1)
}
const v2=publish(root,'test',later,v1)
a.equal(reader(root,'test').query(0,1).pick,0)
a.equal(pinned.query(0,1).pick,1)
a.equal(agent('predict',['AB',v1]).prediction,'B')
a.throws(()=>publish(root,'test',[makePacket('z',2)],v1),/stale/)
a.throws(()=>reader(root,'../test'))
a.throws(()=>reader(root,'test','../../test'))
a.throws(()=>reader(root,'test').query(0,3))
a.throws(()=>writer('test','x').finish(),/incomplete/)
a.throws(()=>writer('test','x').observe(0.3,1,0))
const lock=path.join(root,'test','.publishing')
fs.mkdirSync(lock)
a.throws(()=>publish(root,'test',[makePacket('y',1)],v2),/EEXIST/)
fs.rmdirSync(lock)
fs.appendFileSync(path.join(root,'test',v2+'.json'),' ')
a.throws(()=>reader(root,'test'),/corrupt/)
a.equal(reader(root,'test',v1).version,v1)
const g=require('./runtime/collective.cjs')()
a.equal(g.learn(0,2,1),1)
a.equal(g.merge(1),0)
g.freeze()
a.equal(g.learn(0,2,1),0)
a.equal(g.stage(0,1),0)
console.log('Verified cross-process publication, cold start, rollback, invalid data, duplicate and stale writes.')
const prompt=require('./format.cjs')
const fixed=agent('predict',['AB',v1,'--decimals','2'])
a.deepEqual(fixed.counts,cold.counts)
a.equal(fixed.version,v1)
a.equal(fixed.decimals,2)
a.match(fixed.prompt,/A 0.00%, B 100.00%, C 0.00%/)
a.equal(agent('predict',['AB',v1,'--decimals','auto']).decimals,0)
a.equal(agent('predict',['CC',v1,'--decimals','auto']).prompt,null)
a.equal(prompt('AB',[1,1,0],'auto'),null)
a.deepEqual(prompt.percentages([1,7,0],0),['13','88','0'])
a.deepEqual(prompt.percentages([1,2,0],5),['33.33333','66.66667','0.00000'])
for(const bad of [6,-1,1.5,NaN,'2']) a.throws(()=>prompt('AB',[1,2,0],bad))
for(const bad of [[1,2],[0.1,0,0],[12000000,0,1],[-1,2,3]]) a.throws(()=>prompt('AB',bad))
for(let d=0;d<=5;d++){
  const delta=10**(5-d)
  a.equal(prompt.precision([4000000,4000000+delta,2000000-delta],'auto'),d)
}
// Independent exact arithmetic oracle at the maximum bank size and near ties.
for(const n of [1,8,32,4999,10000000,11999999,12000000]){
  for(let k=0;k<=100;k++){
    const top=Math.floor(n*k/100), row=[top,Math.floor((n-top)/2),Math.ceil((n-top)/2)]
    let first=-1
    for(let d=0;d<=5;d++){
      const want=row.map(x=>Number((200n*BigInt(x)*10n**BigInt(d)+BigInt(n))/(2n*BigInt(n))))
      const got=prompt.percentages(row,d).map(x=>Number(x.replace('.','')))
      a.deepEqual(got,want)
      if(first<0 && want.filter(x=>x===Math.max(...want)).length===1) first=d
    }
    a.equal(prompt.precision(row,'auto'),first)
  }
}
console.log('Verified fixed and adaptive Fari precision against an integer oracle.')
