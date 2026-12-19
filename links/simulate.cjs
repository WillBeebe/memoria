'use strict'
const {reader} = require('./reader.cjs')
const pop = n => {
  n -= n >>> 1 & 0x55555555
  n = (n & 0x33333333) + (n >>> 2 & 0x33333333)
  return ((n + (n >>> 4) & 0x0f0f0f0f) * 0x01010101) >>> 24
}
function simulate([a,b], method, config) {
  const r = reader(method, config)
  const choices = new Uint8Array(a.length), grades = new Uint8Array(a.length)
  const masks = new Uint32Array(a.length)
  let hits = 0
  for (let t = 0; t < a.length; t++) {
    const ticket = r.decide()
    choices[t] = ticket.choices
    masks[t] = ticket.links
    grades[t] = (a[t] & ~choices[t]) | (b[t] & choices[t])
    r.resolve(ticket, grades[t])
    hits += pop(grades[t])
  }
  return { choices, grades, masks, hits }
}
module.exports = { simulate, pop }
