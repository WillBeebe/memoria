// Offline comparison. Only native HTML controls are needed to explore the panels.
'use strict'
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const {restore}=require('../trust/bank.cjs')
const style='build/domains/skin.fari'
const read=name=>fs.readFileSync(name,'utf8')
fs.writeFileSync(style,read('theme.fari').replace(/end\s*$/,'')+read('domains/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',style],{encoding:'utf8'})
function row(title,left,right){
  return '<div class="result"><span>'+title+'</span><b class="c">'+left+'</b><b class="b">'+right+'</b></div>'
}
function bar(n,total=288){
  return n+' / '+total+'<svg aria-hidden="true" height="6"><rect width="'+(n*100/total)+'%" height="6" fill="currentColor"/></svg>'
}
const header=row('Method','Specialist chosen','Forecast right')
const metric=(name,x)=>row(name,bar(x.specialist),bar(x.correct))
function panel(confirm){
  const load=file=>JSON.parse(read((confirm?'build/domains-new/':'build/domains/')+file+'.json'))
  const {total,domains,letters}=load('score'),a=total.arms,f=load('focus-score')
  const questions=load('requests'),held=load('held'),choices=load('choices'),focused=load('focused')
  const banks=load('banks64').map(x=>restore(x))
  function example(topic){
    const i=held.findIndex(t=>t.topic===topic)
    const {question,label,world}=questions[i],{specialist}=held[i]
    const {topic:guess,full}=choices[i].choices
    const letter=s=>'ABCD'[label.indexOf(s)]??'invalid'
    const records=label.map(s=>letter(s)+' '+banks[world].profile(guess,s).hits).join(' &nbsp; · &nbsp; ')
    const d=domains[topic]
    return '<details><summary>'+topic+' · '+d.topic+'/96 topics recognized</summary><p>First case in this domain</p><h2>'+question+'</h2>'+
      '<p>Qwen selected <strong>'+guess+'</strong>. Here is the number each source got right in 64 previous events.</p><p class="a">'+records+'</p>'+
      row('Whole table',letter(full),'')+row('One row',letter(focused[i].full),'')+row('Fari lookup',letter(choices[i].hybrid),'')+
      '<p>The simulated specialist in this case was '+letter(specialist)+'. The model could only see the counts.</p></details>'
  }
  return '<section class="panel '+(confirm?'new':'first')+'"><div class="card"><h2>'+Object.keys(domains).join(' · ')+'</h2>'+
    '<p>Each method has 288 chances. A specialist can still be wrong, and another contributor can get a forecast right.</p>'+header+
    metric('Qwen · pooled',a.pooled)+metric('Qwen · full table',a.full)+metric('Qwen · one row',f.full)+metric('Qwen + Fari',a.hybrid)+
    row('Majority vote','—',bar(total.vote))+
    '<p>Qwen identified the topic '+total.topic+' times. The one-row method asks Qwen again using just that topic’s history. Fari can make the same lookup after the first call.</p></div>'+
    '<details open><summary>How much history helped?</summary>'+row('Past events','Specialist chosen','Forecast right')+
    metric('4 per topic',f.four)+metric('16 per topic',f.sixteen)+metric('64 per topic',a.hybrid)+
    '<p>The same Qwen topic predictions feed all three Fari lookups.</p></details>'+
    '<details><summary>Did the letter on a source matter?</summary><p>We changed A–D labels and asked the same questions again. More matching choices mean less dependence on labels.</p>'+
    row('Same source','Full table','One row')+row('After relabeling',bar(total.sameSource),bar(f.sameSource))+
    row('Chose D',letters.full.D,f.letters.D)+
    '<p>Each letter was the correct specialist exactly 72 times. Invalid answers score zero.</p></details>'+
    '<h2>Inside a decision</h2><p>Open a topic to see the first question and each reader’s choice.</p>'+
    Object.keys(domains).map(example).join('')+'</section>'
}
fs.writeFileSync('build/Domains.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Domain expertise</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA / EXPERTISE</div><span>Qwen3 8B · Fari</span></header><h1>Who should answer?</h1><p>Four anonymous contributors. Three specialties. A fresh reader sees past results and chooses a source before seeing its forecast. Switch experiments to compare how it handled different topics.</p><input type="radio" name="run" id="new" checked><label for="new">Confirmation</label><input type="radio" name="run" id="first"><label for="first">First experiment</label>'+panel(true)+panel(false)+'<small>Recorded Qwen3 8B responses. Each experiment uses 12 simulated networks with deliberately different expertise. The same underlying events are shared across methods. The one-row method was developed on the first set.</small></main></html>')
