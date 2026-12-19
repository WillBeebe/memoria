'use strict'
const fs = require('node:fs')
const {execFileSync} = require('node:child_process')
const {pairs} = require('./world.cjs')
const report = require('./results/score.json')
const r = report.reunion
const read = p => fs.readFileSync(p,'utf8')
const extend = p => read(p).replace(/end\s*$/,'')
const file = 'build/links.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(file, extend('theme.fari') + extend('targeting/view.fari') + read('links/view.fari'))
const css = execFileSync(process.env.FARIC || '../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const fmt = n => n.toLocaleString('en-US')
const pct = (x,n,d=1) => (100*x/n).toFixed(d)+'%'
const point = x => (x>0?'+':'') + x.toFixed(3).replace('-','−')
const letters = 'ABCDEFGH'
const names = pairs.map(([a,b]) => letters[a]+letters[b])
const phases = {first:'First groups', split:'Regrouped', back:'Reunited'}
const modes = {reunion:'Reunion', rapid:'Rapid', independent:'Independent', common:'All together'}
const controls = (name,items) => Object.entries(items).map(([id,label],i) =>
  `<input type="radio" name="${name}" id="${id}" ${i?'':'checked'}><label for="${id}">${label}</label>`).join('')
const rate = (p,k) => r.late[p][k]/(512*report.networks)
const share = (p,k) => pct(rate(p,k),1)
const change = ['C and A start together. H has its own independent signal.',
  'C loses A and gains F. H joins D and G. A and B stay together.',
  'C and A share again. C lets go of F. H returns to working alone.']
function diagram(p) {
  const coords = [...letters].map(c=>{
    const a = ('ABDHGEFC'.indexOf(c)-2.5)*Math.PI/4
    return [160+122*Math.cos(a),160+122*Math.sin(a)].map(Math.round)
  })
  const lines = pairs.map(([i,j],k)=>{
    const [x,y] = coords[i], [u,v] = coords[j]
    if (rate(p,k)<0.5) return ''
    return `<line x1="${x}" y1="${y}" x2="${u}" y2="${v}" stroke="${i===2||j===2?'#ffcf8c':'#78d8c9'}" stroke-width="3.8"><title>${names[k]} · ${share(p,k)}</title></line>`
  }).join('')
  const nodes = coords.map(([x,y],i)=>`<g transform="translate(${x} ${y})"><circle r="18" fill="${i===2?'#ffcf8c':'#16333d'}" stroke="${i===2?'#ffcf8c':'#85e4d3'}" stroke-width="2"/><text y="6" text-anchor="middle" fill="${i===2?'#132335':'#fff7e9'}" font-size="17">${letters[i]}</text></g>`).join('')
  const links = names.filter((_,k)=>rate(p,k)>=0.5)
  return `<svg viewBox="0 0 320 320" role="img" aria-label="Frequent pairs ${links.join(', ')}"><circle cx="160" cy="160" r="122" fill="none" stroke="#ffffff24" stroke-dasharray="2 5"/>${lines}${nodes}</svg>`
}
function phase(id,p) {
  return `<section class="phase card ${id}">${diagram(p)}
  <div><h2>${['Finding partners','Changing partners','Finding each other again'][p]}</h2><p>${change[p]}</p>
  <table><thead><tr><th>Pair</th><th>Time linked</th></tr></thead><tbody>${['AC','CF','AB','AH'].map(n=>
    `<tr><th>${n[0]} · ${n[1]}</th><td>${share(p,names.indexOf(n))}</td></tr>`).join('')}</tbody></table>
  <small>Hidden groups &nbsp; ${p===1?'ABE / CF / DGH':'ABCD / EFG / H'}</small></div></section>`
}
const explanation = {
  reunion:'Groups change twice. The live reader beats all three alternatives, including the one that freezes its links after 2,000 rounds.',
  rapid:'New groups every 400 rounds. Live links still help prediction, although the reader finds only '+report.rapid.graph.recall.toFixed(1)+'% of related pairs.',
  independent:'All eight domains move independently. Stray links cost the live reader accuracy.',
  common:'All domains share one signal. Pooling from the first round wins here.'
}
const readers = {live:'Live',isolated:'Isolated',pool:'Pooled',frozen:'Frozen'}
function mode(id) {
  const {hits,paired,decisions} = report[id]
  return `<section class="card mode ${id}"><p>${explanation[id]}</p>
  <table><thead><tr><th>Reader</th><th>Correct</th><th>Accuracy</th><th>Live gain</th></tr></thead><tbody>${Object.keys(readers).map(k=>
    `<tr class="${hits[k]===Math.max(...Object.values(hits))?'winner':''}"><th>${readers[k]}</th><td>${fmt(hits[k])}</td><td>${pct(hits[k],decisions,2)}</td><td>${paired[k]?point(paired[k][0]):'—'}</td></tr>`).join('')}</tbody></table>
  <small>Live gain measures the difference in percentage points against each alternative. Each reader made ${fmt(decisions)} predictions.</small></section>`
}
const html = `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>When domains share · Memoria</title><style>${css}</style><main class="wrap">
<header><span class="brand">MEMORIA</span><span>Fari · 256 simulated networks</span></header>
<h1>When domains share</h1>
<p>Eight domains get one result apiece each round. Can they discover who to learn from, break a link when it stops helping and build it again?</p>
${controls('period',phases)}
${Object.keys(phases).map(phase).join('')}
<small>Lines show pairs linked at least half the time in the last 512 rounds of each period. Gold follows C. Letters align anonymous domains for scoring only.</small>
<details><summary>Compare all 28 pairs</summary><table><thead><tr><th>Pair</th><th>First</th><th>Regrouped</th><th>Reunited</th></tr></thead><tbody>
${names.map((n,k)=>`<tr><th>${n}</th>${[0,1,2].map(p=>`<td class="${rate(p,k)>=0.5?'winner':''}">${share(p,k)}</td>`).join('')}</tr>`).join('')}</tbody></table></details>
<h2>How often did a link come back?</h2>
<div class="cards"><div><b>${pct(r.trip[3],r.trip[0])}</b>Full cycles</div><div><b>${r.latency.cut[2].median}</b>Rounds to split</div><div><b>${r.latency.join[2].median}</b>Rounds to join</div></div>
<p>Of ${fmt(r.trip[0])} pairs that split and returned, ${fmt(r.trip[1])} were linked initially, ${fmt(r.trip[2])} also separated and ${fmt(r.trip[3])} also reconnected. Each step had to hold for the final 64 rounds of its period.</p>
<details><summary>How timing was measured</summary><p>Starting with stable, correct links or absences in the prior 64 rounds, we counted through the 64th consecutive correct decision after a change. The medians above count delays of more than 1,000 as 1,000. By then ${r.latency.cut[2].missed} of ${fmt(r.latency.cut[2].eligible)} breaks and ${r.latency.join[2].missed} of ${fmt(r.latency.join[2].eligible)} joins were still unconfirmed.</p></details>
<h2>Did sharing improve prediction?</h2><p>Each reader faced the same potential outcomes over 10,000 rounds per network. Choose a world to compare them.</p>
${controls('world',modes)}
${Object.keys(modes).map(mode).join('')}
<small>These are synthetic contributors with two known roles aligned across domains. The Fari reader learns from selected grades alone. It receives no hidden map or change dates. No language model was evaluated.</small>
</main></html>`
fs.writeFileSync('build/Links.html',html)
