'use strict'
// Historical, offline Qwen3 8B study. Use the same Fari frontier and model scores.
const assert = require('node:assert/strict')
const fs = require('node:fs')
const {sha} = require('../../retrieve/infer.cjs')
const {queries, plan} = require('../run.cjs')

async function compare(q, d, hints) {
  const run = (width, backtrack = true) => plan(q, d, hints, {width, backtrack})
  const one = await run(1)
  const three = await run(3)
  // A deterministic restart has the same search trace as the three-wide control.
  // Charge both traces in full, including repeated reads. Use the final winner.
  const conditional = one.unresolved ? {
    ...three, restarted: true, reads: one.reads + three.reads,
    waves: [...one.waves, ...three.waves],
    alternatives: [...one.alternatives, ...three.alternatives]
  } : one
  assert(conditional.waves.length <= 12 && conditional.reads <= 24)
  return {fixed: await run(1, false), one, three, twelve: await run(12), conditional}
}

async function collect() {
  const panels = []
  for (const [d, wording] of ['original', 'reworded'].entries()) {
    for (const checks of ['absent', 'matched', 'shifted']) {
      const rows = []
      for (const [i, q] of queries.entries()) {
        // Shift by one full root, keeping the question direction unchanged.
        const source = checks === 'shifted' ? queries[(i + 2) % queries.length] : q
        rows.push(await compare(q, d, checks === 'absent' ? undefined : source.hints))
      }
      panels.push({wording, checks, rows})
    }
  }
  return panels
}

async function main() {
  const panels = await collect()
  console.log('Sealed conditional searches', sha(JSON.stringify(panels)))
  // Only the scorer reads the targets and the reference traces.
  const reference = require('../results/summary.json')
  function load(name) {
    const raw = fs.readFileSync('build/beam/' + name, 'utf8')
    assert.equal(sha(raw), reference.hashes[name], name)
    return JSON.parse(raw)
  }
  const targets = load('targets.json')
  const traces = load('search.json')
  const controls = {
    absent: {twelve: 'blank'},
    matched: {fixed: 'greedy', three: 'three', twelve: 'twelve'},
    shifted: {twelve: 'shuffled'}
  }
  const lines = ['wording,checks,policy,queries,exact,covered,reads,rounds,maxReads,maxRounds,restarts,unresolved,differentFromTwelve']
  for (const {wording, checks, rows} of panels) {
    assert.equal(rows.length, targets.length)
    for (const policy of Object.keys(rows[0])) {
      const attempts = rows.map(row => row[policy])
      const exact = attempts.filter((r,i) => r.path.join() === targets[i].join()).length
      const covered = attempts.filter((r,i) => r.alternatives.some(a => a.path.join() === targets[i].join())).length
      const different = attempts.filter((r,i) => r.path.join() !== rows[i].twelve.path.join()).length
      const reads = attempts.map(r => r.reads)
      const rounds = attempts.map(r => r.waves.length)
      const total = counts => counts.reduce((a,b) => a + b, 0)
      for (const r of attempts) assert.equal(r.reads, total(r.waves.map(w => w.opened.length)))
      const control = controls[checks][policy]
      if (control) {
        const saved = reference[wording][control]
        assert.deepEqual(attempts, traces[wording][control])
        assert.deepEqual([exact, covered, total(reads)], [saved.exact, saved.coverage, saved.reads])
      }
      lines.push([wording, checks, policy, attempts.length, exact, covered, total(reads), total(rounds),
        Math.max(...reads), Math.max(...rounds), attempts.filter(r => r.restarted).length,
        attempts.filter(r => r.unresolved).length, different].join(','))
    }
  }
  const csv = lines.join('\n') + '\n'
  fs.writeFileSync('build/beam/conditional.csv', csv)
  assert.equal(csv, fs.readFileSync('beam/conditional/results.csv', 'utf8'))
  console.log('Verified all 30 comparisons in build/beam/conditional.csv')
}
main().catch(error => { console.error(error); process.exitCode = 1 })
