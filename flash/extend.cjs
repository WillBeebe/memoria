'use strict'
// Extend only short-budget answers that reached the token limit.
const fs=require('node:fs')
const dir='build/flash/'
const rows=file=>fs.readFileSync(file,'utf8').trimEnd().split('\n').map(JSON.parse)
const full=rows(dir+'local.in')
const limited=new Set(rows('flash/results/qwen.jsonl').filter(row=>row[2].length===20).map(r=>r[0]))
const jobs=full.filter(([id])=>limited.has(id))
fs.writeFileSync(dir+'extend.in',jobs.map(r=>JSON.stringify(r)+'\n').join(''))
