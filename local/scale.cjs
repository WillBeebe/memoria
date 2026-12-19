'use strict'
const assert=require('node:assert/strict')
const {core}=require('./graph.cjs')
const {policy}=require('./reader.cjs')

function tree(n){
  const edges=[]
  for(let j=1;j<n;j++) edges.push([(j-1)>>1,j])
  // A cycle through the leaves adds cross-branch links while keeping degree <= 3.
  for(let j=n>>1;j<n-1;j++) edges.push([j,j+1])
  edges.push([n>>1,n-1])
  return edges
}
function experiment(n,cfg=policy){
  const edges=tree(n), m=edges.length
  const init=core(n,edges,cfg).checkpoint()
  // Structural fixture only. One mature edge is one unit short of calling
  // for corroboration. All other detectors start at zero.
  init.tick=256
  init.streak.fill(128)
  init.state[2]=2*(cfg.trigger-1)
  assert.deepEqual(edges[2],[1,3])
  const g=core(n,edges,cfg,init)
  const len=g.plan()
  assert(g.demand.every(q=>q===cfg.low))
  g.apply(new Uint8Array(n),new Uint32Array(len))
  g.plan()
  const elevated=[],links=[]
  let signs=0
  g.demand.forEach((q,i)=>{if(q>cfg.low) elevated.push(i);signs+=q})
  g.budget.forEach((q,k)=>{if(q>cfg.low) links.push(k)})
  assert.deepEqual(elevated,cfg.star?[0,1,3,4,7,8]:[1,3])
  assert.equal(links.length,cfg.star?5:1)
  assert.equal(signs-n*cfg.low,elevated.length*((cfg.pilot||cfg.peak)-cfg.low))
  const overhead=4+8*(cfg.low+cfg.peak+cfg.pilot+3)
  assert.equal(g.bytes,81*n+40*m+overhead)
  return {nodes:n,edges:m,bufferBytes:g.bytes,raisedNodes:elevated.length,
    raisedEdges:links.length,extraSigns:signs-n*cfg.low}
}
if(require.main===module) console.log(JSON.stringify([1023,16383,262143].map(n=>experiment(n)),null,2))
module.exports={tree,experiment}
