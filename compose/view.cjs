'use strict'
const {execFileSync}=require('node:child_process')
const fs=require('node:fs')
const assert=require('node:assert/strict')
const {dir,save,load,states}=require('./design.cjs')
const {tables}=require('./library.cjs')
const maps=tables(dir),trace=load('trace.json'),score=load('score.json')
const methods=['full','sequence','arrow','controller','lookup']
const lines=['fn start()']
function assign(field,i,v){
  assert(Number.isInteger(v))
  lines.push('    set '+field+'('+i+') = '+v)
}
for(let b=0;b<16;b++)for(const s of states)for(const v of states)for(const i of states)
  assign('memory',b*27+s*9+v*3+i,maps[s][b][v][i])
for(const [i,row] of trace.entries())assign('decisions',i,row.reduce((a,v,k)=>a+v*3**k,0))
for(let h=2;h<=3;h++)methods.forEach((m,k)=>assign('measures',methods.length*(h-2)+k,score.panels[h].readouts[m].correct))
lines.push('end')
const read=file=>fs.readFileSync(file,'utf8')
function spans(choices){
  return choices.map(([expr,text])=>'node span\n    show '+expr+'\n    text "'+text+'"\nend').join('\n')
}
function symbols(test,expr,alphabets){
  return spans(alphabets.flatMap((alphabet,s)=>states.map(i=>[test+' == '+s+' && '+expr+' == '+i,alphabet[i]])))
}
let screen=read('compose/screen.fari')
const fragments={
  START:spans(states.map(i=>['depth == 2 && k == '+i,'Start '+'PQR'[i]])),
  FROM:symbols('j','i',['123','PQR','XYZ']),
  TO:symbols('j','link(j, i)',['PQR','XYZ','ABC']),
  METHODS:spans(['8B · one answer','8B · stage labels','8B · arrows','Fari + local 8B','Fari lookup'].map((t,k)=>['k == '+k,t])),
  GUESS:spans(states.map(i=>['guess(k) == '+i,'ABC'[i]]))
}
for(const [name,part] of Object.entries(fragments))
  screen=screen.replace(new RegExp('^( *)# '+name+'$','m'),(_,padding)=>part.split('\n').map(l=>padding+l).join('\n'))
save('replay.fari',[read('compose/replay.fari'),lines.join('\n'),screen].join('\n'))
save('skin.fari',read('theme.fari').replace(/end\s*$/,'')+read('compose/skin.fari'))
const compile=(type,file)=>execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',[type,dir+file],{encoding:'utf8'})
const game=compile('game','replay.fari'),css=compile('css','skin.fari')
save('replay.cjs',game)
const sim=require('../build/compose/replay.cjs')()
for(let h=2;h<=3;h++){
  sim.setdepth(h)
  methods.forEach((name,k)=>assert.equal(sim.hits(k),score.panels[h].readouts[name].correct))
  for(let b=0;b<16;b++){
    for(let v=0;v<3**h;v++){
      for(let i=0;i<3;i++){
        sim.beginAt(i)
        const idx=(h===2?0:432)+(b*3**h+v)*3+i
        assert.equal(sim.address(),idx)
        assert.deepEqual(trace[idx],methods.map((_,j)=>sim.guess(j)))
        assert.equal(sim.here(3),trace[idx][4])
      }
      for(let j=0;j<h && (v+1)%3**j===0;j++)sim.swap(3-h+j)
    }
    sim.change(1)
  }
}
fs.writeFileSync('build/Compose.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · Routes</title><style>'+css+'</style><body><script>'+game+'</script></body></html>')
console.log('Checked all 1,728 interactive paths against recorded predictions.')
