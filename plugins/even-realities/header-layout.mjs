import {normalizeAIIconPosition} from './ai-status-icon.mjs';
import {getTextWidth} from '@evenrealities/pretext';
function fit(text,maxWidth,suffix=''){
 if(getTextWidth(text+suffix)<=maxWidth)return text+suffix;
 const chars=Array.from(text);while(chars.length && getTextWidth(chars.join('')+'…'+suffix)>maxWidth)chars.pop();return chars.join('')+'…'+suffix;
}
// Three 24px bitmaps share the existing 27px header. Clock starts at x=400.
export function headerLayout(translate,{trigger='',source='auto',target='ko',iconOnly=false,iconPosition=552,mode=''}={}){
 if(!translate && iconOnly){const stateIconX=normalizeAIIconPosition(iconPosition),left=stateIconX>=276;return {iconOnly:true,prefix:{x:0,width:1,content:' '},wake:{x:1,width:1,content:' '},modeIconX:0,micIconX:0,stateIconX,x:left?0:stateIconX+28,width:left?stateIconX-4:548-stateIconX,key:'ai-status-icon-'+stateIconX};}
 source=String(source || 'auto');target=String(target || 'ko');trigger=String(trigger || '');
 const prefix={x:0,width:Math.ceil(getTextWidth('['))+2,content:'['};
 const modeIconX=prefix.width+2;
 const tail=translate?fit(`] ${source.toUpperCase()}→${target.toUpperCase()}`,170):mode==='chat'?fit('채팅',156,']'):fit(trigger,156,']');
 const wake={x:modeIconX+28,width:Math.max(20,Math.ceil(getTextWidth(tail))+2),content:tail};
 const micIconX=wake.x+wake.width+4,stateIconX=micIconX+28,x=stateIconX+28,width=396-x;
 return {prefix,wake,modeIconX,micIconX,stateIconX,x,width,key:JSON.stringify([translate,mode,tail,modeIconX,micIconX,stateIconX])};
}

// Share the bracket and wake label only on dense two-card pages. Preserve the
// bitmap gap using the same glyph metrics as the normal header.
export function stackedHeaderLabel(layout){
 let content=layout.prefix.content;
 const gap=layout.wake.x-layout.prefix.x;
 while(getTextWidth(content+' ')<=gap)content+=' ';
 return {xPosition:layout.prefix.x,width:layout.wake.x+layout.wake.width-layout.prefix.x,content:content+layout.wake.content};
}
