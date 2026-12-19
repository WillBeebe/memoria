// Compiled Fari CSS and native inputs keep the saved report self-contained.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const data=require('./results/score.json')
const read=f=>fs.readFileSync(f,'utf8')
const file='build/renewal.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(file,read('theme.fari').replace(/end\s*$/,'')+read('renewal/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const cases={
  changing:['All shifts','Does curiosity return?','Pooled across three changing worlds. Each event affects two of eight topics.'],
  abrupt:['Abrupt','Two sources trade places','The incumbent drops from 78% to 40% while the outsider jumps from 38% to 94%. The next change on that topic reverses the switch.'],
  gradual:['Gradual','The switch takes 16 rounds','The incumbent and outsider change gradually. The next change on that topic reverses the switch.'],
  silent:['Silent','Only one source changes','The incumbent stays at 78%. The outsider alternates between 38% and 94%. Losing a reliable source leaves a much clearer signal than a neglected one getting better.'],
  stable:['Stable','No change in skill','The dates and topics are identical to the changing worlds. Every alarm here is a false alarm for a skill change.']}
const names={alarm:'Error alarm',stop96:'Stop at 96',shifted:'Shifted timing',risk:'Every round',
  periodic:'Every 64th',hybrid:'Alarm + periodic',none:'No probes'}
const pct=(k,n,d=1)=>(100*k/n).toFixed(d)+'%'
const plus=x=>(x>=0?'+':'')+x.toFixed(2)
function chart(r){
  const bars=r.probesBy32.map((n,i)=>{
    const v=100*n/(32*r.topics),x=49+42*i,h=6.7*v
    const color=i<2?'#aca0df':i<4?'#85e4d3':'#669d9d'
    return '<rect x="'+x+'" y="'+(168-h)+'" width="33" height="'+h+'" rx="3" fill="'+color+
      '"><title>Rounds '+(32*i-64)+' to '+(32*i-33)+', '+v.toFixed(2)+'%</title></rect>'+
      '<text x="'+(x+16.5)+'" y="'+(160-h)+'" text-anchor="middle">'+v.toFixed(1)+'</text>'
  }).join('')
  const lines=[0,10,20].map(y=>'<text x="40" y="'+(173-6.7*y)+'" text-anchor="end">'+y+'%</text>'+
    '<path stroke="#ffffff30" d="M45 '+(168-6.7*y)+'h420"/>').join('')
  const axis=[-64,0,64,128,192,256].map((t,i)=>'<text x="'+(45+84*i)+'" y="192" text-anchor="middle">'+t+'</text>').join('')
  return '<svg class="plot" viewBox="0 0 485 202" role="img" font-size="15" fill="#d3dcdf" aria-label="Probes as a percent of visits on marked topics, in 32-round intervals">'+lines+bars+
    '<path stroke="#ffcc79" stroke-dasharray="4 3" d="M129 15V172"/>'+axis+'</svg>'
}
function panel(key){
  const {metrics,pairedPoints,runs}=data[key],r=metrics.alarm.aligned
  const [d,lo,hi]=pairedPoints['alarm-stop96']
  const rows=Object.entries(names).map(([id,title])=>{
    const m=metrics[id]
    return '<tr class="'+(id==='alarm'?'b':id==='shifted'?'a':'')+'"><th scope="row">'+title+
      '</th><td>'+pct(m.hits,80000*runs,2)+'</td><td>'+pct(m.probes,10000*runs,2)+'</td>'+
      (key==='stable'?'':'<td>'+pct(m.aligned.adopted,r.topics)+'</td>')+'</tr>'
  }).join('')
  const silent=key==='silent'?'<p><b class="a">Which direction?</b> When the outsider improved, '+
    pct(metrics.alarm.improved.early,metrics.alarm.improved.topics)+' triggered an alarm in 64 rounds. When its skill fell, '+
    pct(metrics.alarm.reverted.early,metrics.alarm.reverted.topics)+' did.</p>':''
  return '<section class="study '+key+'"><div class="card"><h2>'+cases[key][1]+'</h2><p>'+cases[key][2]+
    '</p><p>Share of marked topics starting a new burst in each 64-round window</p><div class="stats">'+
    '<div>Before<b class="c">'+pct(r.before,r.topics)+'</b></div><div>After<b class="b">'+pct(r.early,r.topics)+'</b></div>'+
    '<div>Other topics¹<b>'+pct(metrics.alarm.unaffectedEarly,runs*15*6)+'</b></div></div>'+
    '<div class="series">How often did the reader probe?</div>'+chart(r)+
    '<p>Percent of visits to marked topics spent exploring. Each bar spans 32 rounds. The gold line marks the event. ¹ Other topics use the same 64 rounds after each event.</p>'+silent+'</div>'+
    '<h2>All 10,000 rounds</h2><table><thead><tr><th>Strategy</th><th>Correct</th><th>Probe use</th>'+
    (key==='stable'?'':'<th>Adopted</th>')+'</tr></thead><tbody>'+rows+'</tbody></table>'+
    '<p>The alarm gained '+plus(d)+' percentage points versus stopping after round 96 (paired 95% interval '+plus(lo)+' to '+plus(hi)+').</p>'+
    '<details><summary>How to read the comparison</summary><p>Every strategy except no probes shares the same initial 96 rounds. After that, errors can trigger 12 visits to alternative sources, followed by 64 rounds of cooldown. Probe use counts rounds with one forced visit. The shifted control moves the entire alarm schedule in time while preserving its visits per topic. It uses a completed run and cannot make live decisions.</p>'+
    '<p>The chart uses events 2–16. Adoption requires choosing the new best source at least five times in an eight-round window within 128 rounds. A reader may also switch after ordinary mistakes.</p></details></section>'
}
const inputs=Object.entries(cases).map(([id,[name]],i)=>'<input type="radio" name="case" id="'+id+
  '"'+(i?'':' checked')+'><label for="'+id+'">'+name+'</label>').join('')
fs.writeFileSync('build/Renewal.html','<!doctype html><html lang="en"><meta charset="utf-8">'+
 '<meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Returning curiosity</title><style>'+css+
 '</style><main class="wrap"><header><span class="brand">MEMORIA / LAB</span><span>256 networks · 16 events</span></header>'+
 '<h1>When to explore again</h1><p>The reader sees one grade per topic. Can a run of errors tell it when to revisit a source it set aside?</p>'+
 inputs+Object.keys(cases).map(panel).join('')+'<small>Simulated contributors · Paired futures · 10,000 bootstrap samples</small></main></html>')
