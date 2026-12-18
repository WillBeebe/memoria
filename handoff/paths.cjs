'use strict'
const validation=process.argv.includes('--validation')
const sub=validation?'validation/':''
module.exports={validation,dir:'build/handoff/'+sub,results:'handoff/results/'+sub}
