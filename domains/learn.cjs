'use strict'
const {ledger}=require('../trust/bank.cjs')
const {load,root}=require('./config.cjs')
const history=load('history')
const fs=require('node:fs')
for(const n of [4,16,64]){
  const banks=history.map(network=>{
    const bank=ledger()
    for(const [topic,events] of Object.entries(network)){
      for(const [i,{reports,outcome}] of events.slice(0,n).entries()){
        for(const [id,forecast] of Object.entries(reports)){
          const hit=Number(forecast===outcome)
          bank.record('domain.'+topic,id,i,hit,1-hit)
        }
      }
    }
    return bank.freeze()
  })
  fs.writeFileSync(root+'banks'+n+'.json',JSON.stringify(banks)+'\n')
}
