'use strict'
const {parallel}=require('./parallel.cjs')
const {scenarios}=require('./world.cjs')
const {simulate}=require('./simulate.cjs')
const {measure}=require('./measures.cjs')
const {simulate:original}=require('../links/simulate.cjs')
const {config}=require('../links/reader.cjs')
const {budgets}=require('./reader.cjs')
const thresholds=[32,128,512,2048]
const cases=budgets.flatMap(peers=>thresholds.map(high=>({peers,high})))
function network(seed){
  const row={seed}
  for(const ending of ['return','stay','partial']){
    const w=scenarios(seed,ending), base=original(w.potential,'live',config)
    row[ending]=cases.map(p=>measure(w,simulate(w,p),base))
  }
  return row
}
function finish(rows){
  const grid=cases.map(({peers,high},i)=>{
    const get=ending=>rows.map(row=>row[ending][i])
    const main=get('return'), ds=main.flatMap(m=>m.delay)
    const sum=(arr,k)=>arr.reduce((n,m)=>n+m[k],0)
    const risk=ending=>{
      const arr=get(ending), n=sum(arr,'stale')
      return [sum(arr,'stale20')/n,sum(arr,'staleRounds')/(1000*n)]
    }
    const stay=risk('stay'),partial=risk('partial')
    return {peers,high,strict:sum(main,'strict'),total:sum(main,'possible'),
      onset:ds.reduce((n,d)=>n+(d===null?1000:d-63),0)/ds.length,stay,partial,
      eligible:Math.max(...stay,...partial)<=.05}
  })
  function best(withPeers){
    const sweep=thresholds.map(high=>{
      const group=grid.filter(r=>r.high===high && Boolean(r.peers)===withPeers)
      return {high,eligible:group.every(r=>r.eligible),strict:group.reduce((n,r)=>n+r.strict,0),
        onset:group.reduce((n,r)=>n+r.onset,0)}
    })
    return sweep.filter(r=>r.eligible).sort((a,b)=>b.strict-a.strict||a.onset-b.onset||a.high-b.high)[0]??sweep.at(-1)
  }
  console.log(JSON.stringify({grid,solo:best(false),peers:best(true)},null,2))
}
parallel(__filename,150000,32,network,finish)
