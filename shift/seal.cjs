'use strict'
// No answers or role assignments in this process.
const {load,save,replies}=require('./common.cjs')
const pick=replies('pick')
const selections=load('requests').map(world=>Object.fromEntries(
  Object.entries(world).map(([phase,ticks])=>[phase,ticks.map(rows=>rows.map(row=>({
    ...row.bank,window:row.window?pick(row.window):null,lifetime:row.lifetime?pick(row.lifetime):null
  })))])))
save('selections',selections)
