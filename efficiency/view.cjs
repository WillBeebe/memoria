'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const r=require('./results/score.json')
const file='build/efficiency-view.fari'
const read=f=>fs.readFileSync(f,'utf8')
const start=f=>read(f).replace(/end\s*$/,'')
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(file,start('theme.fari')+start('targeting/view.fari')+read('efficiency/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const pct=(x,n)=>n?(100*x/n).toFixed(1)+'%':'—'
const fmt=x=>x.toLocaleString('en-US')
const labels={broad:'All return',partial:'Some return',quiet:'One returns',stay:'None return',echo:'Brief return'}
const headline={
  broad:'Eight old relationships return together',
  partial:'Five return and three stay apart',
  quiet:'Only one former pair reconnects',
  stay:'All eight pairs stay apart',
  echo:'The return lasts just 19 observations'
}
const key=id=>id==='broad'?'return':id
function bar(label,x,max,color){
  return `<div class="range"><span>${label}</span><svg viewBox="0 0 1000 14" preserveAspectRatio="none" aria-hidden="true"><rect width="1000" height="14" fill="#ffffff12"/><rect width="${1000*x/max}" height="14" fill="${color}"/></svg><strong>${Number(x.toFixed(1))}</strong></div>`
}
function scene(id){
  const {adaptive:a,fixed128:b}=r[key(id)], echo=id==='echo', stay=id==='stay'
  const latency=x=>echo?x.withdraw.median:x.delay.median
  const m=stay?'Stale pairs used at least once':echo?'Median rounds to stop sharing':'Median rounds to reconnect'
  const risk=x=>pct(x.staleEver,x.stale)
  const detail=echo?`On decision 20 both worlds have supplied the same evidence. The adaptive reader was still sharing across ${a.direct} pairs. Of these, ${a.echo100} were active 100 decisions after the break.`:
    (stay?'No former partnerships return.':`The adaptive reader met the full deadline on ${fmt(a.strict)} of ${fmt(a.possible)} possible returns. The fixed reader did so on ${fmt(b.strict)}.`)+
    (a.stale?` Over 1,000 rounds it used ${risk(a)} of stale pairs at least once, compared with ${risk(b)} for fixed 128.`:'')
  return `<section class="scene card ${id}"><h2>${headline[id]}</h2>
  <div class="sub">${m}</div>
  ${bar('Adaptive',stay?a.staleEver:latency(a),stay?Math.max(a.staleEver,b.staleEver)*1.25:60,'#8be8d2')}
  ${bar('Fixed 128',stay?b.staleEver:latency(b),stay?Math.max(a.staleEver,b.staleEver)*1.25:60,'#c3b7fa')}
  <p>${detail}</p>
  <div class="sub">Adaptive peer tasks per round</div>
  ${bar('First 19',a.early,128,'#ffcc79')}
  ${bar('Other rounds',a.other,128,'#8be8d2')}
  ${bar('Fixed 128',128,128,'#c3b7fa')}
  <small>The first 19 observations after the second change are all that can inform decision 20. Budgets are chosen before grades or signs arrive.</small></section>`
}
const policies={fixed16:'Fixed 16',fixed32:'Fixed 32',fixed64:'Fixed 64',fixed96:'Fixed 96',fixed128:'Fixed 128',
  adaptive:'Adaptive',spend:'Burst only',switch40:'Switch · 40',switch96:'Switch · 96',cautious:'Cautious'}
const a=r.return.adaptive
const html=`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Evidence on demand · Memoria</title><style>${css}</style><main class="wrap">
<header><span class="brand">MEMORIA</span><span>Fari · 128 simulated networks</span></header>
<h1>Evidence on demand</h1>
<p>When eight former partnerships returned together, both readers took a median ${a.delay.median} rounds to reconnect. The adaptive reader usually asked for 32 peer tasks and raised that to 96 when several relationships came into doubt.</p>
<div class="numbers"><div><strong class="b">${pct(128-a.cost3,128)}</strong>Fewer tasks</div><div><strong class="b">${a.cost3.toFixed(1)}</strong>Mean per round</div><div><strong class="a">${a.max}</strong>Peak per round</div></div>
<small>Cost averages cover the full, partial and no-return scenarios. Each peer task supplies eight synthetic signs. All readers also see eight selected grades.</small>
<h2 class="head">What changed?</h2>
<p>Compare five endings to the same history. Watch what happens when only one pair returns.</p>
${Object.keys(labels).map(id=>`<input type="radio" name="ending" id="${id}" ${id==='broad'?'checked':''}><label for="${id}">${labels[id]}</label>`).join('')}
${Object.keys(labels).map(scene).join('')}
<h2 class="head">Which change helped?</h2>
<p>The full-return test separates the effect of buying more signs from temporarily lowering the evidence needed to reopen a link.</p>
<table><thead><tr><th>Reader</th><th>Mean<br>tasks</th><th>Median<br>rounds</th><th>Stable<br>by 20</th><th>Correct<br>picks</th></tr></thead><tbody>
${Object.entries(policies).map(([id,title])=>{
  const t=r.return[id]
  return `<tr class="${id==='adaptive'?'b':''}"><th>${title}</th><td>${Number(t.mean.toFixed(1))}</td><td>${t.delay.median}</td><td>${pct(t.strict,t.possible)}</td><td>${t.accuracy.toFixed(3)}%</td></tr>`
}).join('')}</tbody></table>
<small>Burst only increases spending and keeps the usual threshold. Switch readers adjust the threshold at a fixed budget. Cautious requires four times the adaptive opening score during a burst.</small>
<details><summary>How to read the results</summary>
<p>Stable by 20 requires a link throughout the final 64 decisions before the split, no link for the last 64 before return and an active link from decisions 20 to 83. Median onset dates the first decision in a sustained run of 64. Failed returns count as 1,000 rounds. The primary target includes at most 5% stale pairs used even once in 1,000 rounds in both the partial and no-return scenarios.</p>
<p>Adaptive and fixed 128 differed by ${a.medianGap[0]} median rounds when all partners returned. The paired 95% bootstrap interval was ${a.medianGap[1]} to ${a.medianGap[2]} rounds. Stale use increased. With a single returning pair, the adaptive alert often missed the change.</p></details>
<small>Simulated independent tasks share hidden groups and have separate outcomes. No language model calls were used for simulation. Savings count peer observations. Elapsed time and deployment costs were not measured.</small></main></html>`
fs.writeFileSync('build/Efficiency.html',html)
