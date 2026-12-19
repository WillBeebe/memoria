'use strict'
// Dispatch the selected prefixes in groups of at most eight. No request
// crosses a shard. The callback consumes its borrowed indices synchronously.
// Keep the original task IDs, endpoint IDs and time when fetching evidence.
function schedule(counts,visit,shard=256){
  if(!(counts instanceof Uint8Array)||typeof visit!=='function'||!Number.isSafeInteger(shard)||shard<1)
    throw Error('invalid batch parameters')
  if(counts.some(n=>n>128)) throw Error('prefix exceeds task cap')
  const length=new Uint8Array(129), buckets=Array.from({length:129},()=>new Uint32Array(8))
  const used=new Uint8Array(129), present=new Uint8Array(129)
  let batches=0,work=0
  function send(q){
    visit(q,buckets[q].subarray(0,length[q]))
    batches++
    work+=q
    length[q]=0
  }
  for(let start=0;start<counts.length;start+=shard){
    const end=Math.min(start+shard,counts.length)
    let k=0
    for(let i=start;i<end;i++){
      const q=counts[i]
      if(!q) continue
      if(!present[q]){used[k++]=q;present[q]=1}
      buckets[q][length[q]++]=i
      if(length[q]===8) send(q)
    }
    for(let j=0;j<k;j++){
      const q=used[j]
      if(length[q]) send(q)
      present[q]=0
    }
  }
  return {batches,work}
}
module.exports={schedule}
