// Offline charts from frozen aggregates, with native controls and Fari CSS.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=path=>fs.readFileSync(path,'utf8')
const extend=path=>read(path).replace(/end\s*$/,'')
const report=require('./results/score.json')
const path='build/adaptive.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(path,extend('theme.fari')+extend('targeting/view.fari')+read('adaptive/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',path],{encoding:'utf8'})
const fmt=x=>x.toLocaleString('en-US'),pct=(n,d,p=1)=>(100*n/d).toFixed(p)+'%'
const signed=x=>(x>0?'+':'')+x.toFixed(3).replace('-','−')
const names={alarm:'Alarm',lifelong:'Lifetime',targeted:'Targeted',fixedR:'Recurring',fixedU:'Random',fixedHalf:'Equal blend',adaptive:'Adaptive'}
function controls(group,labels){
  return Object.entries(labels).map(([id,title],i)=>
    '<input type="radio" name="'+group+'" id="'+id+'" value="'+id+'"'+(i?'':' checked')+'>'+
    '<label for="'+id+'">'+title+'</label>').join('')
}
function bar(label,value){
  return '<div class="data"><span>'+label+'</span><strong class="b">'+value.toFixed(1)+'%</strong></div>'+
    '<svg aria-hidden="true"><rect y="3" width="100%" height="12" rx="4" fill="#ffffff16"/>'+
    '<rect y="3" width="'+value+'%" height="12" rx="4" fill="#85e4d3"/>'+
    '<rect x="50%" width="2" height="18" fill="#fff7e9"/></svg>'
}
function shift(key){
  const {pre,post,initiallyOld:s,all,movement}=report[key]
  return '<section class="shift '+key+'">'+bar('Before the switch',pre)+bar('End of the next period',post)+
    '<p>The weight on recurring expertise '+(key==='toR'?'rose':'fell')+' by '+movement[0].toFixed(1)+
    ' points (95% interval '+movement[1].toFixed(1)+' to '+movement[2].toFixed(1)+').</p>'+
    '<p>When the reader previously favored the old pattern, it favored the new one within 2,000 rounds in <b class="b">'+
    s.within+' of '+s.n+' cases ('+pct(s.within,s.n)+')</b>. Mean delay was '+fmt(Math.round(s.delay))+' rounds.</p>'+
    '<small>Across all switches, including early preferences for the new rule, '+all.within+' of '+all.n+
    ' crossed halfway. The bars average the last 512 rounds of each period. The line marks equal weight.</small></section>'
}
function scenario(key){
  const {rounds,totals,change}=report[key]
  const rows=Object.entries(names).map(([m,name])=>{
    const v=totals[m]
    return '<tr><th scope="row">'+name+'</th><td>'+pct(v.hits,8*rounds,3)+'</td><td>'+pct(v.adopted,v.cases)+
      '</td><td>'+pct(v.probes,rounds)+'</td></tr>'
  }).join('')
  const diff=totals.adaptive.hits-totals.fixedHalf.hits, [delta,lo,hi]=change.fixedHalf
  return '<section class="scenario '+key+'"><div class="data"><span>Correct vs equal blend</span><strong class="'+
    (diff>0?'b':'a')+'">'+(diff<0?'−':'+')+fmt(Math.abs(diff))+'</strong></div>'+
    '<table><thead><tr><th>Reader</th><th>Correct</th><th>Adopted</th><th>Probed</th></tr></thead><tbody>'+rows+
    '</tbody></table><p>On '+fmt(rounds*8)+' decisions, adaptive accuracy changed by '+signed(delta)+
    ' percentage points versus the equal blend (95% interval '+signed(lo)+' to '+signed(hi)+').</p>'+
    '<small>Adaptive adopted '+fmt(totals.adaptive.adopted)+' of '+fmt(totals.adaptive.cases)+
    ' neglected improvements. The equal blend adopted '+fmt(totals.fixedHalf.adopted)+'. Probed is the share of rounds with an exploratory visit.</small></section>'
}
const cases={mixed:'Both orders',RUR:'Repeat → random → repeat',URU:'Random → repeat → random',R:'Always repeat',U:'Always random'}
const html='<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">'+
  '<title>Memoria · When expertise changes</title><style>'+css+'</style><main class="wrap"><header><span class="brand">MEMORIA</span>'+
  '<span>256 networks · 10,000 rounds each</span></header><h1>When does the past still help?</h1>'+
  '<p>Sometimes the same contributor improves again. Sometimes anyone can. Memoria weighs two learned rules for whom to revisit, using only grades from contributors it chose.</p>'+
  '<div class="card"><h2>Weight on recurring expertise</h2><p>Switch dates were hidden. Select the new pattern.</p>'+
  controls('direction',{toU:'Now random',toR:'Now recurring'})+shift('toU')+shift('toR')+'</div>'+
  '<div class="card"><h2>What changed in practice?</h2><p>Compare the two switching orders and the controls that never switched.</p>'+
  controls('schedules',cases)+Object.keys(cases).map(scenario).join('')+'</div>'+
  '<details class="note"><summary>How to read these results</summary><p>Recurring and random are fixed rules learned on separate versions of training histories. Equal blend always gives each rule 50%. The adaptive reader changes their weights. Lifetime and targeted are earlier Memoria readers.</p>'+
  '<p>Only future improvements change at a switch. Current improvements last until their own reversal. A crossing is the first full 128-round window after a switch favoring the new rule. Misses count as 2,000 rounds. A crossing can be temporary.</p>'+
  '<p>The alarm reader defines neglect by 32 rounds without a visit. Adoption requires five visits in eight rounds within 128 rounds of improvement. Intervals resample whole networks 10,000 times.</p></details>'+
  '<small>Offline simulation · Eight topics · One grade per topic in each round</small></main></html>'
fs.writeFileSync('build/Adaptive.html',html)
