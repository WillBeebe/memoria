// Paired training only. Each continuation gets its own selected outcomes.
'use strict'
const fs=require('node:fs')
const {world}=require('./world.cjs')
const {simulate}=require('../targeting/simulate.cjs')
const {leader,forecast}=require('../intrinsic/forecast.cjs')
const make=require('../runtime/adapt.cjs')
const pop=Array.from({length:256},(_,i)=>i.toString(2).split('1').length-1)
function collect(env,log,model){
  const f=make(),alarm=require('../runtime/renewal.cjs')()
  const seen=Array(32).fill(0),hits=Array(32).fill(0)
  const bits=Array.from({length:8},()=>[0,0,0,0]),last=bits.map(r=>r.slice())
  for(let t=0;t<10064;t++){
    if(t>=160&&(t-160)%64===0&&t+384<=10064){
      for(let d=0;d<8;d++)if(!alarm.remaining(d)&&alarm.ready(d)<=t){
        const a=leader(bits[d])
        let stay
        const run=j=>forecast(env,'history',d,t,bits[d],last[d],alarm.debt(d),j,384)
        for(let j=0;j<4;j++){
          const id=d*4+j,age=t-last[d][j]
          if(j===a||age<32)continue
          const k=f.cell(id,d*4+a,hits[id],seen[id],pop[bits[d][j]],age)
          if(stay===undefined)stay=run(-1)
          const gain=run(j)-stay,row=model.cells[k]
          row[0]++
          row[1]+=gain
          row[2]+=gain*gain
        }
      }
    }
    for(let d=0;d<8;d++){
      const b=log[8*t+d],s=b&3,id=4*d+s,h=b>>2&1
      bits[d][s]=(bits[d][s]*2+h)&255
      last[d][s]=t
      hits[id]+=h
      const pulse=f.observe(id,++seen[id],h)
      if(pulse>=0)model.events[pulse]++
      if(t>=160)alarm.grade(d,t,b>>3,h)
    }
  }
}
function fit(){
  const bank={kind:'memoria-adapt-v1'}
  for(const path of ['R','U']){
    const model=bank[path]={cells:Array.from({length:120},()=>[0,0,0]),events:Array(12).fill(0)}
    for(let i=80000;i<80256;i++){
      const env=world(i,path)
      collect(env,simulate(env,path,'lifelong'),model)
    }
    console.log(path,model.cells.reduce((s,r)=>s+r[0],0),'paired forecasts, events',model.events)
  }
  fs.mkdirSync('build/adaptive',{recursive:true})
  fs.writeFileSync('build/adaptive/model.json',JSON.stringify(bank)+'\n')
}
if(require.main===module)fit()
