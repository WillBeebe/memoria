'use strict'
const {parallel}=require('../recall/parallel.cjs')
const {variable,worlds,histories}=require('./sim.cjs')
const policies=[]
for(const low of [8,16,32]) for(const peak of [64,96]) for(const opening of [128,512,2048])
  policies.push(variable(low,peak,opening))
const names=['return','stay','partial']
function network(seed){
  const w=worlds(seed,names)
  return {seed,results:policies.map(p=>histories(w,p))}
}
function finish(rows){
  const grid=policies.map(({peers,burst},i)=>{
    const xs=rows.map(r=>r.results[i])
    const sum=(e,k)=>xs.reduce((n,x)=>n+x[e][k],0)
    const ds=xs.flatMap(x=>x.return.delay.map(d=>d===null?1000:d-63)).sort((a,b)=>a-b)
    const median=(ds[(ds.length-1)>>1]+ds[ds.length>>1])/2
    const tasks=names.reduce((n,e)=>n+sum(e,'tasks'),0)
    const strict=sum('return','strict'), stay=sum('stay','staleEver'), partial=sum('partial','staleEver')
    const safe=stay*20<=8*rows.length && partial*20<=3*rows.length
    return {peers,...burst,tasks,mean:tasks/(3*10000*rows.length),median,strict,stay,partial,safe,
      pass:safe && 2*strict>=8*rows.length && median<=20}
  })
  const viable=grid.filter(r=>r.pass), selected=viable.length ?
    viable.sort((a,b)=>a.tasks-b.tasks)[0] :
    grid.slice().sort((a,b)=>Number(b.safe)-Number(a.safe)||b.strict-a.strict)[0]
  console.log(JSON.stringify({networks:rows.length,grid,selected},null,2))
}
parallel(__filename,180000,24,network,finish)
