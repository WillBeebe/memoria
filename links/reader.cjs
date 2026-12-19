'use strict'
const game = require('../runtime/links.cjs')
const methods = Object.freeze(['live', 'isolated', 'pool', 'frozen'])
const all = (1 << 28) - 1

// Bit i is domain i. A ticket binds the sealed choices to one resolution.
// The caller never passes a matrix of possible grades or a grouping.
function reader(method, { horizon, high, low }) {
  if (!methods.includes(method) || ![horizon, high, low].every(Number.isSafeInteger)
      || horizon < 1 || horizon > 1024 || low < 0 || low >= high || high > 55)
    throw Error('invalid policy')
  const g = game(), pool = Number(method === 'pool')
  let rounds = 0, links = 0, pending = null
  return Object.freeze({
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
module.exports = { reader, methods, all }
