'use strict'
const {core,options}=require('./graph.cjs')

const policy=options({low:10,trigger:4200,opening:2048,region:1,pilot:32,star:true,hold:6,discount:256})
// Public interface. The internal arrays and outstanding decision are never
// borrowed from the caller, including after restoring a checkpoint.
function reader(n,edges,cfg=policy,saved){
  if(!Array.isArray(edges)) throw Error('expected an undirected edge list')
  const g=core(n,edges,cfg,saved)
  let pending=null
  return Object.freeze({
    bufferBytes:g.bytes,
    decide(){
      if(pending) throw Error('resolve the outstanding ticket')
      const words=g.plan()
      pending=Object.freeze({choices:g.pick.slice(),links:g.linked.slice(),
        requested:g.budget.slice(),counts:g.demand.slice(),offsets:g.offsets.slice(),words})
      return pending
    },
    resolve(ticket,grades,signs){
      if(!pending||ticket!==pending) throw Error('stale or foreign ticket')
      if(!(grades instanceof Uint8Array)||grades.length!==n||grades.some(x=>x>1))
        throw Error('expected a selected grade per node')
      if(!(signs instanceof Uint32Array)||signs.length!==g.offsets[n]) throw Error('wrong sign batch')
      for(let i=0;i<n;i++){
        const tail=g.demand[i]%32
        if(tail && signs[g.offsets[i+1]-1]>>>tail) throw Error('unrequested signs in padding')
      }
      g.apply(grades,signs)
      pending=null
    },
    snapshot(){
      if(pending) throw Error('resolve the outstanding ticket')
      return {version:1,n,edges:Array.from({length:g.m},(_,k)=>[g.left[k],g.right[k]]),
        policy:g.cfg,state:g.checkpoint()}
    }
  })
}
function restore(s){
  if(s?.version!==1||!s.state||!s.policy||Object.keys(policy).some(k=>!Object.hasOwn(s.policy,k)))
    throw Error('invalid graph snapshot')
  return reader(s.n,s.edges,s.policy,s.state)
}
module.exports={reader,restore,policy}
