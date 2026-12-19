// Native radio controls select the three precomputed panels offline.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=path=>fs.readFileSync(path,'utf8')
const extend=path=>read(path).replace(/end\s*$/,'')
const report=require('./results/score.json')
const path='build/localtrust.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(path,extend('theme.fari')+extend('targeting/view.fari')+read('localtrust/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',path],{encoding:'utf8'})
const fmt=n=>n.toLocaleString('en-US')
const pct=(a,b,p=1)=>Number.isFinite(a/b)?(100*a/b).toFixed(p)+'%':'—'
const point=x=>(x>0?'+':'')+x.toFixed(3).replace('-','−')
const panels={simultaneous:'Opposite shifts',sparse:'Sparse evidence',shared:'All in sync'}
const readers={adaptive:'Prior global',pooled:'New global',crossed:'Wrong pairs',fixedHalf:'Equal blend',originalDecay:'Local, old settings',local:'Local'}
const description={
  simultaneous:'Each domain gets two opportunities per period to see who improves. Two domains swap patterns twice. Two stay steady.',
  sparse:'The same patterns change, but only two topics change status per event. A domain can go a whole period without a new improvement.',
  shared:'All four domains change together. A single global rule can pool evidence from every topic.'
}
function cell(x,pattern){
  const color=x>50?'#85e4d3':'#ffcc79'
  return '<td class="cell"><b>'+x.toFixed(1)+'%</b><svg aria-hidden="true">'+
    '<rect y="3" width="100%" height="6" rx="3" fill="#ffffff15"/>'+
    '<rect x="'+Math.min(50,x)+'%" y="3" width="'+Math.abs(50-x)+'%" height="6" rx="2" fill="'+color+'"/>'+
    '<rect x="50%" width="1" height="12" fill="#fff7e9"/></svg><span>'+(pattern==='R'?'Repeat':'Random')+'</span></td>'
}
function matrix(v){
  const names={RUR:'A',URU:'B',RRR:'C',UUU:'D'}
  const rows=Object.entries(names).map(([key,label])=>'<tr><th scope="row">'+label+'</th>'+
    v.domains[key].metrics.local.weights.map((w,i)=>cell(w,key[i])).join('')+'</tr>').join('')
  const {local,crossed}=v.trust.byMethod
  return '<div class="card"><h2>Weight on recurring expertise</h2>'+
    '<p>The mark is 50%. Teal favors the same person improving again. Amber favors a random recipient. Each label shows what actually happened.</p>'+
    '<table class="matrix"><thead><tr><th>Domain</th><th>First</th><th>Middle</th><th>Last</th></tr></thead><tbody>'+rows+
    '</tbody></table><small>Means over the last 512 rounds of each period. Domains are aligned by hidden pattern for scoring only.</small></div>'+
    '<div class="card"><h2>Both changing domains correct</h2><div class="count">'+local.joint+' / '+v.trust.switches+'</div>'+
    '<p class="summary">At the end of the same period, A and B favored the right rule together in <b class="b">'+pct(local.joint,v.trust.switches)+
    '</b> of cases. Pairing unrelated topics reached '+pct(crossed.joint,v.trust.switches)+'.</p>'+
    '<p>Both had favored their old rules in '+local.prior+' cases. They both reversed in <b>'+local.reversed+
    '</b> of those ('+pct(local.reversed,local.prior)+'). All four domains were correct together in '+local.all+' of '+v.trust.switches+' cases.</p>'+
    '<small>Each test requires a mean strictly on the correct side of 50%. In '+local.strong+' cases the two changing domains also cleared 55% and 45% respectively.</small></div>'
}
function panel(key){
  const v=report[key],c=v.counts
  const rows=Object.entries(readers).map(([method,name])=>{
    const m=c[method]
    return '<tr class="'+(method==='local'?'emphasis':'')+'"><th scope="row">'+name+'</th><td>'+pct(m.hits,8*v.rounds,3)+
      '</td><td>'+pct(m.adopted,m.cases)+'</td><td>'+pct(m.probes,v.rounds)+'</td></tr>'
  }).join('')
  const diff=c.local.hits-c.adaptive.hits,[delta,lo,hi]=v.accuracyDelta.adaptive
  const [p,l,h]=v.accuracyDelta.pooled
  return '<section class="case '+key+'"><p>'+description[key]+'</p>'+(v.trust?matrix(v):'')+
    '<div class="card"><h2>Forecast accuracy</h2><div class="data">Correct vs prior global <strong class="'+(diff>0?'b':'a')+'">'+
    (diff>0?'+':'−')+fmt(Math.abs(diff))+'</strong></div>'+
    '<table><thead><tr><th>Reader</th><th>Correct</th><th>Adopted</th><th>Probed</th></tr></thead><tbody>'+rows+
    '</tbody></table><p>Across '+fmt(v.rounds*8)+' decisions, local accuracy changed by '+point(delta)+
    ' points versus prior global (95% interval '+point(lo)+' to '+point(hi)+').</p>'+
    '<p>With identical settings, local versus new global changed by '+point(p)+' points ('+point(l)+' to '+point(h)+').</p>'+
    '<small>Local adopted '+fmt(c.local.adopted)+' of '+fmt(c.local.cases)+' neglected improvements. Probed shows the share of rounds with an exploratory visit.</small></div></section>'
}
const radios=Object.entries(panels).map(([id,label],i)=>'<input type="radio" name="panel" id="'+id+'"'+(i?'':' checked')+
  '><label for="'+id+'">'+label+'</label>').join('')
const html='<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">'+
  '<title>Memoria · Trust by domain</title><style>'+css+'</style><main class="wrap"><header><span class="brand">MEMORIA</span>'+
  '<span>256 networks · 10,000 rounds each</span></header><h1>Trust by domain</h1>'+
  '<p>Can history lose its value in one domain and regain it in another? Memoria sees only the outcomes of its own choices. Each domain contains two topics.</p>'+
  radios+Object.keys(panels).map(panel).join('')+
  '<details><summary>What the readers knew</summary><p>Local readers knew the topic pairs. Prior global used the previous policy. New global pooled all eight topics with the new settings. Wrong pairs linked unrelated topics. The equal blend stayed at 50%. All readers had the same one-probe limit.</p>'+
  '<p>A contributor counted as neglected if the reference alarm skipped it for 32 rounds. Adoption required five visits in eight consecutive rounds within 128 rounds after improvement. Intervals resample whole networks 10,000 times.</p></details>'+
  '<small>Offline simulation · Four domains · Eight topics · One grade per topic</small></main></html>'
fs.writeFileSync('build/DomainTrust.html',html)
