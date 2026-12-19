'use strict'
const {world,random,pairs,rounds} = require('../links/world.cjs')
const endings = ['return','stay','partial','echo']

// Draw eight independent 35% errors with a single uniform draw from
// their 256-outcome distribution. Each byte covers eight distinct tasks.
const cumulative = []
let total = 0
for (let i=0; i<256; i++) {
  let p = 1
  for (let j=0; j<8; j++) p *= (i>>j&1) ? .35 : .65
  cumulative.push(total+=p)
}
function errors(draw) {
  const p = draw(4294967296)/4294967296
  let lo=0, hi=255
  while (lo<hi) {
    const mid=(lo+hi)>>1
    if (p<cumulative[mid]) hi=mid
    else lo=mid+1
  }
  return lo
}
function scenarios(seed,ending) {
  const w = world(seed,'reunion',ending)
  const draw = random(seed ^ 0x1ce0439d)
  const signals = new Uint32Array(rounds*32), small = new Uint32Array(rounds*8)
  const latent = new Uint32Array(8)
  for (const {start,end,truth} of w.periods) {
    const group = Array.from({length:8},(_,i)=>i)
    pairs.forEach(([i,j],k)=>{ if ((truth>>k)&1) group[j]=group[i] })
    for (let t=start; t<end; t++) for (let lane=0; lane<4; lane++) {
      for (let g=0; g<8; g++) latent[g]=draw(4294967296)
      for (let i=0; i<8; i++) {
        const noise = errors(draw) | errors(draw)<<8 | errors(draw)<<16 | errors(draw)<<24
        const bits = latent[group[i]] ^ noise
        signals[t*32+i*4+lane]=bits
        if (!lane) small[t*8+i]=bits
      }
    }
  }
  return {...w, signals:{32:small,128:signals}}
}
module.exports = {scenarios,endings}
