'use strict'
const {reader} = require('./reader.cjs')
const {rounds} = require('../links/world.cjs')
const {pop} = require('../links/simulate.cjs')

function simulate({potential:[a,b],signals},policy) {
  const r=reader(policy), stride=policy.peers/4, signs=signals[policy.peers]
  const masks=new Uint32Array(rounds), slow=new Uint32Array(rounds)
  const choices=new Uint8Array(rounds), grades=new Uint8Array(rounds)
  let hits=0
  for (let t=0;t<rounds;t++) {
    const ticket=r.decide()
    choices[t]=ticket.choices
    masks[t]=ticket.links
    slow[t]=ticket.slow
    grades[t]=(a[t]&~choices[t]) | (b[t]&choices[t])
    hits+=pop(grades[t])
    r.resolve(ticket,grades[t],stride ? signs.subarray(t*stride,(t+1)*stride) : undefined)
  }
  return {choices,grades,masks,slow,hits}
}
module.exports={simulate}
