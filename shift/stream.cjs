'use strict'
// Decisions for the entire tick are constructed before the first grade is read.
const {load,save,topics,ids,batch,replies}=require('./common.cjs')
const {adaptive}=require('./bank.cjs')
const topicChoice=replies('topic'),jobs=batch('pick')
const layout=load('layout'),grades=load('grades')
function update(b,tick,n){
  for(const [d,topic] of topics.entries())
    for(const [j,id] of ids.entries())b.record(topic,id,n,tick[d][j])
}
function decide(b,frozen,incumbents,declared,request,t){
  const {q,job}=request.questions[t%8],options=request.labels[t]
  const topic=topicChoice(job)
  const pick=(width,name=topic)=>name?b.choose(name,ids,width)?.source:null
  function ask(width){
    if(!topic)return null
    const row=options.map(s=>b.profile(topic,s,width))
    const counts=row.map(({hits},i)=>'ABCD'[i]+'='+hits).join(', ')
    return jobs.add('Which forecaster should we consult for this question?\n'+q+
      '\nPast correct predictions out of '+row[0].total+' per forecaster per row:\n'+topic+': '+counts+
      '\nChoose the forecaster with the best record for the relevant topic. Reply with one letter only: A, B, C or D.',options)
  }
  return {topic,window:ask(16),lifetime:ask('all'),bank:{
    guard:topic?incumbents[topic]:null,frozen:topic?frozen.choose(topic,ids,'all').source:null,all:pick('all'),
    w4:pick(4),w8:pick(8),w16:pick(16),w32:pick(32),supplied:pick(16,declared)}}
}
const starts=[]
const streams=grades.map((network,i)=>{
  const warm=adaptive()
  network.history.forEach((tick,t)=>update(warm,tick,t))
  const start=warm.freeze()
  starts.push(start)
  const reader=adaptive(JSON.parse(JSON.stringify(start)))
  const incumbent=Object.fromEntries(topics.map(t=>[t,warm.choose(t,ids,'all').source]))
  function run(b,phase,t0,frozen,current){
    const rows=[]
    for(let j=0;j<network[phase].length;j++){
      const t=j+t0
      rows.push(topics.map((name,d)=>decide(b,frozen,current,name,layout[i][d],t)))
      update(b,network[phase][j],64+t)
      for(const key of topics)current[key]=b.guarded(key,ids,current[key]).source
    }
    return rows
  }
  const before=run(reader,'before',0,warm,incumbent)
  const fork=reader.freeze()
  const broken=adaptive(fork),outage={...incumbent}
  return {before,stable:run(adaptive(fork),'stable',8,reader,{...incumbent}),
    rotate:run(adaptive(fork),'rotate',8,reader,{...incumbent}),fail:run(broken,'fail',8,reader,outage),
    recover:run(broken,'recover',32,reader,outage)}
})
save('start',starts)
save('requests',streams)
jobs.publish()
