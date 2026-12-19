'use strict'
const {worlds}=require('../efficiency/sim.cjs')
const {parallel}=require('../recall/parallel.cjs')
const {localHistories}=require('./sim.cjs')
const grid=[]
for (const low of [0,4,8]) for(const trigger of [2500,4000,5500])
  for(const opening of [256,1024]) grid.push({low,trigger,opening})
if(process.argv.includes('--star')){
  grid.length=0
  for(const low of [0,4,8]) for(const trigger of [4000,5500,7000])
    for(const opening of [512,2048]) grid.push({low,trigger,opening,star:true,hold:12})
}
if(process.argv.includes('--region')){
  grid.length=0
  for(const region of [1,2,3]) for(const low of [4,8,12]) for(const trigger of [4000,5500,7000])
    grid.push({low,trigger,opening:512,region,star:true,hold:4})
}
if(process.argv.includes('--support')){
  grid.length=0
  for(const region of [1,2,3]) for(const [low,trigger] of [[8,4100],[10,4400],[12,5000],[14,5800]])
    for(const discount of [32,96]) grid.push({low,trigger,opening:1024,region,star:true,hold:8,discount})
}
if(process.argv.includes('--pilot')){
  grid.length=0
  for(const region of [1,2]) for(const low of [8,12]) for(const trigger of [2600,3400,4200])
    for(const pilot of [32,64]) grid.push({low,trigger,opening:2048,region,star:true,hold:6,discount:256,pilot})
}
const names=['return','stay','partial','quiet']
function network(seed){
  const w=worlds(seed,names)
  return {seed,results:grid.map(cfg=>localHistories(w,cfg))}
}
function finish(rows){
  const result=grid.map((cfg,i)=>{
    const x=rows.map(r=>r.results[i])
    const sum=(e,k)=>x.reduce((a,b)=>a+b[e][k],0)
    const pooled=k=>names.slice(0,3).reduce((a,e)=>a+sum(e,k),0)/(3*10000*x.length)
    function time(e){
      const ds=x.flatMap(r=>r[e].delay.map(d=>d===null?1000:d-63)).sort((a,b)=>a-b)
      return (ds[ds.length>>1]+ds[(ds.length-1)>>1])/2
    }
    return {...cfg,calls:pooled('tasks'),signs:pooled('signs')/8,full:time('return'),quiet:time('quiet'),
      strict:sum('return','strict'),single:sum('quiet','strict'),
      stay:sum('stay','staleEver'),partial:sum('partial','staleEver'),other:sum('quiet','staleEver')}
  })
  console.log(JSON.stringify({n:rows.length,grid:result},null,2))
}
parallel(__filename,200000,24,network,finish)
