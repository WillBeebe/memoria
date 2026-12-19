'use strict'
const {pop} = require('./simulate.cjs')
const {all} = require('./reader.cjs')

function counts(masks, periods, tail) {
  let tp = 0, fp = 0, positive = 0, total = 0
  for (const {start,end,truth} of periods) {
    const begin = tail ? end-512 : start
    for (let t = begin; t < end; t++) {
      tp += pop(masks[t] & truth)
      fp += pop(masks[t] & ~truth)
    }
    positive += (end-begin)*pop(truth)
    total += (end-begin)*28
  }
  return {tp,fp,positive,total}
}
function stable(masks,end,on) {
  let kept = all
  for (let t = end-64; t < end; t++) kept &= on ? masks[t] : ~masks[t]
  return kept
}
// The first decision at the boundary still uses the pre-change graph.
function lag(masks, before, after, on) {
  const changed = on ? after.truth & ~before.truth : before.truth & ~after.truth
  const eligible = changed & stable(masks, before.end, !on)
  const delays = []
  for (let k = 0; k < 28; k++) if (eligible >> k & 1) {
    let streak = 0, delay = null
    for (let d = 1; d <= 1000; d++) {
      streak = Boolean(masks[after.start+d-1] & (1 << k)) === on ? streak + 1 : 0
      if (streak === 64) { delay = d; break }
    }
    delays.push(delay)
  }
  return {possible:pop(changed), delays}
}
function reunion({periods,canonical}, masks) {
  const [first,middle,last] = periods
  const lost = first.truth & ~middle.truth
  const found = lost & stable(masks,first.end,true)
  const dropped = found & stable(masks,middle.end,false)
  const regained = dropped & stable(masks,last.end,true)
  const late = periods.map(({end}) => canonical.map(bit => {
    let n = 0
    for (let t = end-512; t < end; t++) if (masks[t] & bit) n++
    return n
  }))
  return {
    late,
    trip:[lost,found,dropped,regained].map(pop),
    switches: [first,middle].map((before,i) => ({
      join:lag(masks,before,periods[i+1],true),
      cut:lag(masks,before,periods[i+1],false)
    }))
  }
}
module.exports = { counts, stable, lag, reunion }
