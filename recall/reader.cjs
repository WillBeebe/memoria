'use strict'
const links = require('../runtime/links.cjs')
const memory = require('../runtime/recall.cjs')
const {all,config,restore:checkSlow} = require('../links/reader.cjs')
const {pairs} = require('../links/world.cjs')
const {pop} = require('../links/simulate.cjs')
const vector = (n,read) => Array.from({length:n},(_,i)=>read(i))
const budgets = [0,32,128]
const valid = (v,n,test) => Array.isArray(v) && v.length===n && Array.from(v).every(test)
const bitset = n => Number.isInteger(n) && n>=0 && n<=all

// Group 32 independent sign bits into one word per domain. Each batch
// compares the same tasks for all pairs, never responses from the future.
function pack(words, peers, packed) {
  const stride = peers/32
  packed.fill(0)
  for (let k=0; k<28; k++) {
    const [i,j] = pairs[k]
    let n = peers
    for (let r=0; r<stride; r++) n -= pop(words[i*stride+r] ^ words[j*stride+r])
    packed[k>>2] |= n << ((k%4)*8)
  }
}

function reader({peers=0,high=128,gated=true,continuous=false}={}, saved) {
  if (!budgets.includes(peers) || !Number.isInteger(high) || high<5 || high>1e6 || typeof gated!=='boolean' || typeof continuous!=='boolean')
    throw Error('invalid recall policy')
  const base = links(), bank = memory(), packed = new Uint32Array(7)
  bank.init(peers)
  let pending = null, slow = 0, extra = 0, steps = 0
  if (saved) {
    const {prior,shared,run,strength,overlay,original} = saved
    const probability = x => Number.isFinite(x) && x>=1/24 && x<=23/24
    if (saved.version!==1 || original?.method!=='live' ||
        Object.keys(config).some(k=>config[k]!==original[k]) || !bitset(overlay) ||
        !valid(prior,8,probability) || !valid(shared,28,probability) ||
        !valid(run,28,x=>Number.isInteger(x) && x>=0 && x<=Math.min(original.steps,128)) ||
        !valid(strength,28,x=>Number.isFinite(x) && x>=1 && x<=4*high) ||
        strength.some((v,k)=>((overlay>>k)&1 ? v<4 : v>=high) || (!continuous && gated && run[k]<128 && v!==1)))
      throw Error('invalid memory snapshot')
    checkSlow(original)
    slow = original.mask
    steps = original.steps
    extra = overlay
    original.traces.forEach((v,i)=>base.loadLocal(i,v))
    original.scores.forEach((v,k)=>base.loadPair(k,v))
    base.loadLinks(slow)
    prior.forEach((p,i)=>bank.restoreSingle(i,p))
    shared.forEach((p,k)=>bank.restorePair(k,p,run[k],strength[k],extra>>k&1))
  }
  return Object.freeze({
    decide() {
      if (pending) throw Error('unresolved ticket')
      const mask = continuous ? (gated ? bank.veto(slow,extra) : extra) : slow | extra
      // Override the vote only. The slow graph never counts a recall as membership.
      if (mask!==slow) base.loadLinks(mask)
      const choices = base.decide(0)
      if (mask!==slow) base.loadLinks(slow)
      pending = Object.freeze({choices,links:mask,slow})
      return pending
    },
    resolve(ticket,grades,words) {
      if (!pending || ticket!==pending) throw Error('foreign or stale ticket')
      if (!Number.isInteger(grades) || grades<0 || grades>255) throw Error('invalid grade byte')
      if (peers) {
        if (!(words instanceof Uint32Array) || words.length!==peers/4) throw Error('wrong peer batch')
        pack(words,peers,packed)
        bank.counts(...packed)
      } else if (words!==undefined) throw Error('unexpected peers')
      extra = bank.update(ticket.choices,grades,slow,continuous ? 2 : Number(gated),high,peers)
      slow = base.resolve(grades,1,config.horizon,config.high,config.low)
      steps++
      pending = null
    },
    snapshot() {
      if (pending) throw Error('unresolved ticket')
      return {version:1,peers,high,gated,continuous,overlay:extra,
        original:{version:1,method:'live',...config,steps,mask:slow,
          traces:vector(8,base.localValue),scores:vector(28,base.pairValue)},
        prior:vector(8,bank.belief),shared:vector(28,bank.shared),
        run:vector(28,bank.streak),strength:vector(28,bank.evidence)}
    }
  })
}
function restore(saved) {
  if (!saved || !['peers','high','gated'].every(k=>Object.hasOwn(saved,k))) throw Error('invalid memory snapshot')
  return reader(saved,saved)
}
module.exports = {reader,restore,pack,budgets}
