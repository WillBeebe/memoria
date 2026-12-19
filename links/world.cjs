'use strict'
const panels = ['reunion', 'independent', 'common', 'rapid']
const rounds = 10000
const pairs = []
for (let i = 0; i < 8; i++) for (let j = i + 1; j < 8; j++) pairs.push([i, j])

// Mulberry32 with separate streams for schedules, regimes and grade coins.
function random(seed) {
  let s = seed | 0
  return n => {
    s = (s + 0x6D2B79F5) | 0
    let z = Math.imul(s ^ s >>> 15, 1 | s)
    z ^= z + Math.imul(z ^ z >>> 7, 61 | z)
    return Math.floor(((z ^ z >>> 14) >>> 0) / 4294967296 * n)
  }
}
function shuffle(draw) {
  const ids = [0,1,2,3,4,5,6,7]
  for (let i = 7; i > 0; i--) {
    const j = draw(i + 1)
    ;[ids[i], ids[j]] = [ids[j], ids[i]]
  }
  return ids
}
function world(seed, panel, ending = 'return') {
  if (ending !== 'return' && (panel !== 'reunion' || !['stay','partial','echo','quiet','isolated','apart'].includes(ending)))
    throw Error('unknown ending')
  if (!panels.includes(panel)) throw Error('unknown panel')
  const schedule = random(seed), latent = random(seed ^ 0x645abb33), coin = random(seed ^ 0xad2087f3)
  const ids = shuffle(schedule) // public index -> hidden letter
  const canonical = pairs.map(([i,j]) => 1 << pairs.findIndex(([a,b]) =>
    (ids[a] === i && ids[b] === j) || (ids[a] === j && ids[b] === i)))
  const periods = []
  const potential = [new Uint8Array(rounds), new Uint8Array(rounds)]
  function through(end, groups, previous) {
    const start = periods.at(-1)?.end ?? 0
    const truth = pairs.reduce((m,[i,j],k) => m | ((groups[i] === groups[j]) << k), 0)
    periods.push({start, end, truth})
    const bits = previous ?? Array.from({length:8}, () => latent(2))
    for (let t = start; t < end; t++) {
      if (previous || t > start) for (let g = 0; g < 8; g++) if (!latent(24)) bits[g] ^= 1
      for (let i = 0; i < 8; i++) {
        const best = bits[groups[i]]
        for (let r = 0; r < 2; r++) if (coin(100) < (r === best ? 70 : 40)) potential[r][t] |= 1 << i
      }
    }
    return bits
  }
  if (panel === 'reunion') {
    const original = ids.map(i => [0,0,0,0,1,1,1,2][i])
    through(3100 + schedule(401), original)
    const changed = ids.map(i => [0,0,1,2,0,1,2,2][i])
    const shift = 6400 + schedule(401)
    if (ending==='isolated' || ending==='apart') {
      const middle=ids.map(i=>[0,0,1,2,0,3,4,4][i])
      const bits=through(shift,middle)
      const i=ids.indexOf(2), j=ids.indexOf(3)
      if (ending==='isolated') middle[Math.max(i,j)]=middle[Math.min(i,j)]
      through(rounds,middle,bits)
      return {potential,periods,canonical}
    }
    through(shift, changed)
    if (ending === 'echo') through(shift + 19, original)
    if (ending === 'quiet') through(rounds, ids.map(i => [0,0,1,1,0,2,3,3][i]))
    else if (ending === 'partial') through(rounds, ids.map(i => i < 4 ? 0 : i))
    else through(rounds, ending === 'return' ? original : changed)
  }
  if (panel === 'common') through(rounds, ids.map(() => 0))
  if (panel === 'independent') through(rounds, ids)
  if (panel === 'rapid') for (let end = 400; end <= rounds; end += 400)
    through(end, shuffle(schedule).map(i => i % 2))
  return { potential, periods, canonical }
}
module.exports = { pairs, panels, world, rounds, random }
