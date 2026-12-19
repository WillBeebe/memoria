'use strict'
const game = require('../runtime/links.cjs')
const methods = Object.freeze(['live', 'isolated', 'pool', 'frozen'])
const config = Object.freeze({horizon:384, high:5, low:3})
const all = (1 << 28) - 1

// Bit i is domain i. A ticket binds the sealed choices to one resolution.
// The caller never passes a matrix of possible grades or a grouping.
function reader(method = 'live', { horizon, high, low } = config, saved = null) {
  if (!methods.includes(method) || ![horizon, high, low].every(Number.isSafeInteger)
      || horizon < 1 || horizon > 1024 || low < 0 || low >= high || high > 55)
    throw Error('invalid policy')
  const g = game(), pool = Number(method === 'pool')
  let rounds = 0, links = 0, pending = null
  if (saved !== null) {
    const {version, steps, mask, traces, scores} = saved
    const valid = (a,n,max) => Array.isArray(a) && a.length === n &&
      Array.from(a).every(x=>Number.isInteger(x) && Math.abs(x) <= max)
    if (version !== 1 || saved.method !== method || saved.horizon !== horizon ||
        saved.high !== high || saved.low !== low || !Number.isSafeInteger(steps) || steps < 0 ||
        !Number.isInteger(mask) || mask < 0 || mask > all ||
        !valid(traces,8,275) || !valid(scores,28,55*1024) ||
        scores.some((s,k) => (mask >> k & 1) ? s < low*1024 : s > high*1024) ||
        ((pool || method === 'isolated') && (mask || scores.some(Boolean))) ||
        (!steps && (mask || scores.some(Boolean) || traces.some(Boolean)))) throw Error('invalid snapshot')
    traces.forEach((x,i)=>g.loadLocal(i,x))
    scores.forEach((s,k)=>g.loadPair(k,s))
    g.loadLinks(mask)
    links = mask
    rounds = steps
  }
  return Object.freeze({
    snapshot() {
      if (pending) throw Error('resolve the active ticket')
      return {version:1, method, horizon, high, low, steps:rounds, mask:links,
        traces:Array.from({length:8},(_,i)=>g.localValue(i)),
        scores:Array.from({length:28},(_,k)=>g.pairValue(k))}
    },
    decide() {
      if (pending) throw Error('resolve the active ticket')
      pending = Object.freeze({ choices: g.decide(pool), links: pool ? all : links })
      return pending
    },
    resolve(ticket, grades) {
      if (!pending || pending !== ticket) throw Error('stale or foreign ticket')
      if (!Number.isInteger(grades) || grades < 0 || grades > 255) throw Error('expected eight binary grades')
      const learn = method === 'live' || (method === 'frozen' && rounds < 2000)
      links = g.resolve(grades, Number(learn), horizon, high, low)
      rounds++
      pending = null
    }
  })
}
function restore(saved) {
  if (!saved || !methods.includes(saved.method)) throw Error('invalid snapshot')
  return reader(saved.method, saved, saved)
}
module.exports = { reader, restore, methods, all, config }
