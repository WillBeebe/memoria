'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const report=require('./results/score.json')
const source='build/recall-view.fari'
const read=f=>fs.readFileSync(f,'utf8')
const partial=f=>read(f).replace(/end\s*$/,'')
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(source,partial('theme.fari')+partial('targeting/view.fari')+read('recall/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',source],{encoding:'utf8'})
const fmt=x=>x.toLocaleString('en-US')
const pct=(x,n,p=1)=>n?(100*x/n).toFixed(p)+'%':'—'
const names={original:'Original',memory0:'Solo',memory32:'+32 peers',memory128:'+128 peers',cautious:'Cautious'}
const labels={...names,any0:'Open · solo',any32:'Open · 32',any128:'Open · 128'}
function bar(text,x,n,warm=false){
  const color=warm?'#ffcc79':'#85e4d3'
  return `<div class="data">${text}<strong class="${warm?'a':'b'}">${pct(x,n)}</strong></div>
    <svg aria-hidden="true" viewBox="0 0 1000 10" preserveAspectRatio="none"><rect width="1000" height="10" fill="#ffffff13"/><rect width="${1000*x/n}" height="10" fill="${color}"/></svg>`
}
function panel(id){
  const {return:returns,stay,partial,echo,methods}=report
  const r=returns[id], s=stay[id], p=partial[id], e=echo[id], cfg=methods[id]
  const note=!cfg?'The original reader learns links slowly and keeps no archive of former partners.':
    cfg.peers===0?'A remembered pair must earn trust again from the original stream of selected grades.':
    `Each round adds ${fmt(cfg.peers*8)} noisy signs from ${cfg.peers} independent simulated tasks. ${id==='cautious'?'The cautious rule requires 16 times the evidence score to reopen.':'The threshold is the same as in solo recall.'}`
  return `<section class="scenario ${id}">
    <div class="scoreboard">
    <div><strong class="b">${pct(r.strict,r.possible)}</strong>Stable by 20</div>
    <div><strong class="b">${r.delay.onset}</strong>Median onset</div>
    <div><strong class="a">${pct(s.stale20,s.stale)}</strong>Stale at 20</div></div>
    <p class="note">${note}</p>
    <div class="card"><h2>What did the reader trust?</h2>
    ${bar('True returns active at decision 20',r.direct,r.possible)}
    ${bar('True returns meeting the full test',r.strict,r.possible)}
    ${bar('Stale pairs active at decision 20',s.stale20,s.stale,true)}
    ${bar('Stale pairs used at least once in 1,000 rounds',s.staleEver,s.stale,true)}
    <p class="caption">${fmt(r.strict)} of ${fmt(r.possible)} pairs were linked initially, stayed apart before the change and shared from decision 20 through 83. ${r.passed?'This reader met the speed and stale-use targets.':'This reader missed at least one target.'}</p>
    </div>
    <div class="card"><h2>When the evidence misleads</h2>
    <p><b class="a">Only some partners return.</b> ${pct(p.strict,p.possible)} of real returns passed the full test. ${pct(p.stale20,p.stale)} of stale pairs were active at decision 20.</p>
    <p><b class="a">A return lasts just 19 rounds.</b> The reader made the same decision on the 20th round as for a genuine return. ${e.withdraw?`Of ${fmt(e.direct)} links still active then, ${fmt(e.echo100)} were also active on the 100th decision after the break. The median time to begin a sustained withdrawal was ${e.withdraw.onset} rounds.`:'No candidate links were active then.'}</p>
    <p><b class="a">Nobody returns.</b> Stale partners shared during ${pct(s.staleRounds,s.stale*1000,2)} of all measured pair decisions. ${pct(s.overrideEver,s.stale)} of stale pairs were used at least once while their slow link was off.</p>
    </div></section>`
}
const follow=require('./results/veto.json')
const labels2={original:'Original',add:'Add only',veto:'Veto',fresh:'Fresh only'}
const second=`<section class="card">
  <h2>Can fresh evidence block stale advice?</h2>
  <p>In a second test on 128 new networks, we tightened the limit. At most 5% of stale pairs could share even once in 1,000 rounds, including when only part of the group returned.</p>
  <table><thead><tr><th>Reader</th><th>Stable<br>by 20</th><th>Median<br>onset</th><th>Stale ever<br>Stay</th><th>Stale ever<br>Partial</th></tr></thead><tbody>${Object.keys(labels2).map(id=>{
    const t=follow.return[id],s=follow.stay[id],p=follow.partial[id]
    return `<tr class="${t.passed?'b':''}"><th>${labels2[id]}</th><td>${pct(t.strict,t.possible)}</td><td>${t.delay.onset}</td><td>${pct(s.staleEver,s.stale)}</td><td>${pct(p.staleEver,p.stale)}</td></tr>`
  }).join('')}</tbody></table>
  <p>All three new readers use 128 simulated peer tasks and a higher threshold of 16,384. Add only can reopen a link. Veto can also block an ordinary link once that pair has a history. Fresh only tests every pair without an archive.</p>
  <p>The veto reader used ${follow.stay.veto.staleEver} of 1,024 stale pairs in the stay test and ${follow.partial.veto.staleEver} of 384 in the partial test. ${follow.return.veto.passed?'It passed both limits and the speed target.':'It fell short of the combined target.'} The fresh-only reader matched its median reconnection time without an archive. After a deceptive 19-round return, sustained withdrawal began after a median ${follow.echo.veto.withdraw.onset} decisions.</p>
</section>`
const html=`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Remembering former partners · Memoria</title><style>${css}</style><main class="wrap">
<header><span class="brand">MEMORIA</span><span>Fari · 256 simulated networks</span></header>
<h1>Remembering former partners</h1>
<p>Can an old partnership earn trust again in 20 rounds? Eight domains change partners. Only their decisions and selected grades are visible to the solo reader.</p>
${Object.keys(names).map(id=>`<input type="radio" name="reader" id="${id}" ${id==='memory128'?'checked':''}><label for="${id}">${names[id]}</label>`).join('')}
${Object.keys(names).map(panel).join('')}
<h2 class="table-head">What does memory add?</h2>
<p>Open readers apply the fast rule to any pair. Memory readers require a history of at least 128 consecutive linked decisions.</p>
<table class="comparison"><thead><tr><th>Reader</th><th>Stable<br>by 20</th><th>Stale<br>at 20</th><th>False<br>links</th><th>Correct<br>picks</th></tr></thead><tbody>
${Object.keys(report.methods).map(id=>{
  const r=report.return[id],s=report.stay[id]
  return `<tr><th>${labels[id]}</th><td>${pct(r.strict,r.possible)}</td><td>${pct(s.stale20,s.stale)}</td><td>${pct(r.unrelatedOn,r.unrelated,2)}</td><td>${pct(r.hits,report.networks*80000,2)}</td></tr>`
}).join('')}</tbody></table>
<small>False links measure sharing between unrelated pairs over the entire return run. Correct picks cover all 10,000 rounds of that run. Stale at 20 uses the separate world in which nobody returns.</small>
<details><summary>Read the timing rules</summary><p>At decision 20, only 19 fresh grades per domain have arrived. The strict test requires a link throughout the final 64 decisions of the first period, no link throughout the final 64 of the second and a link on decisions 20 through 83 of the third. The target requires at least 50% strict returns and at most 5% stale use at decision 20 and across the first 1,000 rounds in both stale and partial worlds.</p>
<p>Onset is the first decision of a run of 64 correct states. We use pairs that the original reader kept apart for 64 decisions before the return. Missing that absence or failing to complete the run by 1,000 counts as 1,000. The earlier 464 rounds included confirmation and newly formed links at both changes.</p></details>
${second}
<small>All domains use aligned roles and known success rates. Peer tasks share a partition with the main task and have independent outcomes. These are simulated signs, with no language model inference.</small></main></html>`
fs.writeFileSync('build/Recall.html',html)
