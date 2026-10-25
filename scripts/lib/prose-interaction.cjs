'use strict';
// Layout fragments, not painted glyphs. Unknown or truncated evidence refuses.
const rectKeys=['x','y','width','height'];
const finite=value=>typeof value==='number'&&Number.isFinite(value);
const rectangle=value=>value&&rectKeys.every(key=>finite(value[key]))&&value.width>0&&value.height>0;
const changed=(a,b)=>rectKeys.some(key=>Math.abs(a[key]-b[key])>.1);
function valid(value){
 return value&&rectangle(value.element)&&rectangle(value.paragraph)&&
  value.scroll&&finite(value.scroll.x)&&finite(value.scroll.y)&&
  value.textRange&&Number.isInteger(value.textRange.count)&&value.textRange.count>0&&value.textRange.count<=8&&
  value.textRange.truncated===false&&Array.isArray(value.textRange.rects)&&
  value.textRange.rects.length===value.textRange.count&&value.textRange.rects.every(rectangle);
}
const number='[+-]?(?:\\d+(?:\\.\\d*)?|\\.\\d+)(?:[eE][+-]?\\d+)?';
const legacyTint=new RegExp('^rgb\\(\\s*('+number+'),\\s*('+number+'),\\s*('+number+')\\s*\\)$');
const legacyAlphaTint=new RegExp('^rgba\\(\\s*('+number+'),\\s*('+number+'),\\s*('+number+'),\\s*('+number+')\\s*\\)$');
const srgbTint=new RegExp('^color\\(srgb\\s+('+number+')\\s+('+number+')\\s+('+number+')(?:\\s*/\\s*('+number+'))?\\s*\\)$');
function hasTint(value){
 if(typeof value!=='string'||value.length>256)return false;
 const match=legacyTint.exec(value)||legacyAlphaTint.exec(value)||srgbTint.exec(value);
 if(!match)return false;
 const channels=match.slice(1,4).map(Number),alpha=match[4]===undefined?1:Number(match[4]);
 return channels.every(Number.isFinite)&&Number.isFinite(alpha)&&alpha>0&&alpha<=1;
}
function proseProblems(before,after){
 const problems=[],a=before.guideDiagnostic,b=after.guideDiagnostic;
 if(!valid(a)||!valid(b)||a.textRange.count!==b.textRange.count||changed(a.paragraph,b.paragraph)||
   Math.abs(a.scroll.x-b.scroll.x)>.1||Math.abs(a.scroll.y-b.scroll.y)>.1)problems.push('prose geometry unknown');
 else if(a.textRange.rects.some((value,index)=>changed(value,b.textRange.rects[index])))problems.push('target moved');
 // Owner contract: quiet underline at rest; color and tint replace it on hover.
 if(typeof before.decoration!=='string'||!before.decoration.includes('underline')||after.decoration!=='none'||
   typeof before.color!=='string'||typeof after.color!=='string'||before.color===after.color||
   before.background===after.background||!hasTint(after.background))problems.push('missing prose cue');
 return problems;
}
module.exports={proseProblems};
