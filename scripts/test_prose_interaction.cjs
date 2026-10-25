'use strict';
// Executes the actual source inspect function with controlled CDP-return values; no browser.
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),assert=require('node:assert/strict');
const sourcePath=process.argv[2]||path.join(__dirname,'check_site_interactions.cjs');
const source=fs.readFileSync(sourcePath,'utf8');
const inspectSource=source.slice(source.indexOf('  const inspect ='),source.indexOf('  const navigate ='));
const helperPath=process.argv[3]||(process.argv[2]?null:path.join(__dirname,'lib/prose-interaction.cjs'));
const helper=helperPath?require(path.resolve(helperPath)):{proseProblems:()=>[]};
const rect=(x=10,y=10,width=50,height=20)=>({x,y,width,height});
const diagnostic=()=>({element:rect(),paragraph:rect(0,0,600,100),textRange:{count:1,truncated:false,rects:[rect()]},scroll:{x:0,y:0},padding:[0,0,0,0],margin:[0,0,0,0],sampleMs:1});
const beforeValue=()=>({x:10,y:10,width:50,height:20,transform:'none',opacity:'1',decoration:'underline',color:'rgb(1, 2, 3)',background:'rgba(0, 0, 0, 0)',rail:'blue',hitX:35,hitY:20,hover:false,guideDiagnostic:diagnostic()});
const ownerAfter=value=>({...structuredClone(value),decoration:'none',color:'rgb(3, 2, 1)',background:'rgba(1, 2, 3, 0.1)',hover:true});
async function run({prose=true,before=beforeValue(),after=ownerAfter(before),expected=null,selector=null}){
 const waits=[],calls=[];let reads=0;
 const evaluate=async()=>++reads===1?undefined:reads===2?before:after;
 const call=async(...args)=>{calls.push(args);};
 const delay=async ms=>{waits.push(ms);};
 const make=new Function('call','evaluate','delay','sample','observe','proseProblems',inspectSource+'\nreturn inspect;');
 const inspect=make(call,evaluate,delay,()=>'',false,helper.proseProblems);
 let error=null;try{await inspect(selector||(prose?'.prose p a':'.hero .btn'),prose);}catch(e){error=e.message;}
 assert.deepEqual(waits,[220,240]);assert.equal(calls.length,2);assert.equal(reads,3);
 if(expected===null)assert.equal(error,null);else assert.ok(error&&error.split(', ').includes(expected),`expected ${expected}, got ${error}`);
}
const cases=[];const add=(id,fn)=>cases.push([id,fn]);
add('owner_cue_stationary_accept',()=>run({}));
add('padded_box_stationary_accept',()=>{const b=beforeValue(),a=ownerAfter(b);a.x=2;a.width=66;a.guideDiagnostic.element=rect(2,10,66,20);a.guideDiagnostic.padding=[0,8,0,8];a.guideDiagnostic.margin=[0,-8,0,-8];return run({before:b,after:a});});
add('translated_text_refuse',()=>{const b=beforeValue(),a=ownerAfter(b);a.decoration='underline';a.guideDiagnostic.textRange.rects[0].x+=8;return run({before:b,after:a,expected:'target moved'});});
for(const [id,mutate,expected] of [
 ['structural_box_refused',a=>a.x+=8,'target moved'],['structural_transform_refused',a=>a.transform='matrix(1,0,0,1,8,0)','target moved'],
 ['opacity_refused',a=>a.opacity='.5','target faded'],['pointer_refused',a=>a.hover=false,'pointer missed target']])add(id,()=>{const b=beforeValue();b.decoration='none';const a=ownerAfter(b);mutate(a);return run({prose:false,before:b,after:a,expected});});
