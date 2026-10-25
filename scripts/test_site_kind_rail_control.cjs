'use strict';
// Fake DOM/CDP primitives only. Executes actual source sample, inspect and final arm.
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),assert=require('node:assert/strict');
const sourcePath=process.argv[2]||path.join(__dirname,'check_site_interactions.cjs');
const source=fs.readFileSync(sourcePath,'utf8');
const functions=source.slice(source.indexOf('  const sample ='),source.indexOf('  const navigate ='));
const start=source.lastIndexOf("      await navigate('storefront','dark',1280);");
const terminal="      console.log(JSON.stringify({control:'kind rail regression rejected',problems:rail.problems}));";
const end=source.indexOf(terminal,start)+terminal.length;
if(start<0||end<terminal.length)throw Error('actual planted arm missing');
const arm=source.slice(start,end);
const AsyncFunction=Object.getPrototypeOf(async function(){}).constructor;
async function execute(beforeRail,{ignoreMutation=false,wrongDelivery=null,mismatchedBefore=null}={}){
 let hovered=false,rule=null,mutations=0,baseRail=beforeRail;const waits=[],moves=[],logs=[];
 const rectangle={x:10,y:10,width:50,height:20};
 const node={closest:()=>null,getBoundingClientRect:()=>rectangle,getClientRects:()=>[rectangle],scrollIntoView(){},matches:selector=>selector===':hover'&&hovered};
 const style=()=>({transform:'none',opacity:'1',backgroundColor:'white',borderTopColor:'blue',borderLeftColor:hovered&&rule!==null?rule:baseRail,boxShadow:'none',color:'black',textDecorationLine:'none',transitionProperty:'none',transitionDuration:'0s',outlineStyle:'solid',outlineWidth:'3px'});
 const context={document:{querySelector:()=>node,createElement:()=>({textContent:''}),head:{appendChild(element){mutations++;const match=element.textContent.match(/^\.card:hover\{border-left-color:(.+)!important\}$/);if(!match)throw Error('unexpected planted CSS');if(mismatchedBefore!==null)baseRail=mismatchedBefore;if(ignoreMutation)return;rule=wrongDelivery||(match[1]==='var(--accent)'?beforeRail:match[1]);}}},getComputedStyle:style};
 const evaluate=async expression=>vm.runInNewContext(expression,context);
 const call=async(method,event)=>{assert.equal(method,'Input.dispatchMouseEvent');assert.equal(event.type,'mouseMoved');moves.push([event.x,event.y]);hovered=event.x===35&&event.y===20;};
 const delay=async milliseconds=>waits.push(milliseconds);
 const inspect=new Function('call','evaluate','delay','observe','proseProblems',functions+'return inspect;')(call,evaluate,delay,false,()=>{throw Error('unexpected prose branch');});
 const navigate=async(page,palette,width)=>{assert.equal(page,'storefront');assert.equal(palette,'dark');assert.equal(width,1280);hovered=false;rule=null;};
 let error=null;
 try{await new AsyncFunction('navigate','evaluate','inspect','console',arm)(navigate,evaluate,inspect,{log:value=>logs.push(JSON.parse(value))});}catch(e){error=e.message;}
 return{error,mutations,waits,moves,logs};
}
(async()=>{
 let fail=0;const cases=[];const add=(id,fn)=>cases.push([id,fn]);
 for(const[id,before]of [['dark_captured_recipe_rail_control_qualifies','rgb(91, 134, 247)'],['light_captured_recipe_rail_control_qualifies','rgb(43, 87, 212)']])add(id,async()=>{const r=await execute(before);assert.equal(r.error,null);assert.deepEqual(r.waits,[220,240]);assert.deepEqual(r.moves,[[0,0],[35,20]]);assert.equal(r.mutations,1);assert.deepEqual(r.logs,[{control:'kind rail regression rejected',problems:['kind rail changed']}]);});
 if(process.argv.includes('--matching')){
  add('plantedliteral_already_before_refuses_beforemutation',async()=>{const r=await execute('rgb(1, 2, 3)');assert.equal(r.error,'kind rail control: mutation not distinct');assert.equal(r.mutations,0);assert.deepEqual(r.waits,[]);assert.deepEqual(r.logs,[]);});
  add('wrong_color_delivery_refuses',async()=>{const r=await execute('rgb(91, 134, 247)',{wrongDelivery:'rgb(4, 5, 6)'});assert.equal(r.error,'kind rail control: mutation not delivered');assert.equal(r.mutations,1);assert.deepEqual(r.logs,[]);});
  add('mismatched_before_witness_refuses',async()=>{const r=await execute('rgb(91, 134, 247)',{mismatchedBefore:'rgb(7, 8, 9)'});assert.equal(r.error,'kind rail control: mutation not delivered');assert.equal(r.mutations,1);assert.deepEqual(r.logs,[]);});
  add('missing_mutation_refuses',async()=>{const r=await execute('rgb(91, 134, 247)',{ignoreMutation:true});assert.equal(r.error,'kind rail changed: control did not fail');assert.equal(r.mutations,1);assert.deepEqual(r.logs,[]);});
 }
 for(const[id,fn]of cases){try{await fn();console.log(JSON.stringify({id,verdict:'PASS'}));}catch(e){fail++;console.log(JSON.stringify({id,verdict:'FAIL',reason:e.message}));}}
 console.log(JSON.stringify({cases:cases.length,pass:cases.length-fail,fail,scope:'fake_actual_arm_and_inspect_no_browser'}));process.exitCode=fail?1:0;
})().catch(e=>{console.error(e.message);process.exitCode=2;});
