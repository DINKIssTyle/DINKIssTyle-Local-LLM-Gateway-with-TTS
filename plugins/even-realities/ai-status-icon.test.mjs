import assert from 'node:assert/strict';
import {aiStatusIcon,normalizeAIHeaderLayout,normalizeAIIconPosition,aiIconPositionLabel} from './ai-status-icon.mjs';
import {headerLayout} from './header-layout.mjs';

const active={listening:true,audio:true};
assert.equal(normalizeAIHeaderLayout('status-icon'),'status-icon');
assert.equal(normalizeAIHeaderLayout('bad'),'standard');
assert.equal(aiStatusIcon(active).key,'status-listening');
assert.equal(aiStatusIcon({...active,transcribing:true}).key,'status-transcribing');
assert.equal(aiStatusIcon({...active,working:true,phase:'생각 중 (2초)'}).key,'status-thinking');
assert.equal(aiStatusIcon({...active,working:true,phase:'답변 작성 중'}).key,'mode-ai');
assert.equal(aiStatusIcon({...active,working:true,phase:'프롬프트 처리 중',progress:32}).key,'status-prompt-2');
assert.equal(aiStatusIcon({...active,working:true,phase:'프롬프트 처리 중',progress:100}).key,'status-prompt-8');
assert.equal(aiStatusIcon({...active,working:true,phase:'프롬프트 처리 중'}).key,'status-prompt-unknown');
for(const progress of [NaN,Infinity,'32'])assert.equal(aiStatusIcon({...active,working:true,phase:'프롬프트 처리 중',progress}).key,'status-prompt-unknown');
for(const state of [{},{listening:true,audio:false},{...active,preparing:true},{...active,error:true},{...active,error:true,working:true,phase:'답변 작성 중'}])assert.equal(aiStatusIcon(state).key,'status-warning');
assert.equal(aiStatusIcon({transcribing:true}).key,'status-transcribing','final STT may finish after mic is stopped');

const compact=headerLayout(false,{compact:true});
assert.equal(compact.compact,true);
assert.equal(compact.x,0);
assert.equal(compact.width,576);
assert.equal(compact.showStatus,false);

const standard=headerLayout(false,{compact:false});
assert.equal(standard.compact,false);
assert.equal(standard.x,0);
assert.equal(standard.width,396);
assert.equal(standard.showStatus,true);

assert.equal(headerLayout(true,{compact:true}).showStatus,true,'translation retains clock|battery header');
assert.notEqual(headerLayout(true,{compact:true}).key,compact.key,'translation retains standard header');

for(const invalid of [undefined,null,'',NaN,Infinity,'bad',false])assert.equal(normalizeAIIconPosition(invalid),552);
assert.equal(normalizeAIIconPosition('0'),0);assert.equal(normalizeAIIconPosition('1'),1);assert.equal(normalizeAIIconPosition(-3),0);assert.equal(normalizeAIIconPosition(999),552);
assert.equal(aiIconPositionLabel(552),'우 · 552px');
console.log('PASS: pure-text compact/standard header layout and status helpers');
