'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const score=require('./results/score.json')
const scale=require('./results/scale.json').at(-1)
const {tree}=require('./scale.cjs')
const bg=require('./results/background.json').find(x=>x.n===scale.nodes&&x.id==='local')
const matched=require('./results/matched.json')
const file='build/local-view.fari'
const read=f=>fs.readFileSync(f,'utf8')
const start=f=>read(f).replace(/end\s*$/,'')
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(file,start('theme.fari')+start('targeting/view.fari')+read('local/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const fmt=x=>x.toLocaleString('en-US')
const pct=(x,n)=>((100*x/n).toFixed(2)+'%')
const names={local:'Local',noisy:'With noise',direct:'Direct 32',broad:'All neighbors',fast:'Fast',global:'Global',fixed16:'Fixed 16',fixed128:'Fixed 128'}
const colors={local:'#8be8d2',noisy:'#ffcc79',broad:'#86bcfc',global:'#c6aaff',fixed128:'#b4c3cf'}
function radio(group,options,choice){
  return Object.entries(options).map(([id,title])=>`<input type="radio" name="${group}" id="${id}" ${id===choice?'checked':''}><label for="${id}">${title}</label>`).join('')
}
const modes={one:'Pair only',near:'Immediate neighbors',every:'Whole graph'}
function graph(id){
  const nodes=Array.from({length:31},(_,i)=>{
    const d=Math.floor(Math.log2(i+1))
    return [16+640*((i+1.5)/2**d-1),20+44*d]
  })
  const pair=i=>i===1||i===3,active=new Set()
  const links=tree(nodes.length).map(([i,j],k)=>{
    const hot=k===2||id==='every'||(id==='near'&&(pair(i)||pair(j)))
    if(hot){active.add(i);active.add(j)}
    const [x,y]=nodes[i], [a,b]=nodes[j]
    const line=i===15&&j===30?`M${x} ${y} Q336 258 ${a} ${b}`:`M${x} ${y} L${a} ${b}`
    return `<path d="${line}" fill="none" stroke="${k===2?'#ffcc79':hot?'#8be8d2':'#486171'}" stroke-width="${hot?4:2}"/>`
  }).join('')
  const dots=nodes.map(([x,y],i)=>`<circle cx="${x}" cy="${y}" r="${pair(i)?10:active.has(i)?8:6}" fill="${pair(i)?'#ffcc79':active.has(i)?'#8be8d2':'#728b9a'}" stroke="#14242d" stroke-width="2"/>`).join('')
  return `<div class="map ${id}"><svg role="img" aria-label="One alarm. ${active.size} nodes request more evidence." viewBox="0 0 672 238">${links}${dots}</svg>
  <div class="legend"><span class="a">● Alerting pair</span><span class="b">● Also sampling</span><span>● Quiet</span></div>
  <strong>${active.size} of 31 nodes · ${22*active.size} extra signs</strong>
  <small>Each highlighted node raises its request from 10 to 32. All three examples use the same 22 extra task indices.</small></div>`
}
const endings={full:'All eight',part:'Five pairs',quiet:'One + breaks',isolated:'One alone'}
const desc={full:'Eight former partnerships return together.',part:'Five partnerships return. Three stay separated.',
  quiet:'One pair returns as three other links break.',isolated:'One pair returns. No other link changes.'}
function panel(id){
  const data=score[({full:'return',part:'partial'})[id]||id], r=data.local
  const bars=Object.entries(colors).map(([name,c])=>{
    const n=data[name].delay.median
    return `<div class="meter"><span>${names[name]}</span><svg aria-hidden="true" viewBox="0 0 110 10" preserveAspectRatio="none"><rect width="110" height="10" fill="#ffffff10"/><rect width="${n}" height="10" fill="${c}"/><path d="M17 0V10" stroke="#14212c" stroke-width=".8"/><path d="M17 0V10" stroke="white" stroke-width=".35"/></svg><strong>${n}</strong></div>`
  }).join('')
  return `<section class="scenario card ${id}"><h2>${desc[id]}</h2><div class="sub">Median rounds to reconnect · target 17</div>${bars}
  <p>The local reader met the strict deadline for <b>${fmt(r.strict)} of ${fmt(r.possible)}</b> returns. It averaged ${r.early.toFixed(1)} tasks during the first 19 rounds.${r.stale?` It used ${r.staleEver} of ${r.stale} stale links at least once.`:''}</p>
  <small>Median onset counts the first decision in a run of 64. The local reader confirmed its median recovery at round ${r.delay.confirmed}.</small></section>`
}
const r=score.return.local, p=r.pooled
const html=`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Local curiosity · Memoria</title><style>${css}</style><main class="wrap">
<header><span class="brand">MEMORIA</span><span>Fari · Local curiosity</span></header>
<h1>How far should an alert travel?</h1>
<p>When a relationship looks different, Memoria can ask nearby partners for more evidence. Try changing who gets the first request.</p>
<section class="card">${radio('scope',modes,'near')}${Object.keys(modes).map(graph).join('')}</section>
<p>We placed a single near-threshold alert in a graph with ${fmt(scale.nodes)} nodes. Just ${scale.raisedNodes} requested more evidence on the next round. Every node still paid for the quiet checks.</p>
<h2 class="caption">What if only one pair returns?</h2>
<p>Choose an ending from 128 simulated networks. The original single-pair test included other breaks that gave the local reader an early warning.</p>
${radio('ending',endings,'quiet')}${Object.keys(endings).map(panel).join('')}
<h2 class="caption">The price of curiosity</h2>
<p>Local monitoring used <b class="b">${p.cost.toFixed(2)} tasks per round</b>, down from ${score.return.global.pooled.cost.toFixed(2)}. No reader met the cost, speed and stale-trust requirements together.</p>
<table><thead><tr><th>Reader</th><th>Mean<br>tasks</th><th>All eight<br>rounds</th><th>One alone<br>rounds</th><th>Stale use<br>five back</th></tr></thead><tbody>
${Object.entries(names).map(([id,label])=>{
  const a=score.return[id], b=score.partial[id]
  return `<tr class="${id==='local'?'b key':''}"><th>${label}</th><td>${a.pooled.cost.toFixed(2)}</td><td>${a.delay.median}</td><td>${score.isolated[id].delay.median}</td><td>${pct(b.staleEver,b.stale)}</td></tr>`
}).join('')}</tbody></table>
<small>Mean tasks count distinct peer indices over full, partial and no-return runs. Stale use counts separated pairs used at least once in 1,000 rounds after five pairs returned. The limit was 5%.</small>
<p>Direct 32 stopped at the first probe. In a follow-up we let the same pair-only reader request 128. Its median fell to ${matched.return.median} rounds on full returns and ${matched.isolated.median} when one pair returned alone.</p>
<h2 class="caption">When alerts overlap</h2>
<p>In the eight-domain simulations, all eight domains raised their budgets in ${pct(p.all,score.networks*30000)} of rounds. Among rounds with any escalation, that rose to ${pct(p.all,p.any)}.</p>
<section class="card"><h2>Can a few requests slow everyone?</h2>
<p>On a graph with ${fmt(bg.n)} nodes and no real change, ${pct(bg.raised,bg.rounds*bg.n)} of nodes asked for extra signs on average. Somewhere on the graph, at least one request reached 128 in every measured round.</p>
<div class="sub">Work per original eight-node batch</div>
${[['Fixed IDs',bg.groupCost,'#c6aaff'],['Grouped',bg.packed,'#8be8d2']].map(([label,w,c])=>`<div class="meter"><span>${label}</span><svg aria-hidden="true" viewBox="0 0 25 10" preserveAspectRatio="none"><rect width="25" height="10" fill="#ffffff10"/><rect width="${w/bg.groups}" height="10" fill="${c}"/></svg><strong>${(w/bg.groups).toFixed(2)}</strong></div>`).join('')}
<small>Group similar requests within each block of 256 nodes. Charging each batch its longest request, total work fell by ${pct(bg.groupCost-bg.packed,bg.groupCost)}. Every node kept its evidence. This estimate excludes routing time and assumes batch slots are interchangeable.</small></section>
<details><summary>How we scored the readers</summary><p>Each reader faced seven possible endings over 10,000 rounds. All readers chose before seeing the current evidence. The strict test requires 64 decisions on before separation, 64 off before reunion and uninterrupted sharing on decisions 20 through 83. Missed onsets count as 1,000 rounds.</p>
<p>The target was fewer than 16 tasks on average, median onset within 17 rounds and at least half of all pairs meeting the strict deadline for both broad returns and one return with breaks. Stale use had to stay within 5% in each control.</p>
<p>The graph diagram holds probe size constant to illustrate reach. The previous global policy actually went from 32 to 96 everywhere. Local probes can rise from 10 to 32 to 128. Noise shifts the local threshold by up to 1,200 units around 4,200.</p></details>
<small>All evidence was simulated. The large graph checks immediate reach and storage. The return trials used eight domains. No inference costs or production latency were measured.</small>
</main></html>`
fs.writeFileSync('build/Local.html',html)
