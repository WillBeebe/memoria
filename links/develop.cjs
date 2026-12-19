'use strict'
const {world} = require('./world.cjs')
const {simulate,pop} = require('./simulate.cjs')
const {Worker,isMainThread,parentPort,workerData} = require('node:worker_threads')

function evaluate(horizon) {
  const rows = [4,5,6].map(high => ({horizon,high,low:high-2,hits:0,falseLinks:0,unrelated:0}))
  for (let seed = 130000; seed < 130064; seed++) {
    const {potential,periods} = world(seed, 'reunion')
    for (const row of rows) {
      const {hits,masks} = simulate(potential,'live',row)
      row.hits += hits
      for (const {truth,end} of periods) {
        row.unrelated += (28 - pop(truth)) * 512
        for (let t = end - 512; t < end; t++) row.falseLinks += pop(masks[t] & ~truth)
      }
    }
  }
  return rows
}
if (isMainThread) {
  Promise.all([192,384,640].map(workerData => new Promise((resolve,reject) => {
    new Worker(__filename,{workerData}).once('message',resolve).once('error',reject)
  }))).then(results => {
    const grid = results.flat()
    const eligible = grid.filter(r => 20*r.falseLinks <= r.unrelated)
    const selected = eligible.length ? eligible.sort((a,b)=>b.hits-a.hits)[0]
      : grid.slice().sort((a,b)=>a.falseLinks-b.falseLinks)[0]
    console.log(JSON.stringify({grid,selected},null,2))
  })
} else parentPort.postMessage(evaluate(workerData))
