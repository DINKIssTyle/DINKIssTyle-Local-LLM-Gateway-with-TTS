const key=text=>String(text || '').normalize('NFC').toLowerCase().replace(/[^\p{L}\p{N}]/gu,'');
const personalHintRecall=/(?:^|[\s"“‘])(?:내|나의|제|제가|우리|저의|저희)(?:\s|(?:가|는|의)\s).{0,35}(?:일정|약속|예약|메모|기록|선호|취향)|(?:저장해\s*둔|저장한|적어\s*둔|기록해\s*둔|지난번에?\s*(?:내가|우리가|제가)).{0,60}(?:내용|메모|기록|약속|일정|말|정했|결정)|\b(?:my|our)\b.{0,50}\b(?:appointments?|schedule|notes?|preferences?|reservations?|saved|previous conversation)\b|\b(?:what|when|where)\b.{0,30}\b(?:did|have)\s+(?:I|we)\b.{0,40}\b(?:say|save|agree|decide|book)\b/iu;
export function allowsHintMemory(task,speech){return personalHintRecall.test(String(task || '')) && personalHintRecall.test(String(speech || ''));}
export function hintChatArtifact(text){return /(?:^|\s)(?:user|assistant|system|developer)\s*[:：]|\[APP TOOL RESULT|다음은\s*직전까지의\s*연속\s*AI\s*대화\s*기록|previous\s+(?:AI\s+)?chat\s+history|Memory candidates:|MEMORY ID:/iu.test(String(text || ''));}
// Reject empty existence/importance claims, not concrete explanatory statements.
// Reject whole non-answers, preserving useful factual uncertainty/limitations.
// This is a final content guard, not a dictionary of accepted topic names.
export function hintContentIssue(text,{topic='',task=''}={}){
 text=String(text || '').trim();if(!text)return 'no_information_value';
 if(hintChatArtifact(text))return 'chat_history_artifact';
 const languageTask=/\b(?:translat(?:e|ion|ions|ing)|pronunciation|romanization|grammar|wording|idiom|usage examples?)\b|번역|발음|문법|용례|영어로|한국어로|일본어로|중국어로/iu.test(task);
 if(!languageTask && /\btranslations?\s+in\s+context\b|\btranslation\s+into\s+[\p{L} -]+\s*[-–—]|\bcontextual\s+translation\s+of\b/iu.test(topic+'\n'+text))return 'translation_example_only';
 if([topic,task].some(title=>key(title) && key(title)===key(text)))return 'heading_only';
 const compact=key(text);
 if(text.length<140 && /(?:이유|방향|원리|목표|방법|의미|개념|비교|정리|정보|설명)$/u.test(text) && compact.length>=8 && [topic,task].some(title=>key(title).includes(compact.slice(0,Math.min(12,compact.length)))))return 'heading_only';
 const sentences=text.split(/(?<=[.!?。！？])\s+|\n+/u).map(v=>v.trim()).filter(Boolean);
 const nonAnswer=sentence=>{
  if(/(?:제공된|주어진|현재의?|해당)\s*(?:대화|전사|문맥|정보|자료).{0,100}(?:알\s*수|어렵|부족|파악|특정|확인할\s*수\s*없)/u.test(sentence))return 'insufficient_context';
  if(/(?:추가|더\s*많은|구체적인)\s*(?:정보|문맥|설명).{0,25}(?:필요합니다|필요하다|제공해|알려\s*주)/u.test(sentence))return 'insufficient_context';
  if(/(?:provided|given|available)\s+(?:context|conversation|information|details).{0,100}(?:insufficient|not enough|cannot|unclear|does not (?:identify|specify))/iu.test(sentence) || /(?:need|require|provide)\s+(?:more|additional)\s+(?:information|context|details)/iu.test(sentence))return 'insufficient_context';
  if(/(?:자세한|더\s*많은|관련|지역별).{0,100}(?:사이트|홈페이지|앱|날씨누리).{0,80}(?:참고|방문|확인|이용).{0,20}(?:바랍니다|하세요|있습니다)/u.test(sentence) || /^(?:please\s+)?(?:visit|refer to|check|see).{0,100}(?:website|site|app).{0,50}(?:details|information|more)/iu.test(sentence))return 'navigation_only';
  if(/[?？]\s*$/u.test(sentence))return 'teaser_or_question_only';
  if(/(?:알아볼까요|알아보겠습니다|알아보아요|알아봅니다|알아보자|살펴볼까요|살펴보겠습니다|살펴보아요|살펴봅니다|살펴보자|소개해\s*드리|소개합니다|정리해\s*(?:보았|봤|드리|드립|봅니다)|궁금하시죠|궁금하신가요|궁금하셨죠)|(?:을|를|에\s*대해|에\s*대하여)\s*(?:다루고\s*있|다룹니다|설명하고\s*있|설명합니다|소개하고\s*있|알려\s*드리|알려드립니다|정리했|정리한\s*(?:글|포스팅|내용))|(?:이번\s*(?:글|포스팅|시간|영상)|오늘(?:은)?)\s*(?:에서는|에)\s*.{0,40}(?:알아보|살펴보|정리|소개|다루|설명)|\b(?:let'?s\s+(?:explore|look\s+at|find\s+out|learn|dive\s+into)|in\s+this\s+(?:article|post|guide|blog)|this\s+(?:article|post|guide)\s+(?:covers|explains|discusses|explores))\b/iu.test(sentence))return 'teaser_or_meta_only';
  const remainder=key(sentence).replace(key(topic),'');
  if(/^(?:에대한|관련|에는|에|의)?(?:구체적인|관련된|중요한)?(?:기록|자료|정보|근거|연구)(?:이|가|는|은)?(?:존재합니다|존재함|있습니다|있음|중요합니다|중요함)$/u.test(remainder) || /^(?:there (?:is|are) (?:some )?|\w+ has )(?:information|records|evidence)(?: about .+)?[.!]?$/iu.test(sentence))return 'no_information_value';
  return '';
 };
 const issues=sentences.map(nonAnswer);
 return issues.length && issues.every(Boolean)?issues[0]:'';
}
export function usefulHintText(text,topic=''){return !hintContentIssue(text,{topic});}
// Preserve exact source bytes and complete sentences; never turn a cut snippet
// into a confident statement by merely deleting its ellipsis.
export function completeHintQuote(quote){
  quote=String(quote || '').trim();
  if(!/(?:…|\.{3}|\(truncated\))\s*$/iu.test(quote))return quote;
  const prefix=quote.replace(/(?:…|\.{3}|\(truncated\))\s*$/iu,'');
  const ends=[...prefix.matchAll(/[.!?。！？](?=\s|$)/gu)];
  const last=ends.at(-1);
  return last?prefix.slice(0,last.index+1).trim():'';
}

export function acknowledgementOnly(text){
  const compact=key(text);
  return !!compact && /^(?:(?:네|예|응|어|음|아|맞아요|그렇구나|알겠어|알겠습니다|잘알겠습니다|고마워|감사합니다|고맙습니다)|(?:okay|ok|yes|yeah|hmm|thanks|thankyou|understood))+$/iu.test(compact);
}

// Structural unresolved reference, not a dictionary of accepted/rejected names.
export function unresolvedTermTopic(topic){
  return /^(?:이|그|저)\s+.+(?:하는|되는|한다는|된다는)\s*(?:거|것)(?:[은는이가을를])?$/u.test(String(topic || '').trim());
}

export function unresolvedSpecificTask(need,evidence){
  // An unspecified person's past action is not a general knowledge question.
  // Do not infer their identity or silently invent the missing object.
  return /그(?:분|사람|것|걸|거|장비|제품)/u.test(String(evidence || '')) && /(?:낸|만든|개발한|발명한|등록한|출원한).{0,24}(?:내용|분야|명칭|이름|종류)/u.test(String(need || ''));
}

export function hintTaskIssue(topic,need){
  topic=String(topic || '').trim();need=String(need || '').trim();
  if(Array.from(topic).length>40 || /[.!?。！？]$/u.test(topic) || /(?:합니다|됩니다|입니다|다릅니다|있습니다|없습니다|안되냐|할까요|하나요|모아\s*심어|남아\s*있는\s*것)$/u.test(topic))return 'sentence_topic';
  if(/^(?:definition|meaning|mechanism|comparison|설명|정의|의미|원리)$/iu.test(need))return 'generic_task';
  return '';
}