add('structural_healthy_accept',()=>{const b=beforeValue();b.decoration='none';return run({prose:false,before:b,after:ownerAfter(b)});});
if(helperPath){
 for(const part of ['element','paragraph','text'])for(const dimension of ['width','height'])add(part+'_zero_'+dimension+'_refused',()=>{const b=beforeValue(),a=ownerAfter(b);const target=part==='text'?a.guideDiagnostic.textRange.rects[0]:a.guideDiagnostic[part];target[dimension]=0;return run({before:b,after:a,expected:'prose geometry unknown'});});
 for(const [id,mutate]of [
  ['infinite_element_refused',a=>a.guideDiagnostic.element.x=Infinity],
  ['null_paragraph_refused',a=>a.guideDiagnostic.paragraph=null],
  ['missing_geometry_refused',a=>delete a.guideDiagnostic],
  ['too_many_fragments_refused',a=>{a.guideDiagnostic.textRange.count=9;a.guideDiagnostic.textRange.rects=Array.from({length:9},()=>rect());}]
 ])add(id,()=>{const b=beforeValue(),a=ownerAfter(b);mutate(a);return run({before:b,after:a,expected:'prose geometry unknown'});});
 add('zero_origins_healthy_accept',()=>{const b=beforeValue();for(const r of [b.guideDiagnostic.element,b.guideDiagnostic.paragraph,...b.guideDiagnostic.textRange.rects]){r.x=0;r.y=0;}return run({before:b,after:ownerAfter(b)});});
 add('structural_rail_refused',()=>{const b=beforeValue();b.decoration='none';const a=ownerAfter(b);a.rail='red';return run({prose:false,selector:'.card',before:b,after:a,expected:'kind rail changed'});});
 for(const [id,mutate] of [['zero_text_refused',a=>a.guideDiagnostic.textRange.rects[0].width=0],['nan_text_refused',a=>a.guideDiagnostic.textRange.rects[0].x=NaN],['empty_text_refused',a=>{a.guideDiagnostic.textRange.count=0;a.guideDiagnostic.textRange.rects=[];}],['truncated_refused',a=>a.guideDiagnostic.textRange.truncated=true],['paragraph_changed_refused',a=>a.guideDiagnostic.paragraph.y+=2],['scroll_changed_refused',a=>a.guideDiagnostic.scroll.y+=2],['count_changed_refused',a=>{a.guideDiagnostic.textRange.count=2;a.guideDiagnostic.textRange.rects.push(rect());}]])add(id,()=>{const b=beforeValue(),a=ownerAfter(b);mutate(a);return run({before:b,after:a,expected:'prose geometry unknown'});});
 for(const [id,mutate] of [['rest_cue_missing_refused',(b,a)=>b.decoration='none'],['hover_underline_refused',(b,a)=>a.decoration='underline'],['color_missing_refused',(b,a)=>a.color=b.color],['tint_missing_refused',(b,a)=>a.background=b.background]])add(id,()=>{const b=beforeValue(),a=ownerAfter(b);mutate(b,a);return run({before:b,after:a,expected:'missing prose cue'});});
 for(const[id,background,expected]of [
  ['modern_srgb_translucent_accept','color(srgb 0.75 0.77 0.81 / 0.05)',null],
  ['modern_srgb_opaque_accept','color(srgb 0.75 0.77 0.81)',null],
  ['modern_srgb_zero_alpha_refused','color(srgb 0.75 0.77 0.81 / 0)','missing prose cue'],
  ['modern_srgb_nonfinite_refused','color(srgb 1e309 0.77 0.81 / 0.05)','missing prose cue'],
  ['modern_srgb_outside_alpha_refused','color(srgb 0.75 0.77 0.81 / 2)','missing prose cue'],
  ['arbitrary_tint_string_refused','color(srgb owner-content)','missing prose cue'],
  ['malformed_rgb_refused','rgb(1, 2, 3, 0.1)','missing prose cue'],
  ['malformed_rgba_refused','rgba(1, 2, 3)','missing prose cue']
 ])add(id,()=>{const b=beforeValue(),a=ownerAfter(b);a.background=background;return run({before:b,after:a,expected});});
 add('prose_transform_refused',()=>{const b=beforeValue(),a=ownerAfter(b);a.transform='matrix(1,0,0,1,8,0)';return run({before:b,after:a,expected:'target moved'});});
 add('sampler_bounded_positive',()=>{const chunk=source.slice(source.indexOf('  const sample ='),source.indexOf('  const inspect ='));const sample=new Function(chunk+';return sample;')();let reads=0;const fragments=new Proxy({length:100},{get(t,k){if(/^\d+$/.test(String(k))){reads++;return rect();}if(k===Symbol.iterator)throw Error('unbounded iteration');return t[k];}});const node={textContent:'PRIVATE_RAW_CANARY',innerHTML:'PRIVATE_HTML_CANARY',closest:s=>s==='p'?{getBoundingClientRect:()=>rect(0,0,600,100)}:null,getBoundingClientRect:()=>rect(),getClientRects:()=>[rect()],matches:()=>false};const style={transform:'none',opacity:'1',backgroundColor:'transparent',borderTopColor:'blue',borderLeftColor:'blue',boxShadow:'none',color:'black',textDecorationLine:'underline',transitionProperty:'none',transitionDuration:'0s',outlineStyle:'none',outlineWidth:'0px',paddingTop:'0px',paddingRight:'0px',paddingBottom:'0px',paddingLeft:'0px',marginTop:'0px',marginRight:'0px',marginBottom:'0px',marginLeft:'0px'};const context={document:{querySelector:()=>node,createRange:()=>({selectNodeContents(){},getClientRects:()=>fragments})},getComputedStyle:()=>style,scrollX:0,scrollY:0,performance:{now:()=>1}};const result=vm.runInNewContext(sample('.prose p a'),context);assert.equal(reads,8);assert.equal(result.guideDiagnostic.textRange.rects.length,8);assert.equal(result.guideDiagnostic.textRange.truncated,true);assert.ok(!JSON.stringify(result).includes('PRIVATE_'));reads=0;vm.runInNewContext(sample('.hero .btn'),context);assert.equal(reads,0);});
}
(async()=>{let failed=0;for(const[id,fn]of cases){try{await fn();console.log(JSON.stringify({id,verdict:'PASS'}));}catch(e){failed++;console.log(JSON.stringify({id,verdict:'FAIL',reason:e.message}));}}console.log(JSON.stringify({cases:cases.length,pass:cases.length-failed,fail:failed,scope:'actual_inspect_seam_fake_no_browser'}));process.exitCode=failed?1:0;})().catch(e=>{console.error(e.message);process.exitCode=2;});
