'use strict'
// Post-evaluation diagnostic. The frozen no-neighbor arm never exceeded
// 32 because the short pressure range ended at the pilot boundary.
const assert=require('node:assert/strict')
const {network,names,policies}=require('./run.cjs')
const {options}=require('./graph.cjs')
const {parallel}=require('../recall/parallel.cjs')
const cfg=options({...policies.direct,region:1})
function run(seed){return network(seed,undefined,{matched:cfg}).matched}
function finish(rows){
  assert.equal(rows.length,128)
  const summary={cfg,networks:rows.length}
  for(const name of names){
    const group=rows.map(r=>r[name]), total=key=>group.reduce((s,x)=>s+x[key],0)
    const d=group.flatMap(r=>r.delay||[]).map(x=>x===null?1000:x-63).sort((a,b)=>a-b)
    const mid=d.length>>1
    summary[name]={max:Math.max(...group.map(x=>x.max)),mean:total('tasks')/1280000,
      median:d.length?(d[mid]+d[(d.length-1)>>1])/2:null,
      strict:total('strict'),possible:total('possible'),stale:total('stale'),staleEver:total('staleEver')}
    assert.equal(summary[name].max,128)
  }
  summary.cost=names.slice(0,3).reduce((s,k)=>s+summary[k].mean,0)/3
  console.log(JSON.stringify(summary,null,2))
}
if(require.main===module) parallel(__filename,210000,128,run,finish)
module.exports={cfg}
