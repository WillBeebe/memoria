'use strict'
const {execFileSync}=require('node:child_process')
const fs=require('node:fs')
const {readout}=require('./build.cjs')
const {open}=require('./reader.cjs')
const assert=require('node:assert/strict')
assert(process.argv.includes('--validation'))
const dir='build/handoff/validation/'
const read=f=>fs.readFileSync(f,'utf8')
const data=f=>JSON.parse(read(dir+f))
const {queries}=data('cases.json')
const {versions}=data('manifest.json')
const {methods}=data('score.json')
const logits=readout('bare').out
const rows=[1,2,4,8,16].map(n=>{
  const v=versions[n],bank=open(read(dir+v.file),v.sha256)
  const changed=t=>queries.filter(({cell,history,key})=>{
    const {prediction,votes}=bank.read(Math.floor(cell/9),history,logits.get(key),t)
    return votes.indexOf(Math.max(...votes))!=='ABC'.indexOf(prediction)
  }).length
  return [n,methods.bare.correct,...['numeric','soft','teacher','observed','swap'].map(k=>methods[k+n].correct),
    changed(1),changed(8),methods['mismatch'+n].correct]
})
const source=read('handoff/view.fari').replace('# DATA',
  ['fn start()',...rows.flat().map((v,i)=>'    set cells('+i+') = '+v),'end'].join('\n'))
fs.writeFileSync('build/chart.fari',source)
const compile=(type,file)=>execFileSync(process.env.FARIC||'../fari/games/tell/build/faric',[type,file],{encoding:'utf8'})
fs.writeFileSync('build/chart-theme.fari',read('theme.fari').replace(/end\s*$/, '')+`
rule ".sizes"
    grid_template_columns = "repeat(5, 1fr)"
end
rule ".weights"
    grid_template_columns = "repeat(2, 1fr)"
end
rule ".datum"
    margin_bottom = "14px"
end
rule ".track"
    grid_template_columns = "repeat(48, 1fr)"
end
rule ".mark"
    height = "7px"
end
rule ".choice"
    flex_wrap = "wrap"
end
rule "h1"
    font_size = "clamp(34px, 5vw, 52px)"
end
end
`)
const code=compile('game','build/chart.fari'),css=compile('css','build/chart-theme.fari')
fs.writeFileSync('build/chart.cjs',code)
const g=require('../build/chart.cjs')()
for(const [level,row] of rows.entries())for(const mode of [0,1]){
  g.amount(level)
  g.mode(mode)
  assert.equal(g.size(level),row[0])
  assert.deepEqual([0,1,2,3,4].map(k=>g.points(k)),[row[1],row[2+mode],row[4],row[5],row[mode?9:6]])
  assert.equal(g.score(7+mode),row[7+mode])
}
fs.writeFileSync('build/Handoff.html','<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Memoria · The numeric handoff</title><style>'+css+'</style><body><script>'+code+'</script></body></html>')
