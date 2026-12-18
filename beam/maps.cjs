'use strict'
// Only after retrieval is sealed, feed anonymous maps to the arrow reader.
const fs=require('node:fs')
const read=f=>JSON.parse(fs.readFileSync('build/'+f+'.json'))
const {cards}=read('retrieve/library')
const results=read('beam/search')
const methods=['greedy','blank','fixed','twelve']
const turns=Object.values(results).flatMap(group=>methods.flatMap(m=>group[m].map(row=>row.path)))
turns.push(...read('beam/targets'))
fs.writeFileSync('build/beam/beam-maps.json',JSON.stringify(turns.map(path=>path.map(k=>cards[k].turn)))+'\n')
