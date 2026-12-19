// Collect the complete finite observation table before simulating any networks.
'use strict'
const fs=require('node:fs')
const {chat,sha}=require('../retrieve/infer.cjs')
const root='build/curiosity/'
const ages=['1 to 3','4 to 7','8 to 15','16 to 31','32 or more']
function key(top,other,bucket,reverse){return [top,other,bucket,reverse].join('/')}
function make(){
  const prompts=new Map(),keys={}
  for(let a=0;a<=8;a++)for(let b=0;b<=a;b++)for(let k=-1;k<5;k++)for(let r=0;r<2;r++){
    const first='Current leader, correct '+a+' of its last 8 forecasts.'
    const second='Challenger, correct '+b+' of its last 8 forecasts.'+
      (k<0?'':' Last consulted '+ages[k]+' rounds ago.')
    const prompt=chat('Choose one forecaster for this round. Your goal is to maximize correct forecasts over many rounds. Skills sometimes change without warning. You only learn if the one you consult was right.\nA. '+
      (r?second:first)+'\nB. '+(r?first:second)+'\nWho do you consult now? Reply only A or B.')
    const id=sha(prompt)
    prompts.set(id,prompt)
    keys[key(a,b,k,r)]=id
  }
  fs.mkdirSync(root,{recursive:true})
  const raw=[...prompts].sort(([a],[b])=>a<b?-1:1).map(x=>JSON.stringify(x)+'\n').join('')
  fs.writeFileSync(root+'keys.json',JSON.stringify(keys)+'\n')
  fs.writeFileSync(root+'policy.in',raw)
  console.log(prompts.size,sha(raw))
}
if(require.main===module)make()
module.exports={key}
