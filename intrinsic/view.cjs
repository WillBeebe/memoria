// A static, offline report with native controls and Fari-compiled styles.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=f=>fs.readFileSync(f,'utf8')
const file='build/interest.fari'
fs.mkdirSync('build',{recursive:true})
fs.writeFileSync(file,read('theme.fari').replace(/end\s*$/,'')+read('intrinsic/view.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
const worlds={changing:'All shifts',silent:'Silent',abrupt:'Abrupt',gradual:'Gradual',stable:'Stable'}
const names={alarm:'Alarm alone',hybrid:'Periodic check',oldestTrial:'Oldest first',noAgeTrial:'No age',learned:'Short memory',lifelong:'Lifetime counts'}
const fmt=n=>n.toLocaleString('en-US')
const pct=(n,t,p=2)=>(100*n/t).toFixed(p)+'%'
const point=x=>(x>0?'+':'')+x.toFixed(3).replace('-','−')
const interval=([d,lo,hi])=>point(d)+' points (95% interval '+point(lo)+' to '+point(hi)+')'
function radio(group,choices){
  return Object.entries(choices).map(([id,title],i)=>{
    const key=group==='panel'?id:group+'-'+id
    return '<input type="radio" name="'+group+'" id="'+key+'" value="'+id+'"'+(i?'':' checked')+
      '><label for="'+key+'">'+title+'</label>'
  }).join('')
}
function panel(id,model,report){
  const {discarded:g}=report
  const keys=['alarm','hybrid','oldestTrial',id==='long'?'learned':'noAgeTrial',model]
  const color=k=>k===model?'b':k==='alarm'?'a':''
  const plot=keys.map((k,i)=>{
    const y=16+i*29,r=g.metrics[k],a=200*r.adopted/g.cases,b=200*r.contact/g.cases
    const fill=k===model?'#85e4d3':k==='alarm'?'#ffcc79':'#a39ac7'
    return '<g transform="translate(0 '+y+')"><text y="5">'+names[k]+'</text>'+
      '<rect x="135" y="-7" rx="3" width="200" height="14" fill="#ffffff12"/>'+
      '<rect x="135" y="-7" rx="3" width="'+b+'" height="14" fill="'+fill+'" opacity=".38"/>'+
      '<rect x="135" y="-7" rx="3" width="'+a+'" height="14" fill="'+fill+'"/>'+
      '<text x="408" text-anchor="end" y="5" fill="'+fill+'">'+pct(r.adopted,g.cases,1)+'</text></g>'
  }).join('')
  const tables=Object.keys(worlds).map(world=>{
    const s=report[world],delta=s.learnedMinus.alarm
    const rows=keys.map(k=>{
      const r=s.metrics[k]
      return '<tr class="'+color(k)+'"><th scope="row">'+names[k]+'</th><td>'+pct(r.hits,s.rounds*8,3)+
        '</td><td>'+pct(r.probes,s.rounds)+'</td></tr>'
    }).join('')
    return '<section class="world '+world+'"><table><thead><tr><th>Strategy</th><th>Correct</th><th>Rounds probing</th></tr></thead><tbody>'+
      rows+'</tbody></table><p>Accuracy change versus the alarm alone was '+interval(delta)+'.</p></section>'
  }).join('')
  return '<section class="panel '+id+'"><div class="card"><h2>Who came back into use?</h2>'+
    '<p>Of '+fmt(g.cases)+' discarded sources that quietly improved, the alarm adopted <b class="a">'+fmt(g.metrics.alarm.adopted)+
    '</b>. The '+(id==='long'?'lifetime':'short-memory')+' reader adopted <b class="b">'+fmt(g.metrics[model].adopted)+'</b>.</p>'+
    '<svg viewBox="0 0 414 147" class="plot" fill="#fff7e9" font-size="16" role="img" aria-label="Adoption and contact by strategy">'+
    plot+'</svg><p>Solid bars show adoption within 128 rounds. The lighter extension adds sources visited but never adopted in that window. Each track represents 100%.</p>'+
    '<p>Adoption gain versus the alarm was '+interval(g.adoptionLearnedMinus.alarm)+'.</p></div>'+
    '<h2>Accuracy over 10,000 rounds</h2><p>Choose a setting for the accuracy table. Discovery above always uses silent improvements.</p>'+
    radio(id,worlds)+tables+'<details><summary>How the test works</summary><p>Each panel uses 256 different networks and the same five-way comparison format. The 128-round reader uses recent results, peak performance and age. The 512-round reader uses lifetime counts, recent leader performance and age. These horizons measure training payoffs.</p>'+
    '<p>All readers use an error alarm. A periodic check adds one visit every 64 rounds when idle. Oldest first can continue for up to eight visits. Learned trials stop on a miss, promotion, eight visits or an alarm.</p>'+
    '<p>Discarded means the alarm reader skipped that source for the 32 rounds before improvement. Adoption means selecting it at least five times in eight rounds. Each probe replaces one ordinary forecast.</p></details></section>'
}
fs.writeFileSync('build/Intrinsic.html','<!doctype html><html lang="en"><meta charset="utf-8">'+
 '<meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Intrinsic curiosity</title><style>'+css+
 '</style><main class="wrap"><header><span class="brand">MEMORIA / LAB</span><span>16 hidden changes · 8 topics</span></header>'+
 '<h1>When to give someone another try</h1><p>A trusted contributor is still doing well. Can the reader spot a better one without losing accuracy?</p>'+
 radio('panel',{long:'Lifetime · 512 rounds',short:'Original · 128 rounds'})+
 panel('long','lifelong',require('./results/long-score.json'))+panel('short','learned',require('./results/score.json'))+
 '<small>Simulated contributors · One grade per topic · 10,000 paired bootstrap samples</small></main></html>')
