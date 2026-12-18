'use strict'
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {sha}=require('../retrieve/infer.cjs')
const entries=fs.readFileSync('build/retrieve/fields.in','utf8').trim().split('\n').map(JSON.parse)
assert.equal(entries.length,96)
fs.mkdirSync('build/beam',{recursive:true})
const rows=entries.map(([id,text])=>{
  assert.equal(sha(text),id)
  const words=text.match(/Options: (.*)\nDescription:/)[1].split(', ')
  assert.equal(new Set(words).size,16)
  return JSON.stringify([id,text,words])+'\n'
})
fs.writeFileSync('build/beam/fields.in',rows.join(''))
