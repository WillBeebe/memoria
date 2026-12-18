'use strict'
const {save,forms,topics,sites,ids,random,shuffle,batch}=require('./common.cjs')
const jobs=batch('topic'),r=random(717121)
const layout=sites.map(site=>topics.map(topic=>{
  const questions=forms[topic].map(form=>{
    const q=form.replace('{site}',site),rows=shuffle(topics,r)
    const job=jobs.add('Which topic is this question primarily asking about?\n'+q+'\n'+
      rows.map((t,i)=>'ABC'[i]+'. '+t).join('\n')+'\nReply with one letter only: A, B or C.',rows)
    return {q,job}
  })
  // Change labels independently of sources, errors and policy choices.
  const labels=Array.from({length:14},()=>{
    const order=shuffle(ids,r)
    return shuffle([0,1,2,3],r).map(j=>order.slice(j).concat(order.slice(0,j)))
  }).flat()
  return {questions,labels}
}))
save('layout',layout)
jobs.publish()
