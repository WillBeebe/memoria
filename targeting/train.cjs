// Only this offline fit and the retrospective audit use simulation labels.
'use strict'
const fs=require('node:fs')
const {environment}=require('../renewal/run.cjs')
const {scenario}=require('../renewal/audit.cjs')
const {simulate}=require('./simulate.cjs')
const make=require('../runtime/rank.cjs')
const pop=Array.from({length:256},(_,n)=>n.toString(2).split('1').length-1)
function collect(log,{events,roles},cells){
  const f=make(),bits=new Uint8Array(32),seen=new Int32Array(32),last=new Int32Array(32)
  let event=0
  for(let t=0;t<10064;t++){
    if(event<events.length&&events[event].t===t)event++
    if(t>=160&&t%8===0&&f.active()){
      for(let d=0;d<8;d++){
        const base=4*d
        let leader=base
        for(let j=base+1;j<base+4;j++)if(pop[bits[j]]>pop[bits[leader]])leader=j
        for(let id=base;id<base+4;id++){
          const age=t-last[id]
          if(id===leader||age<32)continue
          const row=cells[f.cell(id,seen[id],pop[bits[id]],age)]
          row[0]++
          if(event&&events[event-1].state[d]&&roles[id]===3)row[1]++
        }
      }
    }
    for(let d=0;d<8;d++){
      const b=log[t*8+d],id=4*d+(b&3),hit=b>>2&1
      bits[id]=bits[id]*2+hit
      last[id]=t
      f.observe(id,++seen[id],hit)
    }
  }
}
if(require.main===module){
  const cells=Array.from({length:108},()=>[0,0])
  for(let i=40000;i<40256;i++)
    collect(simulate(environment(i),'silent','lifelong'),scenario(i),cells)
  fs.mkdirSync('build/targeting',{recursive:true})
  fs.writeFileSync('build/targeting/model.json',JSON.stringify({kind:'memoria-rank-v1',cells})+'\n')
  console.log('Fitted 108 cells on 256 simulated networks. [Examples, active positives]',
    cells.reduce(([n,h],[a,b])=>[n+a,h+b],[0,0]))
}
module.exports={collect}
