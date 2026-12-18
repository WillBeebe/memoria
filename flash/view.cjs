'use strict'
// Offline report with native controls. Only the short noun responses are displayed.
const fs=require('node:fs')
const {execFileSync}=require('node:child_process')
const read=f=>fs.readFileSync(f,'utf8')
const json=f=>JSON.parse(read('build/flash/'+f+'.json'))
const scores=json('score'),keys=json('keys')
const models=['qwen','deepseek']
const escape=s=>s.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;')
const answers=models.map(m=>read('flash/results/'+m+'.jsonl').trim().split('\n').map(s=>JSON.parse(s)[3]))
const classes=['c','b']
const line=(label,values)=>'<div class="line"><span>'+label+'</span>'+values.map((v,i)=>'<b class="'+classes[i]+'">'+v+'</b>').join('')+'</div>'
const headings=line('Reader',['Qwen 8B','DeepSeek'])
function group(suffix){
  const runs=models.map(m=>scores[m+suffix])
  const isolated=[['One noun','singleTop1',96],['First ranked','rankTop1',96],['In top three','rankAny',96],['Directions','directions',4],['Correct chains','correctArrow',81]]
  const tasks=isolated.map(([name,key,n])=>line(name,runs.map(r=>r.isolated[key]+'/'+n))).join('')
  const panels=['reworded','original'].map((k,i)=>{
    const rows=[['One choice','first'],['12 paths alone','blank'],['Other receipts','shifted'],['12 + receipts','twelve']]
    return '<section class="card"><h2>'+(i?'Original':'Reworded')+' clues</h2>'+headings+
      rows.map(([name,key])=>line(name,runs.map(r=>r[k][key].exact+'/128'))).join('')+
      line('Clean receipts',runs.map(r=>r[k].twelve.cleanHits+'/'+r[k].twelve.clean))+
      line('Gained / lost',runs.map(r=>'+'+r[k].twelve.recovered+' / −'+r[k].twelve.lost))+
      line('Both directions',runs.map(r=>r[k].twelve.pairs+'/64'))+
      line('End to end',runs.map(r=>r[k].twelve.joint+'/384'))+'</section>'
  }).join('')
  const note=suffix?'The follow-up gave clipped answers more time, accepted leading option letters and extracted the first complete chain, including chains with extra text or steps.':'The primary test allowed 20 new tokens. An explanation instead of a single direction letter invalidates that branch. An extra state invalidates a chain.'
  return '<div class="'+(suffix?'extended':'strict')+'"><p>'+note+'</p>'+panels+'<section class="card"><h2>Isolated questions</h2>'+headings+tasks+'</section></div>'
}
const cases=keys.flatMap(({kind,key},i)=>kind==='rank'?['<div class="case">'+escape(key)+answers.map((r,j)=>'<span class="'+classes[j]+'">'+['Qwen','Flash'][j]+' · '+escape(r[i])+'</span>').join('')+'</div>']:[]).join('')
const file='build/flash/skin.fari'
fs.writeFileSync(file,read('theme.fari').replace(/end\s*$/,'')+read('flash/skin.fari'))
const css=execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',['css',file],{encoding:'utf8'})
fs.writeFileSync('build/Flash.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Reader comparison</title><style>'+css+'</style><main class="wrap"><header><div class="brand">MEMORIA &nbsp; / &nbsp; READERS</div><small>4,096 cards · 12 paths</small></header><h1>Qwen 8B and DeepSeek Flash</h1><p>Compare Qwen3 8B with the Tencent DeepSeek Flash alias. Both ranked the same terms and followed the same shipment network. Gained and lost compare twelve paths before and after applying noisy receipts. End to end requires every address and every state to be right.</p><input type="checkbox" id="loose"><label for="loose"> Show the longer, more forgiving follow-up</label>'+group('')+group('-extended')+'<details><summary>Explore all 96 ranked noun responses</summary>'+cases+'</details><p>64 paired roots per wording. Each search is reused for three starts. These synthetic outcomes share a small set of prompts.</p></main></html>')
