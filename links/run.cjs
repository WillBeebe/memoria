'use strict'
const fs = require('node:fs')
const assert = require('node:assert/strict')
const {createHash} = require('node:crypto')
const {availableParallelism} = require('node:os')
const {Worker,workerData,isMainThread,parentPort} = require('node:worker_threads')
const {world,panels,rounds} = require('./world.cjs')
const {methods,config} = require('./reader.cjs')
const {simulate,pop} = require('./simulate.cjs')
const {counts,reunion} = require('./measures.cjs')
const {audit} = require('./audit.cjs')

function network(seed) {
  assert(Number.isInteger(seed) && seed >= 140000 && seed < 140256)
  const row = {seed}, trace = createHash('sha256')
  for (const panel of panels) {
    const w = world(seed,panel)
    const {periods,potential} = w
    const r = row[panel] = {hits:{}}
    if (panel === 'reunion') {
      r.middle = {}
      r.bounds = periods.map(p=>p.end)
    }
    let live
    for (const method of methods) {
      const path = simulate(potential,method,config)
      audit(potential,method,config,path)
      const {hits,choices,grades,masks} = path
      const packed = Buffer.alloc(rounds*4)
      for (let t = 0; t < rounds; t++) packed.writeUInt32LE(masks[t],4*t)
      trace.update(choices).update(grades).update(packed)
      r.hits[method] = hits
      if (method === 'live') {
        live = path
        r.graph = counts(masks, periods, false)
        if (panel !== 'rapid') r.tail = counts(masks, periods, true)
        if (panel === 'reunion') Object.assign(r, reunion(w, masks))
      }
      if (method === 'frozen') {
        for (const key of ['choices','grades','masks'])
          assert.deepEqual(path[key].subarray(0,2001), live[key].subarray(0,2001))
      }
      if (panel === 'reunion') {
        const {start,end} = periods[1]
        r.middle[method] = grades.subarray(start,end).reduce((n,g)=>n+pop(g),0)
      }
    }
  }
  row.trace = trace.digest('hex')
  return row
}
async function main() {
  const jobs = Math.min(5,availableParallelism())
  const groups = await Promise.all(Array.from({length:jobs},(_,id) => new Promise((resolve,reject) => {
    const w = new Worker(__filename, {workerData:{jobs,id}})
    w.once('message',resolve).once('error',reject)
    w.once('exit',code=>{ if (code) reject(Error('worker exit '+code)) })
  })))
  const networks = groups.flat().sort((a,b)=>a.seed-b.seed)
  assert.equal(networks.length,256)
  networks.forEach((r,i)=>assert.equal(r.seed,140000+i))
  fs.mkdirSync('build/links',{recursive:true})
  fs.writeFileSync('build/links/audit.json',JSON.stringify({config,panels,methods,rounds,networks})+'\n')
  console.log('Verified all choices, selected grades and graphs across 4,096 histories.')
}
if (require.main === module) {
  if (isMainThread) main().catch(e=>{console.error(e);process.exitCode=1})
  else {
    const rows = []
    for (let i = workerData.id; i < 256; i += workerData.jobs) rows.push(network(140000+i))
    parentPort.postMessage(rows)
  }
}
module.exports = {network,config}
