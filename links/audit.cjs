'use strict'
const assert = require('node:assert/strict')

// Reconstruct the Fari path with plain arrays, no runtime calls or hidden
// states. Potential grades are used only to verify the selected observation.
function audit(potential, method, config, { choices, grades, masks, hits }, slow = masks) {
  const x = new Int32Array(8), change = new Int32Array(8), score = new Int32Array(28)
  let graph = method === 'pool' ? 0xfffffff : 0, wins = 0
  for (let t = 0; t < potential[0].length; t++) {
    if (slow[t] !== graph) throw Error('link mismatch at ' + t)
    for (let i = 0; i < 8; i++) {
      let sum = x[i]
      if (masks[t]) for (let j = 0; j < 8; j++) {
        if (i === j) continue
        const a = Math.min(i,j), b = Math.max(i,j)
        if (masks[t] >> (a*(15-a)/2 + b-a-1) & 1) sum += x[j]
      }
      const pick = Number(sum > 0)
      const hit = potential[pick][t] >> i & 1
      if (pick !== (choices[t] >> i & 1) || hit !== (grades[t] >> i & 1))
        throw Error('decision or selected grade mismatch at ' + t)
      wins += hit
      change[i] = pick ? (hit ? 45 : -55) : (hit ? -45 : 55)
    }
    if (method === 'live' || (method === 'frozen' && t < 2000)) {
      let k = 0
      for (let i = 0; i < 7; i++) for (let j = i+1; j < 8; j++, k++) {
        const reward = (Math.sign(x[i])*change[j] + Math.sign(x[j])*change[i])/2
        score[k] = Math.round(((config.horizon-1)*score[k] + 1024*reward)/config.horizon)
        if (score[k]/1024 > config.high) graph |= 1 << k
        if (score[k]/1024 < config.low) graph &= ~(1 << k)
      }
    }
    for (let i = 0; i < 8; i++) x[i] = Math.round(0.8*x[i]) + change[i]
  }
  assert.equal(wins, hits)
}
module.exports = { audit }
