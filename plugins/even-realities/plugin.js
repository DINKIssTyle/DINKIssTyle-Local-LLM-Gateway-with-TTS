import {CHAT_IMAGE_HEIGHT,chatImageContainers,fetchChatImage,splitChatImages} from './chat-images.mjs';
import {StartupSTT} from './startup-stt.mjs';
import {TranslationDirection} from './translation-direction.mjs';
import {isInformationHintPlan} from './hint-policy.mjs';
import {localizeVerifiedHint,hintNeedsLocalization} from './hint-localization.mjs';
import {limitHUDResponse} from './ai-response-limit.mjs';
import {normalizeHUDDimming,hudBrightness,hudPreviewColor,hudLuminance,hudBorderBrightness,hudBorderPreviewColor} from './hud-brightness.mjs';
import {HintAudit, hintProvenance, formatHintHistoryEvent} from './hint-audit.mjs';
import {llmTranslation,stableTranslationPreview} from './llm-translation.mjs';
import {TranslationMetrics} from './translation-metrics.mjs';
import {AudioUpload} from './audio-upload.mjs';
import {validateHintGrounding} from './hint-grounding.mjs';
import {HintStack,hintCardCount,stackedHintPresentation} from './hint-stack.mjs';
import {HintHistory} from './hint-history.mjs';
import {AIChatHistory,formatChatToolLabel,horizontalHUDRule} from './ai-chat-history.mjs';
import {compareHintDuplicate,PreviewIntent,VoiceLatency} from './realtime-hints.mjs';
import {HeadGesture,imuVector,poseSample,makeHeadCalibration,validHeadCalibration,blankHeadPage} from './head-gesture.mjs';
import {HintLifetime,secondsPerHintLine,timedHintLines,hintCountdownWindow,aiTitleLine} from './hint-autoclose.mjs';
import {adaptiveHUD,hintWindow} from './adaptive-hud.mjs';
import {hintPresentation,JEV_ONLY,normalizeHintBudget,requestHintJudgment,suggestedHintJudge,HINT_DECISION_TIMEOUT_MS} from './hint-judge.mjs';
import {DISPLAY_MENU_ID,LANGUAGE_MENU_ID,ROLE_MODEL_MENU_ID,SETTINGS_HUB_MENU_ID,SETTINGS_MENUS,displayHubPicker,languageHubPicker,roleModelHubPicker,roleModelSelectPicker,settingCurrentValue,settingsHubPicker,settingsMenuItems,settingsPickerPage} from './settings-menu.mjs';
import {GlassesInputProcessor,normalizeGlassesInput,inputSegmentOptions,levelDb,GLASSES_THRESHOLDS} from './glasses-input.mjs';
import {aiStatusIcon,normalizeAIHeaderLayout,normalizeAIIconPosition,aiIconPositionLabel} from './ai-status-icon.mjs';
import {headerLayout} from './header-layout.mjs';
import {EnginePreparation,waitForPreparation} from './engine-preparation.mjs';
import {HUDTransport} from './hud-transport.mjs';
import {readFinalTranscription} from './stt-final-stream.mjs';
import {abortableWait} from './abortable-wait.mjs';
import {chatDeadline,chatFailureMessage} from './chat-deadline.mjs';
import {ROLE_MODEL_KEYS,normalizeRoleModels,resolveRoleModel,llmRequestRole,roleModelOptions} from './role-models.mjs';
import {LiveTranslationQueue} from './live-translation.mjs';
import {StableTranslation} from './stable-translation.mjs';
import {TranslationSentence} from './translation-sentence.mjs';
import {TranslationHistory} from './translation-history.mjs';
import {ChatMemory,routeAIUtterance} from './ai-conversation.mjs';
import {localTranslate} from './chrome-translation.mjs';
import {filterSpeakerPCM} from './speaker-filter.mjs';
import { mergeTranslationDisplay, hasCompleteTranslationReplies, translationRepliesMatchLanguages,parseTranslationDisplay, translationReplyText, translationPhoneText } from './translation-display.mjs';
import { directQuestionIntent } from './direct-question.mjs';
import { parseCueResponse, parseHintPlan, hintResultKind, extractHintFact, readHintPlanResponse } from './hint-enrichment.mjs';
import { HintGate,hintActivityTiming } from './hint-gate.mjs';
import { waitForEvenAppBridge, AudioInputSource, OsEventTypeList } from '@evenrealities/even_hub_sdk';
import { normalizeModels } from './model-list.mjs';
import { SpeechSegmenter, mergePCM } from './audio-segments.mjs';
import { KWSClient } from './kws-client.mjs';
import { encodeIMAADPCM } from './adpcm.mjs';
import { modeHeaderText, translationHeaderText, rightAlignedStatusText, hudStatusText, hudNoticeText, withAnimatedDots, extractVisibleAndReasoning, stripSourcesForGlasses, formatToolStatusText, sliceHUDWindow, normalizeGlassesMode, nextGlassesMode, glassesModeMenuIdToMode, targetLanguageLabel, glassesModeShortLabel, glassesModeBadgeText } from './hud-status.mjs';
import { LocalAgreement } from './local-agreement.mjs';
import { requestOneShotLocation } from './one-shot-location.mjs';

/**
 * DKST AI Gateway Plugin for Even Realities G2
 * Powered by @evenrealities/even_hub_sdk
 */

(function () {
  'use strict';

  // --- Configuration & State ---
  const STORAGE_KEY = 'dkst_even_realities_settings';
  let config = {
    serverUrl: DKST_DEFAULT_SERVER_URL || window.location.origin,
    username: '',
    apiKey: '',
    model: '',
    roleModels:{hintDecision:JEV_ONLY},
    hintDecisionAuto:true,
    hintContextTokens:600,
    connectionMode: 'sse',
    conciseMode: true,
    keepToolPreamble: false,
    aiHintMode: true,
    aiForeignTranslation:false,
    hintSensitivity: 'balanced',
    hintWebSearch: true,
    translationLayout:'standard',subtitleLines:2,aiHeaderLayout:'standard',aiIconPosition:552,hudDimEnabled:true,hudDimLevel:1,hudFullTranscript:false,hudFullAI:true,
    hideTranscript:false,captionRetention:0,
    triggerTranscriptOnly:false,
    hintAutoClose:false,
    hintCardCount:1,
    hintSecondsPerLine:3,
    headGestureEnabled:false,
    headGestureCalibration:null,
    glassesMode: 'ai',
    chatInputMode: 'continuous',
    chatScrollUnit: '1',
    confirmBeforeSend: false,
    translateSourceLang: 'auto',
    translateTargetLang: 'ko',
    translateExcludeSelf: true,
    chromeTranslation: true,
    translationEngine: "",
    voiceMode: 'continuous',
    triggerWord: '이븐',
    useKws: true,
    kwsModel: 'en',
    kwsSilenceGate: true,
    audioCodec: 'pcm',
    speechFilter: 'strict',
    sttEngine: 'whisper',
    sttTranscriptMode: 'clean',
    audioInputSource:'glasses',
    glassesInput:{sensitivity:'high',gain:1},
    sttFallback: true,
    speakerScope: 'conversation',
    enableTTS: false,
    authToken: ''
  };

  let activeSttEngine='whisper';
  let activeAudioInputSource=AudioInputSource.Glasses;
  let activeGlassesInput=normalizeGlassesInput(config.glassesInput),activeInputProcessor=new GlassesInputProcessor(activeGlassesInput),lastInputMeterAt=0;
  let bridge = null;
  let settingsEdited = false;
  let pendingNativeSave = false;
  let previousBodyOverflow = '';
  let recordReturnFocus = null;
  let displayReady = false;
  let micBusy = false;
  let capturePreparing = false;
  let captureGeneration = 0;
  let captureAbort = null;
  let captureTask=null,inputSwitchPromise=null;
  let headPaused=false,headResumeWanted=false,headTransition=null,nativeHeadBlank=false;
  let headImuActive=false,headImuWanted=false,headImuPromise=null;
  let headCalibrationPhase='idle',headCapture=null,headNeutral=null,headCalibrationTimer=null;
  const headDetector=new HeadGesture();
  let pendingSettings={}, resumeAfterSettings=false, recognitionEpoch=0;
  let settingsPicker=null, nativePickerKey='',nativeMenuSource='';
  let chatLongPressListening = false;
  let chatHoldListening = false;
  let aiHoldListening = false;
  let aiHoldBuffer = [];
  let aiHoldBytes = 0;
  let aiHoldTimer = null;
  let pendingSendReview = null;
  function clearAIHoldState() {
    aiHoldListening = false;
    aiHoldBuffer = [];
    aiHoldBytes = 0;
    if (aiHoldTimer) { clearTimeout(aiHoldTimer); aiHoldTimer = null; }
  }
  let ignoreNextLongRelease = false;
  const REVIEW_HINT_TEXT = '탭해서 취소 · 길게 탭해서 보내기';
  let pendingMicOpen = null;
  let micStopPromise = null;
  let micMayBeOpen = false;
  const pendingMicCloses = new Set();
  let micCloseUncertain = false;
  const pendingHUD = new Map();
  let statusTimer = null;
  let glassesSN = null;
  let glassesBattery = null;
  let unsubscribeDeviceStatus = null;
  let lastStatus = '';
  let sendingHUD = false;
  const hudTransport = new HUDTransport({onReady:()=>{
    nativeBodyLayoutKey='';nativeHeaderLayoutKey='';nativePickerKey='';nativeHeadBlank=false;
    lastNativeHeaderText='';
    if(displayReady)flushHUD();
  }});
  let isRecording = false;
  let audioBuffer = [];
  let isThinking = false;
  let sessionId = '';
  let recordedBytes = 0;
  let receivedCaptureAudio=false;
  let recordingStarted = 0;
  let lastVoiceFrameAt = 0;
  let captureTimer = null;
  let manualTimer = null;
  let segmenter = null;
  let pendingClips = [];
  let draining = false;
  let sttRetryTimer = null;
  let activeFinalClip = null;
  let activeUtterance = null;
  let pendingPreview = null;
  let previewBusy = false;
  let draftUtteranceId = '';
  let captionFinal = '';
  let captureFailure = '';
  let captionStable = '';
  let captionDraft = '';
  let captionFinalAt=0,captionDraftAt=0,captionExpiryTimer=null;
  let aiTranslatedCaption=null;
  let answerText = '';
  let answerImages = [];
  let answerImagePreviewUrls = [];
  let answerImageRevision = 0;
  let answerImageScope = '';
  let answerTitle = '';
  let answerIsWakeInput=false;
  let wakeInputListening=false;
  let wakeInputName='';
  let wakeInputPrompt='';
  let wakeBlinkOn=true;
  let wakeBlinkTimer=null;
  let answerVoicePrompt='';
  let answerIsHint=false;
  let updatingHintStack=false;
  let answerAutoCloseEligible=false;
  let translationDisplay={translation:'',positive:'',negative:''};
  let translationReplyVersion=0;
  let translationToken=0,translating=false,liveTranslationDraft=false,translationFailure='';
  let answerHoldUntil = 0;
  let answerTimer = null;
  let hintDrainTimer=null;
  let processingAI = false;
  let activeAIJob = null;
  const pendingAI = [];
  const knownAIJobs = new Set();
  let pendingTrigger = false;
  let tapChatPromise=null,tapChatGeneration=0,tapQuestionAfterSequence=null,nextCaptureSequence=0;
  let submittedVoiceSegment='';
  let dismissedQuestionThroughSequence=0;
  const dismissedVoiceSegments=new Set();
  const voiceWakeJobs=new Map();let nextWakeJob=0,lastWakeBrightness=null,previewWakePrompt='';
  function wakeBrightness(){return hudTextBrightness(8);}
  function hudTextBrightness(id){return hudBrightness(id,config,{translate:normalizeGlassesMode(config.glassesMode)==='translate' || (id===4 && !!visibleAITranslation()),wakeActive:!!(previewWakeId || pendingTrigger || aiHoldListening || voiceWakeJobs.size)});}
  function syncHUDDimmingControls(){
    Object.assign(config,normalizeHUDDimming(config));
    els.hudDimEnabled.checked=config.hudDimEnabled;els.hudDimLevel.value=String(config.hudDimLevel);
    els.hudDimLevel.disabled=!config.hudDimEnabled;
    els.hudDimValue.textContent=config.hudDimLevel===0?'최저':`${config.hudDimLevel*25}%`;
    els.hudFullTranscript.checked=config.hudFullTranscript;els.hudFullAI.checked=config.hudFullAI;
  }
  function updateHUDDimming(){
    settingsEdited=true;
    Object.assign(config,normalizeHUDDimming({hudDimEnabled:els.hudDimEnabled.checked,hudDimLevel:els.hudDimLevel.value,hudFullTranscript:els.hudFullTranscript.checked,hudFullAI:els.hudFullAI.checked}));
    syncHUDDimmingControls();renderLiveHUD();persistSettings().catch(console.warn);
  }
  function applyHUDPreviewBrightness(){
    for(const [id,level] of [['hud-status-text',hudTextBrightness(2)],['hud-mode-label',hudTextBrightness(7)],['hud-header-message',hudTextBrightness(3)],['hud-transcript-body',hudTextBrightness(4)]]){
      const el=document.getElementById(id);if(el){el.style.color=hudPreviewColor(level);el.style.textShadow=level===4?'':'none';}
    }
    for(const suffix of ['', '-older'])for(const prefix of ['hud-ai-badge','hud-ai-meta','hud-ai-body']){
      const el=document.getElementById(prefix+suffix);if(el){el.style.color=hudPreviewColor(hudTextBrightness(prefix==='hud-ai-body'?1:9));el.style.textShadow=hudTextBrightness(1)===4?'':'none';}
    }
    if(els.hudScreen){els.hudScreen.style.setProperty('--hud-ai-color',hudBorderPreviewColor(config));els.hudScreen.style.setProperty('--hud-transcript-color',hudPreviewColor(hudTextBrightness(4)));}
  }
  let aiStatusError='';
  let aiIconPositionApplied=null,aiIconPositionTimer=null;
  let lastTranscriptBrightness=null;
  function wakeInputDisplay(name,question='',blinkOn=true){const q=String(question || '').trim();const cursor=blinkOn?'_':' ';return `${name}: ${q?`${q}${cursor}`:cursor}`;}
  function stopWakeBlink(){if(wakeBlinkTimer){clearTimeout(wakeBlinkTimer);wakeBlinkTimer=null;}wakeBlinkOn=true;}
  function scheduleWakeBlink(){
    if(wakeBlinkTimer)return;
    const step=()=>{
      if(!answerIsWakeInput || !wakeInputListening){wakeBlinkTimer=null;wakeBlinkOn=true;return;}
      wakeBlinkOn=!wakeBlinkOn;
      answerText=wakeInputDisplay(wakeInputName,wakeInputPrompt,wakeBlinkOn);
      renderLiveHUD();
      wakeBlinkTimer=setTimeout(step,700);
    };
    wakeBlinkTimer=setTimeout(step,700);
  }
  function setWakeListening(name,question=''){
    answerIsWakeInput=true;wakeInputListening=true;wakeInputName=name;wakeInputPrompt=String(question || '').trim();wakeBlinkOn=true;
    answerTitle=`${name} 질문`;answerText=wakeInputDisplay(name,wakeInputPrompt,true);
    if(els.chatOutput)els.chatOutput.textContent=answerText;
    scheduleWakeBlink();
  }
  function setWakeSubmitted(name,prompt){
    stopWakeBlink();
    answerIsWakeInput=true;wakeInputListening=false;wakeInputName=name;wakeInputPrompt=String(prompt || '').trim();
    answerTitle=`${name} 질문`;answerText=`${name}: ${wakeInputPrompt}`;
    if(els.chatOutput)els.chatOutput.textContent=answerText;
  }
  function finishWakeJob(token){if(token!==undefined)voiceWakeJobs.delete(token);queueHudIcons();}
  let transcriptText = '';
  const transcriptContext = [];
  const chatMemory=new ChatMemory();
  const hintHistory=new HintHistory({maxItems:10});
  const aiChatHistory=new AIChatHistory();
  let chatEpoch=1;
  function chatScope(){return [config.serverUrl,config.username,resolveRoleModel('chat',config)].join('\0');}
  let availableModels=[];
  function aiPresentationText(){return hintLifetime.active?timedHintLines(answerText).join('\n'):answerText;}
  function triggerTranscriptText(){return captionVisible(captionFinalAt)?[...voiceWakeJobs.values()].at(-1) || '':'';}
  function visibleAITranslation(){
    return config.glassesMode==='ai' && config.aiForeignTranslation && aiTranslatedCaption &&
      captionVisible(aiTranslatedCaption.shownAt)?aiTranslatedCaption.text:'';
  }
  function bottomCaptionHidden(){
    if(visibleAITranslation())return false;
    if(!config.hideTranscript)return false;
    return !(config.triggerTranscriptOnly && triggerTranscriptText() && !answerText);
  }
  function hintStackActive(){return config.hintCardCount===2 && answerIsHint && hintStack.cards.length>0 && normalizeGlassesMode(config.glassesMode)==='ai';}
  function subtitleOnly(){return normalizeGlassesMode(config.glassesMode)==='translate' && config.translationLayout==='subtitles';}
  function subtitleLineCount(){return Math.max(1,Math.min(5,Math.round(Number(config.subtitleLines)||2)));}
  function subtitleWindow(){
    // Keep the preceding rows when a streamed sentence wraps. Clearing a full
    // page at this boundary can leave only a Korean ending such as "요.".
    return sliceHUDWindow(translationHistory.text() || translationDisplay.translation || '',Infinity,subtitleLineCount(),570).visibleText;
  }
  function syncTranslationLayoutControls(){
    config.translationLayout=config.translationLayout==='subtitles'?'subtitles':'standard';config.subtitleLines=subtitleLineCount();
    els.translationLayout.value=config.translationLayout;els.subtitleLines.value=String(config.subtitleLines);els.subtitleLines.disabled=config.translationLayout!=='subtitles';
  }
  function clearAnswerImages(){
    answerImages=[];
    for(const url of answerImagePreviewUrls){
      try{URL.revokeObjectURL(url);}catch{}
    }
    answerImagePreviewUrls=[];
    if(els.chatImages){
      els.chatImages.innerHTML='';
      els.chatImages.hidden=true;
    }
  }
  function renderPhoneAnswerImages(blobs=[],captions=[]){
    for(const url of answerImagePreviewUrls){
      try{URL.revokeObjectURL(url);}catch{}
    }
    answerImagePreviewUrls=[];
    if(!els.chatImages || typeof URL?.createObjectURL!=='function' || typeof document?.createElement!=='function')return;
    els.chatImages.innerHTML='';
    const valid=blobs.map((blob,index)=>({blob,caption:captions[index] || '첨부 이미지'})).filter(item=>item.blob);
    if(!valid.length){els.chatImages.hidden=true;return;}
    for(const item of valid){
      const url=URL.createObjectURL(item.blob);
      answerImagePreviewUrls.push(url);
      const img=document.createElement('img');
      img.src=url;
      img.alt=item.caption;
      img.className='chat-image-thumb';
      els.chatImages.appendChild(img);
    }
    els.chatImages.hidden=false;
  }
  function currentBodyLayout(){
    const mode=normalizeGlassesMode(config.glassesMode);
    if(pendingSendReview && pendingSendReview.mode==='chat' && mode==='chat' && !subtitleOnly()){
      return {key:'chat-review',show:true,showTranscript:true,hint:false,borderless:true,height:144,transcriptY:207,transcriptHeight:81,transcriptLines:3,contentLines:5,title:'',titleHeight:0,bodyHeight:144,reviewHintY:174};
    }
    if(pendingSendReview && pendingSendReview.mode==='ai' && mode==='ai' && !subtitleOnly()){
      const titleHeight=33,pad=6,maxContentLines=6;
      const win=sliceHUDWindow(pendingSendReview.prompt,0,maxContentLines,AI_BOX_WIDTH_PX);
      const contentLines=Math.max(1,Math.min(maxContentLines,win.totalLines));
      const bodyHeight=contentLines*27+pad,height=titleHeight+bodyHeight;
      return {key:`ai-review-${height}`,show:true,showTranscript:false,hint:true,height,transcriptY:27+height,transcriptHeight:0,transcriptLines:0,contentLines,title:'전송 확인',titleHeight,bodyHeight,reviewHintY:27+height+3};
    }
    if(answerImages.length && answerImageScope===chatScope() && answerText && !answerIsHint && !answerIsWakeInput && !hudImagesDisabled && (mode==='ai' || mode==='chat') && !subtitleOnly()){
      return {key:`answer-images-${mode}-${answerImageRevision}`,show:true,showTranscript:false,titleHeight:CHAT_IMAGE_HEIGHT,bodyHeight:288-27-CHAT_IMAGE_HEIGHT,contentLines:4,images:answerImages};
    }
    if(subtitleOnly())return {key:`subtitles-${subtitleLineCount()}`,show:true,showTranscript:false,hint:false,borderless:false,height:subtitleLineCount()*27,bodyHeight:subtitleLineCount()*27,titleHeight:0,contentLines:subtitleLineCount(),transcriptLines:0};if(hintStackActive())return stackedHintPresentation(hintStack,bottomCaptionHidden());return adaptiveHUD({mode:normalizeGlassesMode(config.glassesMode),title:answerTitle,hideTitle:answerIsWakeInput,borderless:answerIsWakeInput && wakeInputListening,text:aiPresentationText(),hideTranscript:bottomCaptionHidden()});}
  function aiVisibleLines(){return currentBodyLayout().contentLines || 6;}
  let nativeTranslateLayout=false,nativeHeaderLayoutKey='',nativeBodyLayoutKey='';
  const AI_SCROLL_START_MS = 5000;
  const AI_SCROLL_LINE_MS = 2500;
  // Inner width: 576 - 2 × (2px padding + 1px border).
  const AI_BOX_WIDTH_PX = 570;

  const TRANSCRIPT_WIDTH_PX = 576;
  let aiPhaseTitle = '';
  let aiPhaseDetail = '';
  let aiPhaseStartedAt = 0;
  let aiReasoningPreview = '';
  let aiReasoningStartMs = 0;
  let aiAnimStep = 0;
  let aiAnimTimer = null;
  let aiScrollOffset = 0;
  let aiScrollTimer = null;
  let lastAIHUDContent = '';
  let lastAITitleContent='';
  let lastSecondAITitleContent='',lastOlderBodyHUDContent='';
  let lastTranscriptHUDContent = '';
  let transcriptStatusMessage = '';
  let previewAbortController = null;
  let clipAbortController = null;
  let aiAbortController = null;
  let aiAbortedByModeSwitch = false;
  const MAX_PENDING_CLIPS = 64;
  const MAX_PENDING_AUDIO_BYTES = 32000 * 120; // Pause after two minutes of unsaved PCM.

  // --- DOM Elements ---
  const els = {
    serverUrl: document.getElementById('server-url'),
    btnTestConnection: document.getElementById('btn-test-connection'),
    authUsername: document.getElementById('auth-username'),
    authPassword: document.getElementById('auth-password'),
    btnLogin: document.getElementById('btn-login'),
    loginStatusLabel: document.getElementById('login-status-label'),
    apiKey: document.getElementById('api-key'),
    modelSelect: document.getElementById('model-select'),
    roleModels:{chat:document.getElementById('model-ai-chat'),hintDecision:document.getElementById('model-hint-decision'),hint:document.getElementById('model-ai-hint'),translation:document.getElementById('model-translation'),translationReply:document.getElementById('model-translation-reply')},
    btnRefreshModels: document.getElementById('btn-refresh-models'),
    connectionMode: document.getElementById('connection-mode'),
    optConciseMode: document.getElementById('opt-concise-mode'),
    optKeepToolPreamble: document.getElementById('opt-keep-tool-preamble'),
    optEnableTts: document.getElementById('opt-enable-tts'),
    btnSaveSettings: document.getElementById('btn-save-settings'),
    connectionStatus: document.getElementById('connection-status'),
    connectionText: document.getElementById('connection-text'),
    themeToggle: document.getElementById('btn-theme-toggle'),
    hudScreen: document.getElementById('hud-screen'),
    hudStatus: document.getElementById('hud-status-text'),
    hudNotice: document.getElementById('hud-notice'),
    hudModeIcon:document.getElementById('hud-mode-icon'),hudStateIcon:document.getElementById('hud-state-icon'),hudMicIcon:document.getElementById('hud-mic-icon'),
    hudModeLabel:document.getElementById('hud-mode-label'),hudTriggerKeyword:document.getElementById('hud-trigger-keyword'),hudHeaderMessage:document.getElementById('hud-header-message'),
    hudPageIndicator: document.getElementById('hud-page-indicator'),
    glassesMode: document.getElementById('glasses-mode'),
    translateExcludeSelf: document.getElementById('translate-exclude-self'),
    chromeTranslation: document.getElementById('chrome-translation'),
    translationEngine:document.getElementById('translation-engine'),
    btnPrepareChrome: document.getElementById('prepare-chrome-translation'),
    chromeTranslationStatus: document.getElementById('chrome-translation-status'),
    translateSourceLang: document.getElementById('translate-source-lang'),
    translateTargetLang: document.getElementById('translate-target-lang'),
    translateLangRow: document.getElementById('translate-lang-row'),
    modeBtnAi: document.getElementById('mode-btn-ai'),
    modeBtnChat: document.getElementById('mode-btn-chat'),
    modeBtnTranslate: document.getElementById('mode-btn-translate'),
    chatInputMode: document.getElementById('chat-input-mode'),
    chatScrollUnit: document.getElementById('chat-scroll-unit'),
    confirmBeforeSend: document.getElementById('confirm-before-send'),
    reviewBanner: document.getElementById('review-banner'),
    reviewText: document.getElementById('review-text'),
    reviewCancel: document.getElementById('review-cancel'),
    reviewSend: document.getElementById('review-send'),
    modeDescription: document.getElementById('mode-description'),
    voiceMode: document.getElementById('voice-mode'),
    hintContextTokens:document.getElementById('hint-context-tokens'),
    hintJudgeStatus:document.getElementById('hint-judge-status'),
    hintSensitivity: document.getElementById('hint-sensitivity'),
    hintWebSearch: document.getElementById('hint-web-search'),
    aiForeignTranslation:document.getElementById('ai-foreign-translation'),
    translationLayout:document.getElementById('translation-layout'),subtitleLines:document.getElementById('subtitle-lines'),aiIconPosition:document.getElementById('ai-icon-position'),aiIconPositionValue:document.getElementById('ai-icon-position-value'),aiHeaderLayout:document.getElementById('ai-header-layout'),hudHeader:document.getElementById('hud-status-row'),hudDimEnabled:document.getElementById('hud-dim-enabled'),hudDimLevel:document.getElementById('hud-dim-level'),hudDimValue:document.getElementById('hud-dim-value'),hudFullTranscript:document.getElementById('hud-full-transcript'),hudFullAI:document.getElementById('hud-full-ai'),
    hideTranscript:document.getElementById('hide-transcript'),
    captionRetention:document.getElementById('caption-retention'),
    triggerTranscriptOnly:document.getElementById('trigger-transcript-only'),
    headGestureEnabled:document.getElementById('head-gesture-enabled'),
    headCalibrate:document.getElementById('head-calibrate'),headStatus:document.getElementById('head-gesture-status'),headResume:document.getElementById('btn-head-resume'),
    hintCardCount:document.getElementById('hint-card-count'),
    hintAutoClose:document.getElementById('hint-auto-close'),
    hintSecondsPerLine:document.getElementById('hint-seconds-per-line'),
    hintStatus: document.getElementById('hint-status'),
    chatForm: document.getElementById('text-chat-form'),
    chatInput: document.getElementById('chat-input'),
    chatQuestion: document.getElementById('chat-question'),
    chatOutput: document.getElementById('chat-output'),
    chatImages: document.getElementById('chat-images'),
    triggerWord: document.getElementById('trigger-word'),
    useKws: document.getElementById('use-kws'),
    kwsModel: document.getElementById('kws-model'),
    kwsSilenceGate: document.getElementById('kws-silence-gate'),
    audioCodec: document.getElementById('audio-codec'),
    kwsStatus: document.getElementById('kws-status'),
    speechFilter: document.getElementById('speech-filter'),
    sttEngine: document.getElementById('stt-engine'),
    sttTranscriptMode: document.getElementById('stt-transcript-mode'),
    sttTranscriptModeGroup: document.getElementById('stt-transcript-mode-group'),
    audioInputSource:document.getElementById('audio-input-source'),
    glassesInputSettings:document.getElementById('glasses-input-settings'),glassesSensitivity:document.getElementById('glasses-sensitivity'),glassesGain:document.getElementById('glasses-gain'),glassesInputMeter:document.getElementById('glasses-input-meter'),glassesInputLevel:document.getElementById('glasses-input-level'),
    sttFallback: document.getElementById('stt-fallback'),
    sttEngineStatus: document.getElementById('stt-engine-status'),
    sttLastError: document.getElementById('stt-last-error'),
    btnPrepareStt: document.getElementById('prepare-chrome-stt'),
    speakerScope: document.getElementById('speaker-scope'),
    transcriptModal: document.getElementById('transcript-modal'),
    btnCloseTranscripts: document.getElementById('btn-close-transcripts'),
    transcriptDate: document.getElementById('transcript-date'),
    transcriptLog: document.getElementById('transcript-log'),
    btnTranscripts: document.getElementById('btn-transcripts'),
    btnExportTranscripts: document.getElementById('btn-export-transcripts'),
    voiceBtn: document.getElementById('voice-btn'),
    actionHint: document.getElementById('action-hint')
  };

  const previewIntent=new PreviewIntent();
  let previewWakeId='';
  function updateKWSStatus(st){
    if(!els.kwsStatus || !st?.message)return;
    els.kwsStatus.textContent=st.message;
  }
  function handleKWSWake({keyword}={}){
    if(!isRecording || normalizeGlassesMode(config.glassesMode)!=='ai' || headPaused || submittedVoiceSegment || aiHoldListening)return;
    const wakeName=String(keyword || triggerLabels()[0] || 'AI').trim() || 'AI';
    abortPendingPreview();
    previewIntent.reset();previewWakeId='';previewWakePrompt='';
    // Discard the wake-word audio prefix so STT only transcribes the actual question
    // (preventing English wake words from biasing auto language detection).
    segmenter?.reset();activeUtterance=null;pendingPreview=null;
    voiceWakeJobs.clear();chatEpoch++;hintGate.reset();
    if(activeAIJob?.hint){activeAIJob.cancelReason='chat_priority';aiAbortController?.abort();}
    for(let i=pendingAI.length-1;i>=0;i--)if(pendingAI[i].hint)pendingAI.splice(i,1);
    tapQuestionAfterSequence=nextCaptureSequence;
    pendingTrigger=true;
    clearHintStack();hintLifetime.clear();answerAutoCloseEligible=false;answerVoicePrompt='';
    setWakeListening(wakeName,'');
    if(els.hintStatus)els.hintStatus.textContent='KWS 호출어 감지 · 질문을 말씀하세요';
    setHUDNotice('질문 대기');
    renderLiveHUD();
  }
  const kwsClient=new KWSClient({onWake:handleKWSWake,onStatus:updateKWSStatus});
  function syncKWSConnection(mode=normalizeGlassesMode(config.glassesMode)){
    if(isRecording && isContinuousCaptureMode(mode) && mode==='ai' && config.useKws!==false){
      kwsClient.connect({
        serverUrl:config.serverUrl,
        token:config.authToken || config.apiKey || '',
        keywords:triggerLabels(),
        model:['ko','zh-en'].includes(config.kwsModel)?config.kwsModel:'en',
        codec:config.audioCodec==='adpcm'?'adpcm':'pcm',
        silenceGate:config.kwsSilenceGate!==false,
      });
    }else{
      kwsClient.close();
    }
  }
  const loadedModelPromises=new Map(),loadedModelInstances=new Map(),modelLoadErrors=new Map();
  function modelLoadKey(model){return JSON.stringify([config.serverUrl,getAuthHeaders().Authorization || '',model]);}
  function isModelUnloadedError(status,detail=''){
    return [400,404,409,502,503].includes(status) && /not\s*loaded|unloaded|no\s*models?\s*loaded|model.*not\s*found|failed\s*to\s*load|load\s*model/i.test(detail);
  }
  async function ensureModelLoaded(model,signal,force=false){
    const id=String(model || '').trim();
    if(!id || id===JEV_ONLY || !config.serverUrl)return false;
    const key=modelLoadKey(id);
    // Keep an in-flight load shared even when a failed inference asks to retry.
    if(signal?.aborted)throw Object.assign(Error('cancelled'),{name:'AbortError'});
    let entry=loadedModelPromises.get(key);
    if(!entry){
      const status=document.getElementById('model-load-status');
      if(status)status.textContent=`모델 준비 확인 중 · ${id}`;
      const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),190000);
      entry=(async()=>{
        try{
          const res=await gatewayFetch(`${config.serverUrl}/api/models/ensure`,{
            method:'POST',headers:getAuthHeaders({'Content-Type':'application/json'}),
            body:JSON.stringify({model:id}),signal:controller.signal
          });
          if(!res.ok)throw Error((await res.text()).trim().slice(0,400) || `HTTP ${res.status}`);
          const ready=await res.json();
          if(ready.status!=='ready' || !ready.instance_id)throw Error('서버가 모델 준비를 확인하지 못했습니다. 게이트웨이를 업데이트하세요.');
          loadedModelInstances.set(key,ready.instance_id);modelLoadErrors.delete(key);
          if(status)status.textContent=`모델 준비 완료 · ${ready.instance_id}`;
          while(loadedModelInstances.size>32)loadedModelInstances.delete(loadedModelInstances.keys().next().value);
          return true;
        }catch(error){modelLoadErrors.set(key,error.message);while(modelLoadErrors.size>32)modelLoadErrors.delete(modelLoadErrors.keys().next().value);if(status)status.textContent=`모델 준비 실패 · ${id} · ${error.message}`;return false;}
        finally{clearTimeout(timer);loadedModelPromises.delete(key);}
      })();
      loadedModelPromises.set(key,entry);
      while(loadedModelPromises.size>16)loadedModelPromises.delete(loadedModelPromises.keys().next().value);
    }
    if(!signal)return entry;
    if(signal.aborted)throw Object.assign(Error('cancelled'),{name:'AbortError'});
    return new Promise((resolve,reject)=>{
      const onAbort=()=>{cleanup();reject(Object.assign(Error('cancelled'),{name:'AbortError'}));};
      const cleanup=()=>signal.removeEventListener('abort',onAbort);
      signal.addEventListener('abort',onAbort,{once:true});
      entry.then(ok=>{cleanup();resolve(ok);},err=>{cleanup();reject(err);});
    });
  }
  function prewarmConfiguredModels(){
    const models=new Set([config.model,...Object.values(config.roleModels || {})].map(v=>String(v || '').trim()).filter(v=>v && v!==JEV_ONLY));
    for(const model of models)ensureModelLoaded(model).catch(()=>{});
  }
  const recentHintNotes=[];
  let hintComparisonScope=null;
  let currentHintAudit=null;
  const deviceHintAcks=new Set();
  const hintAudit=new HintAudit({fetch:gatewayFetch,spec:()=>({server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'})}),version:document.getElementById('plugin-build-version')?.textContent?.trim() || 'unknown',onStatus:text=>{const el=document.getElementById('hint-history-status');if(el)el.textContent=text;}});
  function auditHint(job,stage,details={}){
    if(!job)return;
    const plan=job.hintPlan || {};
    hintAudit.record({sessionId:job.auditSession || sessionId,segmentId:job.id || '',jobId:job.auditJobID || `${job.epoch ?? chatEpoch}-${job.sequence ?? job.id ?? 'manual'}`,stage,topic:plan.topic || '',kind:plan.kind || '',source:plan.source || '',evidence:plan.evidence || job.focusText || '',...details});
  }
  function visibleHintAudits(){return !answerIsHint?[]:hintStackActive()?hintStack.cards.map(card=>card.auditMeta).filter(Boolean):[currentHintAudit].filter(Boolean);}
  function hintDeviceDisplayed(meta){if(!meta || deviceHintAcks.has(meta.auditJobID))return;deviceHintAcks.add(meta.auditJobID);while(deviceHintAcks.size>100)deviceHintAcks.delete(deviceHintAcks.values().next().value);auditHint(meta,'device_display',{reason:'sdk_ack'});}

  const voiceLatency=new VoiceLatency({onUpdate:summary=>{
    const el=document.getElementById('voice-latency');
    if(el && Object.keys(summary).length)el.textContent=Object.entries(summary).map(([label,ms])=>`${label}: ${ms}ms`).join(' · ');
  }});
  function rememberHint(plan){
    const presentation=hintPresentation(plan);
    recentHintNotes.unshift({time:new Date().toLocaleTimeString(),title:presentation.title,reason:presentation.reason});
    recentHintNotes.length=Math.min(recentHintNotes.length,12);
    const el=document.getElementById('hint-evidence-log');
    if(el)el.textContent=recentHintNotes.map(note=>`${note.time} ${note.title}\n${note.reason}`).join('\n\n');
  }
  function reconcileHintTranscript(id,text){
    hintGate.validatePreview(id,text);
    if(activeAIJob?.hint && hintGate.revisedEvidence(activeAIJob,id,text)){
      activeAIJob.cancelReason='transcript_revised';aiAbortController?.abort();
    }
    if(!answerIsHint)return;
    if(hintStackActive()){
      for(const card of [...hintStack.cards])if(card.auditMeta && hintGate.revisedEvidence(card.auditMeta,id,text)){
        auditHint(card.auditMeta,'canceled',{reason:'transcript_revised'});hintStack.remove(card.id);
      }
    }else if(currentHintAudit && hintGate.revisedEvidence(currentHintAudit,id,text)){
      auditHint(currentHintAudit,'canceled',{reason:'transcript_revised'});
      stopAIAutoScroll();hintLifetime.clear();clearHintStack();answerText='';answerTitle='';answerAutoCloseEligible=false;
      if(els.chatOutput)els.chatOutput.textContent='';renderLiveHUD();
    }
  }
  function observeAIPreview(snapshot,data,agreed){
    if(snapshot.mode!=='ai' || submittedVoiceSegment || dismissedVoiceSegments.has(snapshot.segmentId))return;
    reconcileHintTranscript(snapshot.segmentId,data.text);
    if(pendingTrigger || aiHoldListening){
      previewWakePrompt=String(data.text || '').trim();
      const wakeName=triggerLabels()[0] || 'AI';
      clearHintStack();hintLifetime.clear();answerAutoCloseEligible=false;answerVoicePrompt='';
      setWakeListening(wakeName,previewWakePrompt);
      setHUDNotice(previewWakePrompt?'질문 인식 중':(aiHoldListening?(config.confirmBeforeSend?'듣는 중 (떼면 확인)':'듣는 중 (떼면 전송)'):'질문 대기'));
      return;
    }
    const intent=previewIntent.observe({id:snapshot.segmentId,text:data.text,stableText:agreed.stable,aliases:triggerLabels()});
    if(intent.newWake){
      previewWakeId=snapshot.segmentId;
      voiceLatency.mark(snapshot.segmentId,'preview_wake');
      hintGate.reset();
      if(activeAIJob?.hint){activeAIJob.cancelReason='chat_priority';aiAbortController?.abort();}
      for(let i=pendingAI.length-1;i>=0;i--)if(pendingAI[i].hint)pendingAI.splice(i,1);
    }else if(!intent.wake){
      if(previewWakeId){previewWakeId='';previewWakePrompt='';if(answerTitle.endsWith(' 질문') && !processingAI){stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerTitle='';answerText='';if(els.chatOutput)els.chatOutput.textContent='';}}
    }
    if(intent.wake){
      previewWakePrompt=intent.prompt || '';
      const wakeName=triggerLabels()[0] || 'AI';
      clearHintStack();hintLifetime.clear();answerAutoCloseEligible=false;answerVoicePrompt='';
      setWakeListening(wakeName,previewWakePrompt);
      setHUDNotice(previewWakePrompt?'질문 인식 중':'질문 대기');
    }
    if(intent.hintText && !previewWakeId)hintGate.observe(intent.hintText,{id:snapshot.segmentId,preview:true});
  }

  const hintStack=new HintStack({onChange:()=>{if(!updatingHintStack && answerIsHint)syncHintStack();}});
  function syncHintStack(){
    const top=hintStack.cards[0];
    currentHintAudit=top?.auditMeta || null;
    stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerText=top?.text || '';answerTitle=top?.title || '';answerVoicePrompt='';
    answerIsHint=!!top;answerAutoCloseEligible=!!top;
    if(els.chatOutput)els.chatOutput.textContent=answerText;
    renderLiveHUD();
  }
  function clearHintStack(){stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerIsHint=false;currentHintAudit=null;hintStack.clear();}
  function showHintHistoryItem(item){
    if(!item)return false;
    hintLifetime.clear();stopAIAutoScroll();clearHintStack();
    currentHintAudit=item.auditMeta || null;
    answerIsHint=true;answerAutoCloseEligible=false;answerVoicePrompt='';
    answerTitle=item.titleWithCounter;answerText=item.text;aiScrollOffset=0;
    if(els.chatOutput)els.chatOutput.textContent=answerText;
    renderLiveHUD();
    return true;
  }
  function displayHintCard(note,text){
    hintLifetime.clear();stopAIAutoScroll();aiScrollOffset=0;
    const title=hintPresentation(note).title;
    hintHistory.record({title,text,auditMeta:note.auditMeta});
    if(config.hintCardCount===2){
      updatingHintStack=true;
      try{hintStack.configure({limit:2,autoClose:config.hintAutoClose===true,secondsPerLine:config.hintSecondsPerLine});hintStack.add({title,text,auditMeta:note.auditMeta});}
      finally{updatingHintStack=false;}
      currentHintAudit=note.auditMeta || null;answerIsHint=true;syncHintStack();
    }else{
      clearHintStack();currentHintAudit=note.auditMeta || null;answerIsHint=true;answerVoicePrompt='';answerTitle=title;answerText=text;answerAutoCloseEligible=true;startHintLifetime();
      renderLiveHUD();
    }
  }
  function updateHintCardCount(){
    settingsEdited=true;stopAIAutoScroll();aiScrollOffset=0;const title=answerTitle,text=answerText,wasHint=answerIsHint,auditMeta=currentHintAudit;
    config.hintCardCount=hintCardCount(els.hintCardCount.value);els.hintCardCount.value=String(config.hintCardCount);
    if(wasHint && text){
      hintLifetime.clear();clearHintStack();answerIsHint=true;
      if(config.hintCardCount===2){
        updatingHintStack=true;
        try{hintStack.configure({limit:2,autoClose:config.hintAutoClose===true,secondsPerLine:config.hintSecondsPerLine});hintStack.add({title,text,auditMeta});}
        finally{updatingHintStack=false;}
        syncHintStack();
      }else{currentHintAudit=auditMeta;answerText=text;answerTitle=title;answerAutoCloseEligible=true;startHintLifetime();const win=sliceHUDWindow(text,0,aiVisibleLines(),AI_BOX_WIDTH_PX);if(win.maxOffset>0)startAIAutoScroll(win.maxOffset);}
    }
    renderLiveHUD();persistSettings().catch(console.warn);
  }

  const hintLifetime=new HintLifetime({
    onTick:()=>renderLiveHUD(),
    onClose:hint=>{
      if(answerTitle!==hint.title || answerText!==hint.text)return;
      answerText=answerTitle=answerVoicePrompt='';answerIsHint=false;answerAutoCloseEligible=false;aiScrollOffset=0;answerHoldUntil=0;
      stopAIAutoScroll();clearTimeout(answerTimer);renderLiveHUD();
    }
  });
  function startHintLifetime(){
    if(hintStackActive())return;
    hintLifetime.show({text:answerText,title:answerTitle,enabled:config.hintAutoClose===true && answerAutoCloseEligible,secondsPerLine:config.hintSecondsPerLine});
  }
  function updateHintLifetimeSettings(){
    settingsEdited=true;config.hintAutoClose=els.hintAutoClose.checked===true;
    config.hintSecondsPerLine=secondsPerHintLine(els.hintSecondsPerLine.value);
    els.hintSecondsPerLine.value=String(config.hintSecondsPerLine);els.hintSecondsPerLine.disabled=!config.hintAutoClose;
    if(hintStackActive())hintStack.configure({autoClose:config.hintAutoClose===true,secondsPerLine:config.hintSecondsPerLine});
    else if(answerAutoCloseEligible && answerText)startHintLifetime();else hintLifetime.clear();
    renderLiveHUD();persistSettings().catch(console.warn);
  }
  const hintGate=new HintGate({
    timing:()=>hintActivityTiming(config.hintSensitivity,!!resolveRoleModel('hintDecision',config) && resolveRoleModel('hintDecision',config)!==JEV_ONLY),
    collectContext:true,decisionTimeoutMs:HINT_DECISION_TIMEOUT_MS,windowMs:20000,settleMs:1400,collectWaitMs:2200,minContextChars:45,
    decide:async(job,signal)=>{
      ensureHintComparisonScope();
      const model=resolveRoleModel('hintDecision',config);
      const useLLM=!!model && model!==JEV_ONLY;
      job.auditSession=sessionId;job.auditJobID=`${sessionId}-${job.epoch}-${job.sequence}`;
      aiStatusError='';if(iconOnlyHeader())queueHudIcons();
      const readAdvice=async(advisory,adviceSignal)=>{
        const res=await gatewayFetch(`${config.serverUrl}/api/glasses/hint-decision`,{
          method:'POST',headers:getAuthHeaders({'Content-Type':'application/json'}),signal:adviceSignal,
          body:JSON.stringify({text:job.text,context:job.context,sensitivity:config.hintSensitivity,shown:hintGate.shownFocus(),advisory,keywordsOnly:advisory})
        });
        if(!res.ok)throw new Error(`HTTP ${res.status}${res.status===404?' · 게이트웨이 업데이트 필요':''}`);
        return res.json();
      };
      if(!useLLM){try{const result=await readAdvice(false,signal);auditHint(job,'decision',{reason:result.hint?'jev_selected':result.reason || 'jev_skip',kind:result.category || ''});return result;}catch(error){if(!signal.aborted)aiStatusError=String(error.message || error);throw error;}}
      if(processingAI && !activeAIJob?.hint)return {hint:false,defer:true,reason:'answer_priority'};
      if(previewWakeId || pendingTrigger || aiHoldListening || activeAIJob && !activeAIJob.hint || pendingAI.some(job=>job.chatSession))return {hint:false,reason:'chat_priority'};
      if(signal.aborted)return {hint:false,reason:'cancelled'};
      try{
        els.hintJudgeStatus.textContent=`${model} · 토픽 판별 중`;
        const result=await requestHintJudgment({fetch:gatewayFetch,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),model,job,onDiagnostic:data=>auditHint(job,'decision_response',{reason:data.reason,text:JSON.stringify(data)}),limit:config.hintContextTokens,signal,targetLang:config.translateTargetLang,preferWeb:config.hintWebSearch!==false,sensitivity:config.hintSensitivity});
        auditHint(job,'decision',{reason:result.repairAttempts?'judge_format_repaired':result.hint?'hint_selected':result.reason || 'llm_skip',topic:result.plan?.topic || result.topic || '',kind:result.plan?.kind || '',source:result.plan?.source || '',evidence:result.focus || ''});
        if(result.hint && !hintGate.relevant(hintGate.withEvidence(job,result),result.plan.topic)){auditHint(job,'skipped',{reason:'selection_evidence_changed'});return {hint:false,reason:'past_topic'};}
        if(result.hint && result.plan.source!=='conversation' && await hintDuplicate(`${result.plan.topic}: ${result.plan.question}`,'plan',signal)){auditHint(job,'skipped',{reason:'duplicate_plan',topic:result.plan.topic});return {...result,hint:false,reason:'duplicate_plan'};}
        els.hintJudgeStatus.textContent=`${result.hint?`정보 과제: ${result.plan.question}`:'보충할 정보 없음'} · 문맥 약 ${result.contextEstimatedTokens}/${result.contextBudget}토큰`;
        return result;
      }catch(error){
        if(signal.aborted)throw error;
        aiStatusError=String(error.message || error);
        auditHint(job,'skipped',{reason:error.code || 'judge_request_error'});
        els.hintJudgeStatus.textContent=`판별 LLM 지연/오류 · 전사 계속 · ${error.message}`;
        return {hint:false,reason:error.code || 'judge_request_error'};
      }
    },
    onHint:job=>{
      if(!isRecording || config.glassesMode!=='ai' || previewWakeId || pendingTrigger || aiHoldListening || (activeAIJob && !activeAIJob.hint) || pendingAI.some(job=>!job.hint))return false;
      if(activeAIJob?.hint && !hintGate.relevant(activeAIJob,activeAIJob.hintPlan?.topic)){activeAIJob.cancelReason=hintGate.rejectionReason(activeAIJob);aiAbortController?.abort();}
      job.auditSession=sessionId;job.auditJobID=`${sessionId}-${job.epoch}-${job.sequence}`;
      auditHint(job,'selected',{reason:'queued'});
      enqueueAI(`${job.id}-hint-${job.sequence}`,job.text,job.context,'ai',config.translateTargetLang,{...job,hint:true});
      return true;
    },
    onTopicChange:()=>{
      if(activeAIJob?.hint && activeAIJob.generationStartedAt===undefined){activeAIJob.cancelledByTopic=true;activeAIJob.cancelReason='topic_changed';aiAbortController?.abort();}
      for(let i=pendingAI.length-1;i>=0;i--)if(pendingAI[i].hint && pendingAI[i].topicVersion!==hintGate.topicVersion){hintGate.complete(pendingAI[i]);pendingAI.splice(i,1);}
      els.hintStatus.textContent=activeAIJob?.hint && activeAIJob.generationStartedAt!==undefined?'새 주제 확인 · 생성 중인 힌트 완료 후 반영':'새 주제 확인 · 대기 후보 갱신';
    },
    onAudit:(job,details)=>auditHint(job,details.stage,details),
    onStatus:text=>{els.hintStatus.textContent=text;if(iconOnlyHeader())Promise.resolve().then(()=>queueHudIcons());}
  });

  function ensureHintComparisonScope(){
    const scope=JSON.stringify([config.serverUrl,config.username,getAuthHeaders().Authorization || '']);
    if(scope!==hintComparisonScope){hintComparisonScope=scope;hintGate.recent=[];}
  }
  function hintDuplicate(text,kind,signal){
    ensureHintComparisonScope();
    return compareHintDuplicate({fetch:gatewayFetch,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),text,kind,signal,history:hintGate.duplicateHistory(kind)});
  }

  function isCohereSTTEngine(engine){return engine==='cohere-transcribe-2.0-nano' || engine==='cohere-transcribe-2.0';}
  function localSTTEngine(engine){return engine==='whisper' || engine==='qwen3-asr' || isCohereSTTEngine(engine);}
  function previewStepBytes(engine){return engine==='cohere-transcribe-2.0-nano'?16000:engine==='qwen3-asr'?24000:localSTTEngine(engine)?32000:8000;}
  function normalizeSTTEngine(engine){return ['qwen3-asr','cohere-transcribe-2.0-nano','cohere-transcribe-2.0','chrome-online','apple'].includes(engine)?engine:'whisper';}
  function sttEngineLabel(engine){return ({whisper:'Whisper','qwen3-asr':'Qwen3-ASR','cohere-transcribe-2.0-nano':'Cohere 2.0 Nano','cohere-transcribe-2.0':'Cohere 2.0',apple:'Apple','chrome-online':'Chrome'})[engine] || 'Chrome';}
  function expectedLocalSTTModelId(engine){return engine==='qwen3-asr'?'qwen3-asr-0.6b-mlx':isCohereSTTEngine(engine)?engine:'';}
  function syncCohereTranscriptModeUI(engine=els.sttEngine?.value || config.sttEngine){if(els.sttTranscriptModeGroup)els.sttTranscriptModeGroup.hidden=!isCohereSTTEngine(engine);}
  function localEngine(){return config.translationEngine || (config.chromeTranslation===false?'llm':'chrome');}
  function localLabel(){return ({apple:'Apple',chrome:'Chrome',llm:'LLM'})[localEngine()] || '번역';}
  function engineSpec(kind,overrides={}){
    return {kind,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),
      engine:kind==='stt'?config.sttEngine:localEngine(),
      language:resolveSTTLanguage({mode:normalizeGlassesMode(config.glassesMode),engine:overrides.engine || config.sttEngine,sourceLang:config.translateSourceLang,targetLang:config.translateTargetLang}),
      source:resolveTranslateSourceLang({sourceLang:config.translateSourceLang,targetLang:config.translateTargetLang}),target:config.translateTargetLang || 'ko',...overrides};
  }
  function canonicalSpec(spec){
    if(spec.kind==='stt'){const {kind,server,headers,engine,language}=spec;return {kind,server,headers,engine,language:localSTTEngine(engine)?'ko':language};}
    const {kind,server,headers,engine,source,target}=spec;return {kind,server,headers,engine,source,target};
  }
  async function runEnginePreparation(spec,signal){
    const {kind,server,headers,engine}=spec;
    if(kind==='stt' && localSTTEngine(engine)){
      const query=engine==='whisper'?'':`?engine=${encodeURIComponent(engine)}`;
      const response=await gatewayFetch(`${server}/api/stt/status${query}`,{headers,signal});
      const status=await response.json();
      const expectedModelId=expectedLocalSTTModelId(engine);
      if(expectedModelId && status.modelId!==expectedModelId)throw Error(`${sttEngineLabel(engine)}을 지원하는 게이트웨이로 업데이트하세요.`);
      if(!response.ok || !status.active)throw Error(status.message || '서버에서 STT 모델과 런타임을 설치하세요.');
      const warmup=await gatewayFetch(`${server}/api/stt/warmup${query}`,{method:'POST',headers,signal});
      if(!warmup.ok)throw Error(`음성 엔진 준비 실패: HTTP ${warmup.status}`);
      return;
    }
    const path=kind==='stt'?`/api/stt/${engine==='apple'?'apple':'chrome'}/prepare`:`/api/translate/${engine}/prepare`;
    const body=kind==='stt'?{engine,language:spec.language}:{source:spec.source,target:spec.target};
    const response=await gatewayFetch(server+path,{method:'POST',headers,signal,body:JSON.stringify(body)});
    const result=await response.json();
    if(!response.ok || result.status!=='ready')throw Error(result.error || `HTTP ${response.status}`);
  }
  function preparationStatus(kind,state,spec,error){
    const stt=kind==='stt',el=stt?els.sttEngineStatus:els.chromeTranslationStatus;
    const label=sttEngineLabel(spec.engine);
    const detail=stt?spec.language:`${spec.source} → ${spec.target}`;
    el.textContent=state==='preparing'?`${label} ${stt?'STT':'번역'} 자동 준비 중 · ${detail}${spec.engine==='apple'?' · 처음 사용할 때 서버 컴퓨터에서 언어팩 설치를 확인하세요':''}`:
      state==='ready'?`${label} ${stt?'STT':'로컬 번역'} 준비 완료 · ${detail}`:
      `${stt?'STT':'번역'} 준비 실패 · ${error?.name==='AbortError'?'준비 시간 초과':error?.message}${stt?'':' · LLM 번역 사용'}`;
    (stt?els.btnPrepareStt:els.btnPrepareChrome).disabled=state==='preparing';
  }
  const sttPreparation=new EnginePreparation(runEnginePreparation,(...args)=>preparationStatus('stt',...args));
  const translationPreparation=new EnginePreparation(runEnginePreparation,(...args)=>preparationStatus('translation',...args));
  function prepareSelectedStt(signal,force=false,engine=config.sttEngine){return waitForPreparation(sttPreparation.ensure(canonicalSpec(engineSpec('stt',{engine})),{force}),signal);}
  function prepareSelectedTranslation(signal,force=false){
    if(localEngine()==='llm'){translationPreparation.clear();els.btnPrepareChrome.disabled=false;els.chromeTranslationStatus.textContent='LLM 번역은 별도 언어팩 준비가 필요 없습니다';return Promise.resolve();}
    return waitForPreparation(translationPreparation.ensure(canonicalSpec(engineSpec('translation')),{force}),signal);
  }
  function autoPrepareEngines(){
    if(!config.serverUrl)return;
    prepareSelectedStt().catch(()=>{});
    prepareSelectedTranslation().catch(()=>{});
  }
  async function translateLocal(request,signal,engine=localEngine()){
    const spec=canonicalSpec(engineSpec('translation',{engine,source:request.source,target:request.target}));
    try{
      await waitForPreparation(translationPreparation.ensure(spec),signal);
      const started=Date.now();
      let result=await localTranslate(gatewayFetch,spec.server,spec.headers,request,signal,8000,engine);
      if(!result.ok && result.needsPrepare){
        // Server restart or removed language assets invalidate client readiness.
        await waitForPreparation(translationPreparation.ensure(spec,{force:true}),signal);
        result=await localTranslate(gatewayFetch,spec.server,spec.headers,request,signal,8000,engine);
      }
      if(request.traceId)translationMetrics.record(request.traceId,{translation_http_ms:Date.now()-started,translation_server_ms:result.timings?.server_ms});
      return result;
    }catch(error){if(signal?.aborted)throw error;return {ok:false,reason:error.message};}
  }
  const aiCaptionTranslations=new LiveTranslationQueue({
    translate:async(job,signal)=>{
      if(job.engine!=='llm')return translateLocal({text:job.prompt,source:job.source,target:job.target,traceId:job.id},signal,job.engine);
      const started=Date.now();
      const result=await llmTranslation({fetch:gatewayFetch,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),model:resolveRoleModel('translation',config),job,signal});
      if(!signal.aborted)translationMetrics.record(job.id,{translation_http_ms:Date.now()-started});
      return result;
    },
    onText:(job,text)=>{
      if(headPaused || config.glassesMode!=='ai' || !config.aiForeignTranslation ||
        job.sessionId!==sessionId || job.epoch!==recognitionEpoch)return;
      aiTranslatedCaption={text,shownAt:Date.now()};
      translationPaint={id:job.id,at:aiTranslatedCaption.shownAt,acked:false,content:''};
      renderLiveHUD();
    },
    onFinal:()=>{},
    onMeasure:(job,stage,ms)=>translationMetrics.record(job.id,{[stage]:ms})
  });

  function translateForeignCaption(clip,data,text){
    aiTranslatedCaption=null;
    if(!config.aiForeignTranslation)return;
    const source=String(data.language || '').trim().toLowerCase();
    if(!clip.aiForeignTranslation || !localSTTEngine(clip.engine) || !/^[a-z]{2}$/.test(source) || source===clip.targetLang){
      aiCaptionTranslations.reset();
      return;
    }
    aiCaptionTranslations.submit({
      id:clip.segmentId,sessionId:clip.sessionId,epoch:clip.epoch,startedAt:clip.startedAt,
      prompt:text,source,target:clip.targetLang,engine:localEngine()
    });
  }

  const translationHistory=new TranslationHistory();
  const translationDirection=new TranslationDirection();
  const translationSentence=new TranslationSentence();
  const stableTranslation=new StableTranslation((job,signal)=>translateLocal({text:job.prompt,source:job.source,target:job.target,traceId:job.id},signal,job.engine));
  const llmStableTranslation=new StableTranslation(async(job,signal)=>{
    const key=JSON.stringify([chatScope(),resolveRoleModel('translation',config),job.source,job.target,job.prompt]);
    if(llmTranslationCache.has(key))return llmTranslationCache.get(key);
    const result=await llmTranslation({fetch:gatewayFetch,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),model:resolveRoleModel('translation',config),job,signal,onPartial:job.onChunk});
    if(result.ok && !signal.aborted){llmTranslationCache.set(key,result);while(llmTranslationCache.size>8)llmTranslationCache.delete(llmTranslationCache.keys().next().value);}
    return result;
  });
  const audioUpload=new AudioUpload();
  let translationPaint=null;
  const translationMetrics=new TranslationMetrics({onUpdate:entry=>{
    const el=document.getElementById('translation-latency');if(!el)return;
    const labels={stt_finalize_ms:'발화 종료',stt_queue_ms:'최종 전사 대기·재시도',stt_first_result_ms:'STT 인식 도착',stt_http_ms:'STT 왕복',stt_server_ms:'STT 서버',stt_lock_ms:'STT 잠금 대기',stt_engine_ms:'STT 엔진',save_ms:'저장',translation_queue_ms:'번역 대기',translation_http_ms:'번역 왕복',translation_server_ms:'번역 서버',first_text_ms:'첫 번역',sdk_ms:'안경 최근 성공'};
    el.textContent=Object.entries(labels).filter(([key])=>entry[key]!==undefined).map(([key,label])=>`${label} ${entry[key]}ms`).join(' · ')+(entry.upload_bytes!==undefined?` · 오디오 ${entry.upload_bytes}/${entry.audio_bytes ?? '?'}B`:'')+(entry.sdk_failed?' · 안경 전송 실패':'');
  }});
  const llmTranslationCache=new Map();
  let previewRetryTimer=null;
  const liveTranslations=new LiveTranslationQueue({
    translate:async(job,signal,onPartial)=>{
      if(job.engine!=='llm')return stableTranslation.run(job,signal);
      const started=Date.now();
      const result=await llmStableTranslation.run({...job,onPartial,cacheScope:JSON.stringify([chatScope(),resolveRoleModel('translation',config)])},signal);
      translationMetrics.record(job.id,{translation_http_ms:Date.now()-started});return result;
    },
    onToken:(token,info)=>{
      translationToken=token;
      const boundary=!info || info.final || info.pairChanged;
      if(boundary)translationReplyVersion++;
      const cancelReply=boundary || localEngine()==='llm';
      if(activeAIJob?.translationToken && (!activeAIJob.replyOnly || cancelReply))aiAbortController?.abort();
      pendingAI.splice(0,pendingAI.length,...pendingAI.filter(job=>!job.translationToken || job.replyOnly && !cancelReply));
    },
    onText:(job,text)=>{
      if(normalizeGlassesMode(config.glassesMode)!=='translate')return;
      translationPaint={id:job.id,at:Date.now(),acked:false,content:''};
      liveTranslationDraft=job.draft;
      translationFailure='';translationDisplay={...translationDisplay,translation:text};answerText=text;
      translationHistory.update(job.historyId || job.id,text,{final:!job.draft,revision:job.id});
      els.chatOutput.textContent=translationPhoneText(translationDisplay);
      els.chromeTranslationStatus.textContent=job.draft?`${localLabel()} 실시간 번역 · 인식에 따라 수정됩니다`:`${localLabel()} 확정 번역${subtitleOnly()?'':' · 답변 예시 생성 중'}`;renderLiveHUD();
    },
    onFinal:(job,result)=>{
      liveTranslationDraft=false;
      if(normalizeGlassesMode(config.glassesMode)!=='translate')return;
      if(!result.ok && job.engine==='llm'){translationFailure='번역 오류';els.chromeTranslationStatus.textContent=`LLM 번역 실패 · 이전 번역 유지 (${result.reason})`;renderLiveHUD();return;}
      if(subtitleOnly() && result.ok){els.chromeTranslationStatus.textContent=localLabel()+' 번역 완료';return;}
      enqueueAI(job.id+'-translation-'+job.token,job.prompt,job.context,'translate',job.target,{replyOnly:result.ok,replyVersion:translationReplyVersion,translatedBy:job.engine==='llm'?'LLM':localLabel(),chromeTranslationText:result.ok?result.text:'',chromeAttempted:true,translationSource:job.source,translationToken:job.token,translationHistoryId:job.historyId || job.id,translationRevisionId:job.id});
    },
    onFailure:(job,reason)=>{
      if(job.engine==='llm')els.chromeTranslationStatus.textContent=`LLM 번역 대기 · ${reason}`;
      else els.chromeTranslationStatus.textContent=job.draft?`실시간 번역 대기 · ${reason}`:`LLM 번역 사용 · ${reason}`;
    },
    onMeasure:(job,stage,ms)=>translationMetrics.record(job.id,{[stage]:ms}),
    onBusy:busy=>{translating=busy || liveTranslationDraft;renderLiveHUD();}
  });

  let hudImagesDisabled=false,lastNativeHeaderText='';
  function syncAIHeaderControls(){
    config.aiHeaderLayout=normalizeAIHeaderLayout(config.aiHeaderLayout);
    if(els.aiHeaderLayout)els.aiHeaderLayout.value=config.aiHeaderLayout;
  }
  function updateAIIconPosition(){
    syncAIHeaderControls();
  }
  function iconOnlyHeader(){return ['ai','chat'].includes(normalizeGlassesMode(config.glassesMode)) && normalizeAIHeaderLayout(config.aiHeaderLayout)==='status-icon';}
  function currentPhaseElapsedSec(){
    if(!(isThinking || processingAI || translating) || !aiPhaseStartedAt)return null;
    const sec=Math.floor((Date.now()-aiPhaseStartedAt)/1000);
    return sec>0?sec:null;
  }
  function currentHeaderLayout(translate=normalizeGlassesMode(config.glassesMode)==='translate'){
    const layout=headerLayout(translate,{compact:!translate && iconOnlyHeader()});
    if(subtitleOnly())return {compact:true,iconOnly:true,x:0,width:576,showStatus:false,key:JSON.stringify(['subtitles',normalizeHUDDimming(config)])};
    return {...layout,key:JSON.stringify([layout.key,normalizeHUDDimming(config)])};
  }
  function nativeHUDNotice(){
    const translate=normalizeGlassesMode(config.glassesMode)==='translate';
    const width=currentHeaderLayout(translate).width;
    return hudNoticeText(currentHUDHeader(),width) || ' ';
  }
  function queueHudIcons(force=false){
    const translate=normalizeGlassesMode(config.glassesMode)==='translate';
    const layout=currentHeaderLayout(translate);
    const headerText=currentHUDHeader();
    if(els.hudHeader){
      els.hudHeader.hidden=subtitleOnly();
      els.hudHeader.classList.toggle('ai-icon-header',!!layout.compact);
      els.hudHeader.setAttribute?.('aria-label',layout.compact?headerText:'현재 시각과 안경 배터리');
    }
    if(els.hudHeaderMessage){
      els.hudHeaderMessage.textContent=headerText;
      els.hudHeaderMessage.style.opacity='1';
      els.hudHeaderMessage.style.color=hudPreviewColor(hudTextBrightness(3));
    }
    if(els.hudNotice)els.hudNotice.textContent=headerText;
    if(!displayReady || headPaused)return;
    const content=nativeHUDNotice();
    if(force || content!==lastNativeHeaderText){
      lastNativeHeaderText=content;
      pendingHUD.set(3,{containerID:3,containerName:'notice',content});
      flushHUD();
    }
  }

  // --- Lifecycle & Initialization ---
  let nativeSettingsReady=false;
  let startupAuthenticatedScope='';
  const startupAuthScope=()=>JSON.stringify([config.serverUrl,config.authToken || '',config.apiKey || '']);
  const normalizeChatInputMode = value => (value === 'long-press' || value === 'hold-to-talk') ? value : 'continuous';
  const normalizeChatScrollUnit = value => (value === '3' || value === 'page') ? value : '1';
  function chatScrollStep(visibleLines = aiVisibleLines()) {
    const unit = normalizeChatScrollUnit(config.chatScrollUnit);
    if (unit === 'page') return Math.max(1, Number(visibleLines) || 6);
    if (unit === '3') return 3;
    return 1;
  }
  function isChatLongPressMode(mode = config.glassesMode) {
    return normalizeGlassesMode(mode) === 'chat' && normalizeChatInputMode(config.chatInputMode) === 'long-press';
  }
  function isChatHoldToTalkMode(mode = config.glassesMode) {
    return normalizeGlassesMode(mode) === 'chat' && normalizeChatInputMode(config.chatInputMode) === 'hold-to-talk';
  }
  function isChatManualInputMode(mode = config.glassesMode) {
    return isChatLongPressMode(mode) || isChatHoldToTalkMode(mode);
  }
  function isChatManualListening() {
    return (isChatLongPressMode() && chatLongPressListening) || (isChatHoldToTalkMode() && chatHoldListening);
  }
  function shouldKeepMicOn() {
    if (headPaused || !displayReady || !config.serverUrl || captureFailure) return false;
    if (isChatManualInputMode() && !isChatManualListening()) return false;
    return true;
  }
  function ensureAlwaysOnMic() {
    if (!shouldKeepMicOn()) return;
    if (isRecording || capturePreparing || pendingMicOpen || micBusy || micStopPromise || micCloseUncertain || pendingMicCloses.size) return;
    toggleVoiceRecording().catch(console.warn);
  }

  const startupSTT=new StartupSTT({
    state:()=>({connected:displayReady,restored:nativeSettingsReady,authenticated:!!config.serverUrl && startupAuthenticatedScope===startupAuthScope(),busy:isRecording || capturePreparing || pendingMicOpen || micBusy || micStopPromise || micCloseUncertain || pendingMicCloses.size || headPaused || (isChatManualInputMode() && !isChatManualListening())}),
    start:()=>toggleVoiceRecording({fromStartup:true})
  });

  const THEME_MODES = ['auto', 'light', 'dark'];
  const THEME_LABELS = { auto: '자동', light: '라이트', dark: '다크' };
  let currentThemeMode = 'auto';
  function applyPhoneTheme(mode = 'auto', persist = false) {
    currentThemeMode = THEME_MODES.includes(mode) ? mode : 'auto';
    const root = typeof document !== 'undefined' ? document.documentElement : null;
    if (root) {
      if (root.dataset) root.dataset.theme = currentThemeMode;
      root.classList?.toggle?.('dark', currentThemeMode === 'dark');
    }
    if (els.themeToggle) {
      els.themeToggle.textContent = THEME_LABELS[currentThemeMode];
      els.themeToggle.setAttribute?.('aria-label', `테마: ${THEME_LABELS[currentThemeMode]}`);
    }
    if (persist) {
      try { window.localStorage?.setItem('dkst_even_theme', currentThemeMode); } catch {}
    }
  }
  function initPhoneTheme() {
    let saved = 'auto';
    try { saved = window.localStorage?.getItem('dkst_even_theme') || 'auto'; } catch {}
    applyPhoneTheme(saved, false);
  }

  async function init() {
    initPhoneTheme();
    loadSettings();
    bindEvents();
    initEvenRealitiesBridge();
    if (config.serverUrl) {
      checkLoginStatus();
    }
  }

  // --- Settings Persistence ---
  function loadSettings(nativeValue) {
    try {
      const saved = nativeValue === undefined ? localStorage.getItem(STORAGE_KEY) : nativeValue;
      if (saved) {
        const incoming=JSON.parse(saved);
        config = { ...config, ...incoming };
        config.roleModels=normalizeRoleModels(incoming.roleModels);
        if(!Object.prototype.hasOwnProperty.call(incoming.roleModels || {},'hintDecision'))config.roleModels.hintDecision=JEV_ONLY;
        config.audioInputSource=incoming.audioInputSource==='phone'?'phone':'glasses';
        config.glassesInput=normalizeGlassesInput(incoming.glassesInput);
        if(!Object.prototype.hasOwnProperty.call(incoming,'translationEngine'))config.translationEngine=incoming.chromeTranslation===false?'llm':'chrome';
      }
      if (/^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/.test(config.serverUrl) &&
          !['localhost', '127.0.0.1'].includes(window.location.hostname)) {
        config.serverUrl = DKST_DEFAULT_SERVER_URL || window.location.origin;
      }
      if (config.connectionMode === 'websocket') config.connectionMode = 'sse';
    } catch (e) {
      console.warn('Failed to load settings:', e);
    }

    if (els.serverUrl) els.serverUrl.value = config.serverUrl || '';
    if (els.authUsername) els.authUsername.value = config.username || '';
    if (els.apiKey) els.apiKey.value = config.apiKey || '';
    if (els.connectionMode) els.connectionMode.value = config.connectionMode || 'sse';
    config.aiHintMode=true;config.voiceMode='continuous';
    config.hintContextTokens=normalizeHintBudget(config.hintContextTokens);els.hintContextTokens.value=String(config.hintContextTokens);
    els.hintSensitivity.value=config.hintSensitivity || 'balanced';
    if(els.hintWebSearch)els.hintWebSearch.checked=config.hintWebSearch!==false;
    config.aiForeignTranslation=config.aiForeignTranslation===true;
    els.aiForeignTranslation.checked=config.aiForeignTranslation;
    syncAIHeaderControls(true);syncTranslationLayoutControls();
    syncHUDDimmingControls();
    config.hideTranscript=config.hideTranscript===true;els.hideTranscript.checked=config.hideTranscript;
    config.captionRetention=normalizeCaptionRetention(config.captionRetention);
    els.captionRetention.value=String(config.captionRetention);
    config.triggerTranscriptOnly=config.triggerTranscriptOnly===true;els.triggerTranscriptOnly.checked=config.triggerTranscriptOnly;
    config.hintCardCount=hintCardCount(config.hintCardCount);els.hintCardCount.value=String(config.hintCardCount);
    config.hintAutoClose=config.hintAutoClose===true;els.hintAutoClose.checked=config.hintAutoClose;
    config.hintSecondsPerLine=secondsPerHintLine(config.hintSecondsPerLine);els.hintSecondsPerLine.value=String(config.hintSecondsPerLine);els.hintSecondsPerLine.disabled=!config.hintAutoClose;
    if (els.optConciseMode) els.optConciseMode.checked = config.conciseMode !== false;
    config.keepToolPreamble = config.keepToolPreamble === true;
    if (els.optKeepToolPreamble) els.optKeepToolPreamble.checked = config.keepToolPreamble;
    if (els.optEnableTts) els.optEnableTts.checked = config.enableTTS !== false;
    config.glassesMode = normalizeGlassesMode(config.glassesMode);
    config.chatInputMode = normalizeChatInputMode(config.chatInputMode);
    if (els.chatInputMode) els.chatInputMode.value = config.chatInputMode;
    config.chatScrollUnit = normalizeChatScrollUnit(config.chatScrollUnit);
    if (els.chatScrollUnit) els.chatScrollUnit.value = config.chatScrollUnit;
    config.confirmBeforeSend = config.confirmBeforeSend === true;
    if (els.confirmBeforeSend) els.confirmBeforeSend.checked = config.confirmBeforeSend;
    config.translateSourceLang = config.translateSourceLang || 'auto';
    config.translateTargetLang = config.translateTargetLang || 'ko';
    if (els.glassesMode) els.glassesMode.value = config.glassesMode;
    if (els.translateSourceLang) els.translateSourceLang.value = config.translateSourceLang;
    if (els.translateTargetLang) els.translateTargetLang.value = config.translateTargetLang;
    els.voiceMode.value = config.voiceMode;
    els.triggerWord.value = config.triggerWord;
    config.useKws = config.useKws !== false;
    if (els.useKws) els.useKws.checked = config.useKws;
    config.kwsModel = ['ko', 'zh-en'].includes(config.kwsModel) ? config.kwsModel : 'en';
    if (els.kwsModel) els.kwsModel.value = config.kwsModel;
    config.kwsSilenceGate = config.kwsSilenceGate !== false;
    if (els.kwsSilenceGate) els.kwsSilenceGate.checked = config.kwsSilenceGate;
    config.audioCodec = config.audioCodec === 'adpcm' ? 'adpcm' : 'pcm';
    if (els.audioCodec) els.audioCodec.value = config.audioCodec;
    els.speechFilter.value = config.speechFilter;
    config.roleModels=normalizeRoleModels(config.roleModels);renderRoleModelSelectors();
    config.audioInputSource=config.audioInputSource==='phone'?'phone':'glasses';
    els.audioInputSource.value=config.audioInputSource;
    config.glassesInput=normalizeGlassesInput(config.glassesInput);syncGlassesInputUI();
    config.sttEngine=normalizeSTTEngine(config.sttEngine);
    config.sttTranscriptMode=config.sttTranscriptMode==='verbatim'?'verbatim':'clean';
    els.sttEngine.value=config.sttEngine;els.sttFallback.checked=config.sttFallback!==false;
    if(els.sttTranscriptMode)els.sttTranscriptMode.value=config.sttTranscriptMode;
    syncCohereTranscriptModeUI(config.sttEngine);
    els.speakerScope.value = config.speakerScope;
    if(els.translateExcludeSelf)els.translateExcludeSelf.checked=config.translateExcludeSelf!==false;
    config.translationEngine=['llm','chrome','apple'].includes(config.translationEngine)?config.translationEngine:(config.chromeTranslation===false?'llm':'chrome');
    config.chromeTranslation=config.translationEngine!=='llm';
    if(els.translationEngine)els.translationEngine.value=config.translationEngine;
    if(els.chromeTranslation)els.chromeTranslation.checked=config.chromeTranslation;
    const now = new Date();
    els.transcriptDate.value = `${now.getFullYear()}-${String(now.getMonth()+1).padStart(2,'0')}-${String(now.getDate()).padStart(2,'0')}`;
    config.headGestureEnabled=config.headGestureEnabled===true;els.headGestureEnabled.checked=config.headGestureEnabled;
    headDetector.configure(config.headGestureCalibration);updateHeadControls();
    if(displayReady)syncHeadIMU().catch(headGestureError);
    syncModeUI();
  }

  function isContinuousCaptureMode(mode = config.glassesMode) {
    const normalized = normalizeGlassesMode(mode);
    if (normalized === 'ai' || normalized === 'translate') return true;
    if (isChatHoldToTalkMode(normalized)) return false;
    return config.voiceMode === 'continuous';
  }

  function abortPendingPreview() {
    clearTimeout(previewRetryTimer);previewRetryTimer=null;
    pendingPreview = null;
    if (previewAbortController) {
      previewAbortController.abort();
      previewAbortController = null;
    }
  }

  function stopChromeSegment(id){
    if(localSTTEngine(activeSttEngine) || !id)return;
    gatewayFetch(`${config.serverUrl}/api/stt/${activeSttEngine==='apple'?'apple':'chrome'}/stop`,{method:'POST',headers:getAuthHeaders({'Content-Type':'application/json'}),body:JSON.stringify({sessionId,segmentId:id})}).catch(()=>{});
  }
  function resetQueuesForModeSwitch(nextMode, preserveAudio=false, preserveDisplay=false) {
    clearTimeout(sttRetryTimer);sttRetryTimer=null;
    aiCaptionTranslations.reset();
    aiTranslatedCaption=null;
    previewIntent.reset();previewWakeId='';previewWakePrompt='';audioUpload.reset();llmTranslationCache.clear();clearTimeout(hintDrainTimer);hintDrainTimer=null;
    hintLifetime.clear();answerAutoCloseEligible=false;voiceWakeJobs.clear();
    chatEpoch++;translationFailure='';translationDirection.reset();translationSentence.reset();if(!preserveDisplay)translationHistory.reset();stableTranslation.reset();llmStableTranslation.reset();
    stopChromeSegment(activeUtterance?.id);
    liveTranslationDraft=false;liveTranslations.reset();
    if(!preserveDisplay)translationDisplay={translation:'',positive:'',negative:''};
    pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';
    clearAIHoldState();
    pendingSendReview=null;ignoreNextLongRelease=false;syncReviewBanner();
    hintGate.reset({forgetHistory:true});
    abortPendingPreview();
    activeUtterance = null;
    draftUtteranceId = '';
    captionStable = '';
    captionDraft = '';
    if(!preserveAudio)pendingClips.length = 0;
    if (clipAbortController && !preserveAudio) {
      clipAbortController.abort();
      clipAbortController = null;
    }
    pendingAI.length = 0;
    if (aiAbortController) {
      aiAbortedByModeSwitch = true;
      aiAbortController.abort();
      aiAbortController = null;
    }
    clearTimeout(answerTimer);
    answerHoldUntil = 0;
    stopAIAutoScroll();
    stopThinkingAnimation();
    clearAnswerImages();
    if(!preserveDisplay){hintHistory.exit();clearHintStack();answerText = '';answerTitle='';answerVoicePrompt='';aiScrollOffset = 0;}
    aiPhaseTitle = '';
    aiPhaseDetail = '';
    aiPhaseStartedAt = 0;
    aiReasoningPreview = '';
    if (isRecording) {
      audioBuffer = [];
      recordedBytes = 0;
      recordingStarted = Date.now();
      segmenter = new SpeechSegmenter(inputSegmentOptions(activeSttEngine,nextMode,activeAudioInputSource,activeGlassesInput));
      clearTimeout(manualTimer);
      manualTimer = null;
      if (!isContinuousCaptureMode(nextMode)) {
        manualTimer = setTimeout(() => { chatHoldListening = false; stopVoiceRecording().catch(console.warn); }, 60000);
      }
      syncKWSConnection(nextMode);
    }
  }

  function syncModeUI() {
    const mode = normalizeGlassesMode(config.glassesMode);
    const sourceLang = config.translateSourceLang || 'auto';
    const targetLang = config.translateTargetLang || 'ko';
    if (els.glassesMode && els.glassesMode.value !== mode) els.glassesMode.value = mode;
    if (els.translateSourceLang && els.translateSourceLang.value !== sourceLang) els.translateSourceLang.value = sourceLang;
    if (els.translateTargetLang && els.translateTargetLang.value !== targetLang) els.translateTargetLang.value = targetLang;
    if (els.translateLangRow) els.translateLangRow.hidden = false;
    const translating = mode === 'translate';
    document.querySelector?.('.plugin-container')?.classList.toggle('translation-mode', translating);
    const quickControls = document.getElementById('translation-quick-controls');
    const settingsHome = document.getElementById('translation-settings-home');
    if (quickControls && settingsHome && els.translateLangRow) {
      quickControls.hidden = !translating;
      const parent = translating ? quickControls : settingsHome;
      if (els.translateLangRow.parentElement !== parent) parent.appendChild(els.translateLangRow);
    }
    for (const [btn, key] of [
      [els.modeBtnAi, 'ai'],
      [els.modeBtnChat, 'chat'],
      [els.modeBtnTranslate, 'translate'],
    ]) {
      if (!btn) continue;
      const active = mode === key;
      btn.classList?.toggle?.('active', active);
      btn.setAttribute?.('aria-selected', active ? 'true' : 'false');
    }
    if (els.modeDescription) {
      if (mode === 'ai') {
        els.modeDescription.textContent = '대화 중 필요한 정보를 표시합니다. 호출어 또는 길게 누르는 동안 말하기로 AI에게 질문하세요.';
      } else if (mode === 'chat') {
        els.modeDescription.textContent = 'AI 채팅 모드 · 웹 채팅처럼 생각·도구 사용·응답을 히스토리에 순서대로 표시합니다.';
      } else if (mode === 'translate') {
        els.modeDescription.textContent = `번역 모드 (→${targetLanguageLabel(targetLang, true)}) · 실시간 번역 + 긍정/부정 답변 표시`;
      }
    }
    renderLiveHUD();
  }

  function setGlassesMode(nextMode, persist = false) {
    if(persist)return applyLiveSettings({glassesMode:normalizeGlassesMode(nextMode)});
    const prevMode = normalizeGlassesMode(config.glassesMode);
    const mode = normalizeGlassesMode(nextMode);
    const modeChanged = prevMode !== mode;
    config.glassesMode = mode;
    pendingTrigger = false;
    captureFailure = '';
    if (modeChanged) {
      resetQueuesForModeSwitch(mode);
    }
    syncModeUI();
    setHUDNotice();
    if (persist) {
      autoPrepareEngines();
      persistSettings().catch(console.warn);
    }
  }

  async function saveSettings(showMessage = true) {
    if(inputSwitchPromise)await inputSwitchPromise;
    settingsEdited = true;
    config.serverUrl = (els.serverUrl.value || '').trim().replace(/\/+$/, '');
    config.username = (els.authUsername.value || '').trim();
    config.apiKey = (els.apiKey.value || '').trim();
    config.model = els.modelSelect.value || '';
    config.roleModels=Object.fromEntries(ROLE_MODEL_KEYS.map(role=>[role,els.roleModels[role].value || '']));
    config.connectionMode = els.connectionMode.value;
    config.conciseMode = els.optConciseMode.checked;
    if (els.optKeepToolPreamble) config.keepToolPreamble = els.optKeepToolPreamble.checked === true;
    config.aiHintMode=true;
    config.hintContextTokens=normalizeHintBudget(els.hintContextTokens.value);
    config.hintSensitivity=els.hintSensitivity.value || 'balanced';
    config.hintWebSearch=els.hintWebSearch?.checked!==false;
    config.translationLayout=els.translationLayout.value==='subtitles'?'subtitles':'standard';config.subtitleLines=Number(els.subtitleLines.value);syncTranslationLayoutControls();
    config.aiHeaderLayout=normalizeAIHeaderLayout(els.aiHeaderLayout.value);if(els.aiIconPosition)config.aiIconPosition=normalizeAIIconPosition(els.aiIconPosition.value);
    config.hideTranscript=els.hideTranscript.checked===true;
    config.triggerTranscriptOnly=els.triggerTranscriptOnly.checked===true;
    config.hintCardCount=hintCardCount(els.hintCardCount.value);config.hintAutoClose=els.hintAutoClose.checked===true;config.hintSecondsPerLine=secondsPerHintLine(els.hintSecondsPerLine.value);
    hintGate.reset();
    config.enableTTS = els.optEnableTts.checked;
    if (els.glassesMode?.value) config.glassesMode = normalizeGlassesMode(els.glassesMode.value);
    if (els.chatInputMode?.value) config.chatInputMode = normalizeChatInputMode(els.chatInputMode.value);
    if (els.chatScrollUnit?.value) config.chatScrollUnit = normalizeChatScrollUnit(els.chatScrollUnit.value);
    if (els.confirmBeforeSend) config.confirmBeforeSend = els.confirmBeforeSend.checked === true;
    if (els.translateSourceLang?.value) config.translateSourceLang = els.translateSourceLang.value;
    if (els.translateTargetLang?.value) config.translateTargetLang = els.translateTargetLang.value;
    config.voiceMode = 'continuous';
    config.triggerWord = els.triggerWord.value.trim();
    if (els.useKws) config.useKws = els.useKws.checked !== false;
    if (els.kwsModel) config.kwsModel = ['ko', 'zh-en'].includes(els.kwsModel.value) ? els.kwsModel.value : 'en';
    if (els.kwsSilenceGate) config.kwsSilenceGate = els.kwsSilenceGate.checked !== false;
    if (els.audioCodec) config.audioCodec = els.audioCodec.value === 'adpcm' ? 'adpcm' : 'pcm';
    config.speechFilter = els.speechFilter.value === 'standard' ? 'standard' : 'strict';
    config.audioInputSource=els.audioInputSource.value==='phone'?'phone':'glasses';
    config.glassesInput=readGlassesInputControls();
    config.sttEngine=normalizeSTTEngine(els.sttEngine.value);config.sttFallback=els.sttFallback.checked!==false;
    if(els.sttTranscriptMode)config.sttTranscriptMode=els.sttTranscriptMode.value==='verbatim'?'verbatim':'clean';
    syncCohereTranscriptModeUI(config.sttEngine);
    config.speakerScope = els.speakerScope.value === 'self' ? 'self' : 'conversation';
    config.translateExcludeSelf=els.translateExcludeSelf?.checked!==false;
    config.chromeTranslation=els.chromeTranslation?.checked!==false;
    syncModeUI();

    try {
      await persistSettings();
      prewarmConfiguredModels();
      autoPrepareEngines();
      if (showMessage !== false) alert('설정이 저장되었습니다.');
    } catch (err) {
      if (showMessage !== false) alert(`설정 저장 실패: ${err.message}`);
      else throw err;
    }
  }

  async function storageCall(promise) {
    let timer;
    try {
      return await Promise.race([promise, new Promise((_, reject) => {
        timer = setTimeout(() => reject(new Error('Even 앱 저장소 응답 시간 초과')), 8000);
      })]);
    } finally { clearTimeout(timer); }
  }

  async function persistSettings() {
    delete config.password;
    const value = JSON.stringify(config);
    try { localStorage.setItem(STORAGE_KEY, value); } catch (_) {}
    if (bridge && typeof bridge.setLocalStorage === 'function') {
      const success = await storageCall(bridge.setLocalStorage(STORAGE_KEY, value));
      if (!success) throw new Error('Even 앱 저장소가 저장을 거절했습니다.');
      pendingNativeSave = false;
    } else {
      pendingNativeSave = true;
    }
  }

  async function restoreNativeSettings() {
    if (typeof bridge.getLocalStorage !== 'function') return;
    try {
      if (pendingNativeSave) { await persistSettings(); await checkLoginStatus(); return; }
      const saved = await storageCall(bridge.getLocalStorage(STORAGE_KEY));
      if (saved && !settingsEdited) loadSettings(saved);
      else if (!saved && !settingsEdited) await persistSettings();
      await checkLoginStatus();
    } catch (err) {
      console.warn('Native settings restore failed:', err);
      setVoiceHint('설정 복원 실패 · 주소와 로그인 상태를 확인하세요');
    }
  }

  function headGestureError(error){els.headStatus.textContent=`헤드 제스처 오류 · ${error.message}`;}
  function updateHeadControls(){
    els.headCalibrate.disabled=!config.headGestureEnabled || !headImuActive || !!headCapture;
    els.headCalibrate.textContent=headCalibrationPhase==='readyRaised'?'올린 자세 저장':'정면 자세 저장';
    els.headResume.hidden=!headPaused;
    els.voiceBtn?.setAttribute?.('aria-label',headPaused?'화면/STT 재개':capturePreparing?'녹음 준비 취소':isRecording?'녹음 정지':'녹음 시작');
  }
  function cancelHeadCalibration(){clearTimeout(headCalibrationTimer);headCalibrationTimer=null;headCapture=null;headNeutral=null;headCalibrationPhase='idle';headDetector.reset();updateHeadControls();}
  async function syncHeadIMU(){
    headImuWanted=displayReady && config.headGestureEnabled;
    if(headImuPromise)return headImuPromise;
    const work=(async()=>{
      await Promise.resolve();
      if(typeof bridge?.imuControl!=='function'){if(headImuWanted)throw Error('현재 Even 앱이 IMU를 지원하지 않습니다');return;}
      while(headImuActive!==headImuWanted){
        const wanted=headImuWanted;
        if(!await bridge.imuControl(wanted,100))throw Error('안경 IMU 보고 설정을 확인하지 못했습니다');
        headImuActive=wanted;
      }
      updateHeadControls();
      if(headImuActive && headCalibrationPhase==='idle')els.headStatus.textContent=headPaused?'화면/STT 일시정지 · 같은 제스처로 재개':validHeadCalibration(config.headGestureCalibration)?'준비됨 · 고개를 올렸다 정면으로 돌아오면 토글':'정면과 고개를 올린 자세를 차례로 저장하세요';
    })();headImuPromise=work;
    try{await work;}finally{if(headImuPromise===work)headImuPromise=null;updateHeadControls();}
  }
  async function setHeadGestureEnabled(){
    settingsEdited=true;config.headGestureEnabled=els.headGestureEnabled.checked===true;cancelHeadCalibration();
    headDetector.configure(config.headGestureCalibration);
    try{await syncHeadIMU();await persistSettings();if(!config.headGestureEnabled){els.headStatus.textContent='헤드 제스처 꺼짐';if(headTransition)await headTransition.catch(()=>{});if(!config.headGestureEnabled && headPaused)await resumeHeadSession();}}
    catch(error){headGestureError(error);}
  }
  async function startHeadCalibration(){
    try{
      if(!config.headGestureEnabled)return;
      await syncHeadIMU();if(!headImuActive)throw Error('안경 IMU 연결을 확인하세요');
      const raised=headCalibrationPhase==='readyRaised';
      headCapture={raised,values:[],started:null};headCalibrationPhase=raised?'raised':'neutral';
      els.headStatus.textContent=raised?'고개를 올린 자세를 잠시 유지하세요':'정면을 보고 잠시 자세를 유지하세요';updateHeadControls();
      clearTimeout(headCalibrationTimer);headCalibrationTimer=setTimeout(()=>{cancelHeadCalibration();els.headStatus.textContent='보정하지 못했습니다. 안경 연결을 확인하고 다시 시도하세요';},10000);
    }catch(error){headGestureError(error);}
  }
  function handleHeadIMU(data,at=Date.now()){
    if(!config.headGestureEnabled || !headImuActive || !displayReady)return;
    const vector=imuVector(data);if(!vector)return;
    if(headCapture){
      const sample=headCapture;if(sample.started===null)sample.started=at;sample.values.push(vector);if(sample.values.length>256)sample.values.shift();
      if(sample.values.length<8 || at-sample.started<600)return;
      clearTimeout(headCalibrationTimer);headCalibrationTimer=null;headCapture=null;
      try{
        const pose=poseSample(sample.values);
        if(!sample.raised){headNeutral=pose;headCalibrationPhase='readyRaised';els.headStatus.textContent='고개를 위로 올려 유지한 뒤 ‘올린 자세 저장’을 누르세요';}
        else{config.headGestureCalibration=makeHeadCalibration(headNeutral,pose);headDetector.configure(config.headGestureCalibration);headCalibrationPhase='idle';headNeutral=null;settingsEdited=true;persistSettings().catch(console.warn);els.headStatus.textContent='보정 완료 · 정면으로 돌아온 뒤 새 제스처부터 동작합니다';}
      }catch(error){cancelHeadCalibration();headGestureError(error);}
      updateHeadControls();return;
    }
    if(headCalibrationPhase!=='idle' || headTransition)return;
    if(headDetector.consume(data,at))toggleHeadSession();
  }
  async function toggleHeadSession(){if(headTransition)return headTransition.catch(()=>{});return headPaused?resumeHeadSession():pauseHeadSession();}
  async function pauseHeadSession(){
    if(headTransition)return headTransition.catch(()=>{});
    headResumeWanted=isRecording || capturePreparing || resumeAfterSettings;
    headPaused=true;settingsPicker=null;recognitionEpoch++;hintGate.reset();hintLifetime.clear();
    aiAbortedByModeSwitch=true;aiAbortController?.abort();pendingAI.length=0;voiceWakeJobs.clear();pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';clearAIHoldState();
    updateHeadControls();renderLiveHUD();flushHUD();
    const work=(async()=>{
      await Promise.resolve();const starting=captureTask;
      await stopVoiceRecording(true);if(starting)await starting.catch(()=>{});
      if(micMayBeOpen || pendingMicOpen || micCloseUncertain || pendingMicCloses.size)throw Error('마이크 종료 확인이 필요합니다. 재개 버튼으로 다시 확인하세요');
      resetQueuesForModeSwitch(config.glassesMode,true);els.headStatus.textContent='화면/STT 일시정지 · 같은 제스처로 재개';renderLiveHUD();
    })();headTransition=work;
    try{await work;}catch(error){headGestureError(error);}finally{if(headTransition===work)headTransition=null;updateHeadControls();}
  }
  async function resumeHeadSession(){
    if(headTransition)return headTransition.catch(()=>{});if(!headPaused)return;
    const work=(async()=>{
      await Promise.resolve();
      if(inputSwitchPromise)await inputSwitchPromise;
      if(micMayBeOpen || pendingMicOpen || micCloseUncertain || pendingMicCloses.size)await stopVoiceRecording(false);
      if(micMayBeOpen || pendingMicOpen || micCloseUncertain || pendingMicCloses.size)throw Error('기존 마이크 종료를 확인하지 못했습니다');
      recognitionEpoch++;headPaused=false;updateHeadControls();renderLiveHUD();flushHUD();
      const resumeRecording=headResumeWanted && !isChatHoldToTalkMode();
      if(resumeRecording)await toggleVoiceRecording({fromHeadResume:true});
      headResumeWanted=false;els.headStatus.textContent=resumeRecording && !isRecording?'화면 재개 · 마이크 시작 실패, 권한과 연결 상태를 확인하세요':config.headGestureEnabled?'재개됨 · 같은 제스처로 다시 일시정지':'헤드 제스처 꺼짐';
    })();headTransition=work;
    try{await work;}catch(error){headGestureError(error);}finally{if(headTransition===work)headTransition=null;updateHeadControls();}
  }

  // --- Even Realities SDK Bridge ---
  function nativeAITitles(translate,body){
    if(translate || !body.show || body.images || (!body.cards && !body.titleHeight))return [];
    if(body.cards)return body.cards.map((card,i)=>({containerID:i?10:9,containerName:i?'hint-title-older':'ai-title',xPosition:0,yPosition:card.titleY,width:576,height:card.titleHeight,borderWidth:1,borderColor:4,borderRadius:0,paddingLength:body.cards.length>1?0:2,content:body.titles[i],isEventCapture:0}));
    return [{containerID:9,containerName:'ai-title',xPosition:0,yPosition:27,width:576,height:body.titleHeight,borderWidth:1,borderColor:4,borderRadius:0,paddingLength:2,content:lastAITitleContent || aiTitleLine(body.title,hintLifetime.remaining),isEventCapture:0}];
  }
  function hudPage(translate,layout=currentHeaderLayout(translate),body=currentBodyLayout()){const useInputSink=body.show && !subtitleOnly();const noticeWidth=useInputSink?(layout.showStatus?372:548):layout.width;const page={
        containerTotalNum: 0,
        imageObject:[],
        textObject: [...nativeAITitles(translate,body),...(body.show?[{
          xPosition: 0, yPosition: 27+body.titleHeight, width: 576, height: body.cards?.length>1?body.cards[0].rows*27:body.bodyHeight,
          borderWidth: body.borderless?0:1, borderColor: 4, borderRadius: translate?4:0, paddingLength:body.borderless?0:(body.cards?.length>1?0:2),
          containerID: 1, containerName: 'gateway',
          content: lastAIHUDContent || '',
          isEventCapture: 0,
        }]:[]), ...(layout.showStatus?[{
          xPosition: 400, yPosition: 0, width: 176, height: 27,
          paddingLength: 0, borderWidth: 0,
          containerID: 2, containerName: 'status', content: rightAlignedStatusText(glassesBattery), isEventCapture: 0,
        }]:[]), {
          xPosition: layout.x, yPosition: 0, width: noticeWidth, height: 27,
          paddingLength: 0, borderWidth: 0,
          containerID: 3, containerName: 'notice', content: nativeHUDNotice(), isEventCapture:!body.show && !body.showTranscript?1:0,
        }, ...(useInputSink?[{
          xPosition: layout.showStatus?376:552, yPosition: 0, width: 24, height: 33,
          paddingLength: 0, borderWidth: 0,
          containerID: 17, containerName: 'input-sink', content: ' ', isEventCapture: 1,
        }]:[]), ...(body.showTranscript?[{
          xPosition: 0, yPosition: body.transcriptY, width: 576, height: body.transcriptHeight,
          paddingLength: 0, borderWidth: 0,
          containerID: 4, containerName: 'transcript',
          content: lastTranscriptHUDContent || '',
          isEventCapture: body.show?0:1,
        }]:[])],
        menuObject: {
          menuItems: [
            { itemID: 1, itemName: 'AI 모드' },
            { itemID: 18, itemName: 'AI 채팅' },
            { itemID: 2, itemName: '번역 모드' },
            ...settingsMenuItems(config.audioInputSource==='glasses'),
          ],
        },
      };
      if(subtitleOnly()){
        const y=288-body.bodyHeight-27;
        page.imageObject=[];
        page.textObject=[{containerID:3,containerName:'notice',xPosition:0,yPosition:y,width:576,height:27,paddingLength:0,borderWidth:0,content:nativeHUDNotice(),isEventCapture:0},{containerID:1,containerName:'gateway',xPosition:0,yPosition:288-body.bodyHeight,width:576,height:body.bodyHeight,paddingLength:0,borderWidth:0,content:lastAIHUDContent || ' ',isEventCapture:1}];
      }
      if(body.cards?.length>1){
        const older=body.cards[1];
        page.textObject.push({containerID:12,containerName:'hint-body-older',xPosition:0,yPosition:older.titleY+older.titleHeight,width:576,height:older.rows*27,paddingLength:0,borderWidth:1,borderColor:4,borderRadius:0,content:older.visibleText || ' ',isEventCapture:0});
        const titles=page.textObject.filter(c=>c.containerID===9 || c.containerID===10);
        page.textObject=[...page.textObject.filter(c=>c.containerID!==9 && c.containerID!==10),...titles];
      }
      if(body.images){
        page.imageObject=[...chatImageContainers(body.images.length)];
      }
      if(typeof body.reviewHintY==='number'){
        page.textObject.push({
          containerID:16,
          containerName:'review-hint',
          xPosition:0,
          yPosition:body.reviewHintY,
          width:576,
          height:33,
          borderWidth:1,
          borderColor:4,
          borderRadius:4,
          paddingLength:2,
          content:REVIEW_HINT_TEXT,
          isEventCapture:0,
        });
      }
      page.containerTotalNum=page.textObject.length+page.imageObject.length;
      for(const container of page.textObject){
        container.textColor=container.containerID===17?0:hudTextBrightness(container.containerID);
        if(container.borderWidth)container.borderColor=hudBorderBrightness(config);
      }
      return page;
  }

  function settingPatchFor(menu,value){
    if(menu.subKey)return {[menu.key]:{...config[menu.key],[menu.subKey]:value}};
    return {[menu.key]:value};
  }
  function openSettingsPicker(id,parent=''){
    const menu=SETTINGS_MENUS[id];if(!menu)return;
    if((id===9 || id===14) && config.audioInputSource!=='glasses'){setVoiceHint(`${menu.title} 설정은 안경 입력에서만 적용됩니다.`);return;}
    // Keep engines discoverable even before the asynchronous capability check.
    const options=menu.options;
    settingsPicker={...menu,options,value:settingCurrentValue(id,config),index:0,parent,help:parent?'탭: 선택 · 더블탭: 이전 메뉴':'탭: 선택 · 더블탭: 돌아가기',pageKey:`${id}:${parent}`};
    flushHUD();
  }
  function applyDisplaySetting(key,value){
    if(key==='hideTranscript'){setTranscriptHidden(value);return;}
    settingsEdited=true;
    if(key==='aiHeaderLayout'){config.aiHeaderLayout=normalizeAIHeaderLayout(value);syncAIHeaderControls();}
    else if(key==='translationLayout'){config.translationLayout=value==='subtitles'?'subtitles':'standard';syncTranslationLayoutControls();syncAIHeaderControls();}
    else if(key==='subtitleLines'){config.subtitleLines=Number(value);syncTranslationLayoutControls();syncAIHeaderControls();}
    else if(key==='chatScrollUnit'){config.chatScrollUnit=normalizeChatScrollUnit(value);if(els.chatScrollUnit)els.chatScrollUnit.value=config.chatScrollUnit;}
    renderLiveHUD();persistSettings().catch(console.warn);
  }
  function openDisplayHub(values=config,index=0){
    settingsPicker={...displayHubPicker(values),index};
    flushHUD();
  }
  function openLanguageHub(values=config,index=0){
    settingsPicker={...languageHubPicker(values),index};
    flushHUD();
  }
  function openSettingsHub(values=config,index=0){
    settingsPicker={...settingsHubPicker(config.audioInputSource==='glasses',values),index};
    flushHUD();
  }
  function openRoleModelHub(){
    settingsPicker=roleModelHubPicker({roleModels:config.roleModels,baseModel:config.model,models:availableModels,jevOnly:JEV_ONLY});
    flushHUD();
  }
  function openRoleModelPicker(role){
    settingsPicker=roleModelSelectPicker(role,{roleModels:config.roleModels,baseModel:config.model,models:availableModels,jevOnly:JEV_ONLY});
    flushHUD();
  }
  function closeSettingsPicker(){
    const parent=settingsPicker?.parent || '';
    if(parent==='display-hub'){openDisplayHub();return;}
    if(parent==='language-hub'){openLanguageHub();return;}
    if(parent==='role-models'){openRoleModelHub();return;}
    if(parent==='settings-hub'){openSettingsHub();return;}
    settingsPicker=null;flushHUD();
  }
  function selectSettingsPicker(index){
    const picker=settingsPicker;
    if(!picker || !Number.isInteger(index) || !picker.options[index])return;
    const value=picker.options[index][0];
    if(picker.kind==='display-hub' || picker.kind==='language-hub' || picker.kind==='settings-hub'){
      const target=SETTINGS_MENUS[value];
      if(target && target.options.length===2){
        const current=settingCurrentValue(value,config);
        const nextValue=current===target.options[0][0]?target.options[1][0]:target.options[0][0];
        const patch=settingPatchFor(target,nextValue);
        const nextPreview={...config,...patch};
        if(picker.kind==='display-hub'){openDisplayHub(nextPreview,index);applyDisplaySetting(target.key,nextValue);return;}
        if(picker.kind==='language-hub')openLanguageHub(nextPreview,index);
        else openSettingsHub(nextPreview,index);
        applyLiveSettings(patch);
        return;
      }
      openSettingsPicker(value,picker.kind);
      return;
    }
    if(picker.kind==='role-models'){openRoleModelPicker(value);return;}
    if(picker.kind==='role-model-select'){
      settingsEdited=true;
      config.roleModels={...normalizeRoleModels(config.roleModels),[picker.role]:value};
      if(picker.role==='hintDecision'){config.hintDecisionAuto=false;hintGate.reset();if(els.hintJudgeStatus)els.hintJudgeStatus.textContent='새 판별 모델 적용 · 다음 전사 대기';}
      renderRoleModelSelectors();
      persistSettings().catch(console.warn);
      openRoleModelHub();
      return;
    }
    if(['hideTranscript','aiHeaderLayout','translationLayout','subtitleLines','chatScrollUnit'].includes(picker.key)){
      const nextPreview={...config,[picker.key]:value};
      if(picker.parent==='display-hub')openDisplayHub(nextPreview);
      else{settingsPicker=null;flushHUD();}
      applyDisplaySetting(picker.key,value);
      return;
    }
    const patch=settingPatchFor(picker,value);
    const nextPreview={...config,...patch};
    if(picker.parent==='language-hub'){openLanguageHub(nextPreview);}
    else if(picker.parent==='settings-hub'){openSettingsHub(nextPreview);}
    else{settingsPicker=null;flushHUD();}
    applyLiveSettings(patch);
  }

  async function initEvenRealitiesBridge() {
    try {
      updateConnectionState(false, 'Even 앱 연결 대기 · 브라우저 미리보기');
      bridge = await waitForEvenAppBridge();
      const settingsRestored=restoreNativeSettings().finally(()=>{nativeSettingsReady=true;});
      nativeTranslateLayout=normalizeGlassesMode(config.glassesMode)==='translate';
      const initialHeaderLayout=currentHeaderLayout(nativeTranslateLayout);
      const initialBody=currentBodyLayout();
      const result = await bridge.createStartUpPageContainer(hudPage(nativeTranslateLayout,initialHeaderLayout,initialBody));
      if (result !== 0) throw new Error(`안경 화면 생성 실패: ${result}`);
      displayReady = true;nativeHeaderLayoutKey=initialHeaderLayout.key;nativeMenuSource=config.audioInputSource;nativeBodyLayoutKey=initialBody.key;
      queueHudIcons(true);
      updateConnectionState(true, 'G2 화면 연결됨');
      setupBridgeEvents();
      startHUDStatus();
      syncHeadIMU().catch(headGestureError);
      await settingsRestored;
      await startupSTT.attempt();
    } catch (err) {
      console.warn('Even Realities Bridge init notice:', err);
      updateConnectionState(false, `G2 연결 실패: ${err.message}`);
    }
  }

  function setupBridgeEvents() {
    if (!bridge) return;

    // Listen to hardware events (tap, gesture, menu, mic audio)
    if (typeof bridge.onEvenHubEvent === 'function') {
      bridge.onEvenHubEvent((event) => {
        if (!event) return;
        if(event.sysEvent?.imuData || event.sysEvent?.eventType===8){handleHeadIMU(event.sysEvent?.imuData);return;}
        if(headPaused){
          if(event.menuItemClickEvent?.itemID===91 || (event.sysEvent || event.textEvent) && (event.sysEvent?.eventType ?? event.textEvent?.eventType ?? 0)===0)resumeHeadSession();
          return;
        }

        // Handle Audio Events
        if (event.audioEvent && isRecording) {
          const source=event.audioEvent.source;
          if([AudioInputSource.Glasses,AudioInputSource.Phone].includes(source) && source!==activeAudioInputSource)return;
          const pcm = event.audioEvent.audioPcm;
          if (pcm && pcm.length > 0) {
            receivePCM(new Uint8Array(pcm), event.audioEvent.speakerRole);
          }
        }
        if (event.audioEvent) return;

        // Handle Glasses Contextual Menu (전사 / AI / 번역 모드 선택)
        if (event.menuItemClickEvent) {
          if(event.menuItemClickEvent.itemID===90){closeSettingsPicker();return;}
          if(event.menuItemClickEvent.itemID===DISPLAY_MENU_ID){openDisplayHub();return;}
          if(event.menuItemClickEvent.itemID===LANGUAGE_MENU_ID){openLanguageHub();return;}
          if(event.menuItemClickEvent.itemID===ROLE_MODEL_MENU_ID){openRoleModelHub();return;}
          if(event.menuItemClickEvent.itemID===SETTINGS_HUB_MENU_ID){openSettingsHub();return;}
          if(SETTINGS_MENUS[event.menuItemClickEvent.itemID]){openSettingsPicker(event.menuItemClickEvent.itemID);return;}
          if(event.menuItemClickEvent.itemID===3){switchAudioInputSource();return;}
          const selectedMode = glassesModeMenuIdToMode(event.menuItemClickEvent.itemID);
          if (selectedMode) {
            setGlassesMode(selectedMode, true);
          }
          return;
        }

        if(settingsPicker){
          const list=event.listEvent;
          if(list){
            if(list.containerID!==30 && list.containerName!=='settings-list')return;
            if(Number.isInteger(list.currentSelectItemIndex))settingsPicker.index=list.currentSelectItemIndex;
            const listType=list.eventType ?? 0;
            if(listType===0)selectSettingsPicker(settingsPicker.index);
            else if(listType===3 || listType===9)closeSettingsPicker();
          }else{
            const type=event.sysEvent?.eventType ?? event.textEvent?.eventType ?? null;
            if(type===0)selectSettingsPicker(settingsPicker.index);
            else if(type===3 || type===9)closeSettingsPicker();
          }
          return;
        }
        // Handle Touch / Gesture Event
        const sysType = event.sysEvent
          ? (event.sysEvent.eventType ?? OsEventTypeList.CLICK_EVENT) : null;
        const textType = event.textEvent ? (event.textEvent.eventType ?? OsEventTypeList.CLICK_EVENT) : null;
        const evType = sysType ?? textType;

        if (evType === OsEventTypeList.DOUBLE_CLICK_EVENT) {
          stopVoiceRecording().catch(console.warn).finally(() => bridge.shutDownPageContainer(1).catch(console.warn));
        } else if (evType === (OsEventTypeList.LONG_PRESS_EVENT ?? 9)) {
          if (pendingSendReview) {
            ignoreNextLongRelease = true;
            confirmSendReview();
            return;
          }
          const mode = normalizeGlassesMode(config.glassesMode);
          if (mode === 'chat' && (processingAI || isThinking)) {
            chatEpoch++;aiAbortController?.abort();pendingAI.length=0;
            chatLongPressListening=false;
            chatHoldListening=false;
            if(activeAIJob?.chatTurnId)aiChatHistory.finishTurn(activeAIJob.chatTurnId,{error:'취소됨'});
            renderLiveHUD();
            if(isChatManualInputMode() && isRecording)stopVoiceRecording(false).catch(console.warn);
          } else if (isChatHoldToTalkMode()) {
            if (!chatHoldListening) {
              chatHoldListening = true;
              const startHold = () => {
                if (isChatHoldToTalkMode() && chatHoldListening && !isRecording && !capturePreparing && !pendingMicOpen) {
                  toggleVoiceRecording().catch(console.warn);
                }
              };
              if (!isRecording && !capturePreparing && !pendingMicOpen) {
                if (micStopPromise) micStopPromise.finally(startHold);
                else startHold();
              }
              renderLiveHUD();
            }
          } else if (isChatLongPressMode()) {
            if (!chatLongPressListening) {
              chatLongPressListening = true;
              if (!isRecording && !capturePreparing && !pendingMicOpen) {
                toggleVoiceRecording().catch(console.warn);
              }
              renderLiveHUD();
            }
          } else if (mode === 'ai') {
            startAIHoldToTalk();
          } else {
            ensureAlwaysOnMic();
          }
        } else if (evType === (OsEventTypeList.LONG_PRESS_RELEASE_EVENT ?? 10)) {
          if (ignoreNextLongRelease) {
            ignoreNextLongRelease = false;
            return;
          }
          if (isChatHoldToTalkMode() && chatHoldListening) {
            chatHoldListening = false;
            if (isRecording || capturePreparing || pendingMicOpen) {
              stopVoiceRecording(true).catch(console.warn);
            }
            renderLiveHUD();
          } else if (normalizeGlassesMode(config.glassesMode) === 'ai' && aiHoldListening) {
            finishAIHoldToTalk(true);
          }
        } else if (evType === (OsEventTypeList.SCROLL_TOP_EVENT ?? 1)) {
          if (pendingSendReview) {
            if (pendingSendReview.mode === 'chat') {
              const win = reviewDraftWindow(pendingSendReview.prompt, pendingSendReview.scrollOffset);
              if (win.maxOffset > 0) {
                pendingSendReview.scrollOffset = Math.max(0, Math.min(win.maxOffset, pendingSendReview.scrollOffset - 1));
              } else {
                aiChatHistory.scroll(-chatScrollStep(5), 5);
              }
            } else {
              const step = chatScrollStep(aiVisibleLines());
              const win = sliceHUDWindow(pendingSendReview.prompt, pendingSendReview.scrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
              pendingSendReview.scrollOffset = Math.max(0, Math.min(win.maxOffset, pendingSendReview.scrollOffset - step));
            }
            renderLiveHUD();
            return;
          }
          const mode = normalizeGlassesMode(config.glassesMode);
          if (mode === 'translate') {
            if (answerText) {
              stopAIAutoScroll();
              translationHistory.scroll(-1);
              renderLiveHUD();
            }
          } else if (mode === 'chat') {
            stopAIAutoScroll();
            const step = chatScrollStep(aiVisibleLines());
            if (currentBodyLayout().images) {
              aiScrollOffset = Math.max(0, aiScrollOffset - step);
            } else {
              aiChatHistory.scroll(-step, aiVisibleLines());
            }
            renderLiveHUD();
          } else if (hintHistory.active) {
            stopAIAutoScroll();
            if (aiScrollOffset > 0) {
              aiScrollOffset = Math.max(0, aiScrollOffset - chatScrollStep(aiVisibleLines()));
              renderLiveHUD();
            } else {
              const step = hintHistory.stepOlder();
              if (step.changed && step.item) showHintHistoryItem(step.item);
            }
          } else if (!answerText) {
            const latest = hintHistory.openLatest();
            if (latest) showHintHistoryItem(latest);
          } else if (hintStackActive()) {
            stopAIAutoScroll();
            if ((hintStack.cards[0]?.offset || 0) > 0) {
              hintStack.scroll(-1);
              renderLiveHUD();
            } else if (hintHistory.length > 1) {
              const older = hintHistory.openAt(1);
              if (older) showHintHistoryItem(older);
            } else {
              hintStack.scroll(-1);
              renderLiveHUD();
            }
          } else if (answerIsHint && aiScrollOffset === 0 && hintHistory.length > 1) {
            const older = hintHistory.openAt(1);
            if (older) showHintHistoryItem(older);
          } else {
            stopAIAutoScroll();
            aiScrollOffset = Math.max(0, aiScrollOffset - chatScrollStep(aiVisibleLines()));
            renderLiveHUD();
          }
        } else if (evType === (OsEventTypeList.SCROLL_BOTTOM_EVENT ?? 2)) {
          if (pendingSendReview) {
            if (pendingSendReview.mode === 'chat') {
              const win = reviewDraftWindow(pendingSendReview.prompt, pendingSendReview.scrollOffset);
              if (win.maxOffset > 0) {
                pendingSendReview.scrollOffset = Math.max(0, Math.min(win.maxOffset, pendingSendReview.scrollOffset + 1));
              } else {
                aiChatHistory.scroll(chatScrollStep(5), 5);
              }
            } else {
              const step = chatScrollStep(aiVisibleLines());
              const win = sliceHUDWindow(pendingSendReview.prompt, pendingSendReview.scrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
              pendingSendReview.scrollOffset = Math.max(0, Math.min(win.maxOffset, pendingSendReview.scrollOffset + step));
            }
            renderLiveHUD();
            return;
          }
          const mode = normalizeGlassesMode(config.glassesMode);
          if (mode === 'translate') {
            if (answerText) {
              stopAIAutoScroll();
              translationHistory.scroll(1);
              renderLiveHUD();
            }
          } else if (mode === 'chat') {
            stopAIAutoScroll();
            const step = chatScrollStep(aiVisibleLines());
            if (currentBodyLayout().images) {
              const win = sliceHUDWindow(aiPresentationText(), aiScrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
              aiScrollOffset = Math.min(win.maxOffset, aiScrollOffset + step);
            } else {
              aiChatHistory.scroll(step, aiVisibleLines());
            }
            renderLiveHUD();
          } else if (hintHistory.active) {
            stopAIAutoScroll();
            const win = sliceHUDWindow(aiPresentationText(), aiScrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
            if (aiScrollOffset < win.maxOffset) {
              aiScrollOffset = Math.min(win.maxOffset, aiScrollOffset + chatScrollStep(aiVisibleLines()));
              renderLiveHUD();
            } else {
              const step = hintHistory.stepNewer();
              if (step.closed) dismissAIWindow();
              else if (step.changed && step.item) showHintHistoryItem(step.item);
            }
          } else if (answerText) {
            stopAIAutoScroll();
            const win = sliceHUDWindow(aiPresentationText(), aiScrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
            if (hintStackActive()) hintStack.scroll(1);
            else aiScrollOffset = Math.min(win.maxOffset, aiScrollOffset + chatScrollStep(aiVisibleLines()));
            renderLiveHUD();
          }
        } else if (evType === OsEventTypeList.CLICK_EVENT) {
          if (pendingSendReview) {
            cancelSendReview();
            return;
          }
          const mode = normalizeGlassesMode(config.glassesMode);
          if (mode === 'ai') { handleAIChatTap({ allowTrigger: false }).catch(console.warn); return; }
          if (mode === 'chat') {
            if (isChatLongPressMode()) {
              if (chatLongPressListening && isRecording) {
                const flushed = segmenter?.flush?.();
                if (flushed) {
                  const id = activeUtterance?.id || newID();
                  activeUtterance = null; abortPendingPreview();
                  enqueueClip(flushed, true, recordingStarted + recordedBytes / 32, id);
                }
                return;
              }
            }
            if (currentBodyLayout().images) {
              clearAnswerImages();
              aiScrollOffset = 0;
              renderLiveHUD();
              return;
            }
            if (isChatManualInputMode()) return;
            ensureAlwaysOnMic();
            return;
          }
          ensureAlwaysOnMic();
        }
      });
    }
  }

  function updateConnectionState(connected, label) {
    if (!els.connectionStatus || !els.connectionText) return;
    els.connectionStatus.classList.toggle('disconnected', !connected);
    els.connectionText.textContent = label || (connected ? '연결됨' : '연결 안 됨');
  }

  // --- Display / HUD Rendering (576x288 Micro-LED) ---
  function formatLiveAIStatus() {
    const headline = withAnimatedDots(aiPhaseTitle || '생각 중', aiAnimStep);
    const lines = [headline];
    if (aiPhaseDetail) lines.push(aiPhaseDetail);
    if (aiReasoningPreview) {
      const compact = aiReasoningPreview.replace(/\s+/g, ' ').trim().slice(-42);
      if (compact) lines.push(`💭 ${compact}`);
    }
    return lines.join('\n');
  }

  function startThinkingAnimation() {
    stopThinkingAnimation();
    aiAnimStep = 0;
    function tick() {
      if (!isThinking && !processingAI) {
        aiAnimTimer = null;
        return;
      }
      aiAnimStep = (aiAnimStep + 1) % 3;
      renderLiveHUD();
      aiAnimTimer = setTimeout(tick, 450);
    }
    aiAnimTimer = setTimeout(tick, 450);
  }

  function stopThinkingAnimation() {
    if (aiAnimTimer) {
      clearTimeout(aiAnimTimer);
      aiAnimTimer = null;
    }
  }

  function stopAIAutoScroll() {
    if (aiScrollTimer) {
      clearTimeout(aiScrollTimer);
      aiScrollTimer = null;
    }
  }

  function startAIAutoScroll(maxOffset) {
    if(hintStackActive())return;
    stopAIAutoScroll();
    aiScrollOffset = 0;
    if (maxOffset <= 0) return;
    function stepScroll() {
      if (processingAI || isThinking || !answerText) {
        aiScrollTimer = null;
        return;
      }
      const win = sliceHUDWindow(aiPresentationText(), aiScrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
      if (aiScrollOffset < win.maxOffset) {
        aiScrollOffset += 1;
        renderLiveHUD();
        aiScrollTimer = setTimeout(stepScroll, hintLifetime.active?Math.min(AI_SCROLL_LINE_MS,hintLifetime.seconds*1000):AI_SCROLL_LINE_MS);
      } else {
        aiScrollTimer = null;
      }
    }
    aiScrollTimer = setTimeout(stepScroll, hintLifetime.active?Math.min(AI_SCROLL_START_MS,aiVisibleLines()*hintLifetime.seconds*1000):AI_SCROLL_START_MS);
  }

  function normalizeCaptionRetention(value){
    const seconds=Number(value);
    return [3,5,10,15,20].includes(seconds)?seconds:0;
  }

  function captionVisible(shownAt){
    return !config.captionRetention || shownAt+config.captionRetention*1000>Date.now();
  }

  function updateCaptionExpiry(){
    clearTimeout(captionExpiryTimer);
    captionExpiryTimer=null;
    const duration=config.captionRetention*1000;
    if(!duration)return;
    const now=Date.now();
    const oldestTranslation=translationHistory.entries[0];
    if(oldestTranslation && oldestTranslation.shownAt+duration<=now){
      translationHistory.expireBefore(now-duration);
      if(!translationHistory.entries.length && normalizeGlassesMode(config.glassesMode)==='translate'){
        translationDisplay={...translationDisplay,translation:''};
        answerText='';
        translationPaint=null;
        els.chatOutput.textContent=translationPhoneText(translationDisplay);
      }
    }
    const next=Math.min(...[
      captionFinal && captionFinalAt,
      (captionStable || captionDraft) && captionDraftAt,
      aiTranslatedCaption?.shownAt,
      translationHistory.entries[0]?.shownAt
    ].filter(Boolean).map(shownAt=>shownAt+duration).filter(deadline=>deadline>now));
    if(Number.isFinite(next))captionExpiryTimer=setTimeout(()=>renderLiveHUD(),next-now);
  }

  function reviewDraftWindow(prompt, offset = 0) {
    const draft = String(prompt || '').trim();
    const formatted = draft ? `> ${draft}` : '> ';
    return sliceHUDWindow(formatted, offset, 2, TRANSCRIPT_WIDTH_PX);
  }

  function syncReviewBanner() {
    if (!els.reviewBanner) return;
    els.reviewBanner.hidden = !pendingSendReview;
    if (els.reviewText) els.reviewText.textContent = pendingSendReview ? pendingSendReview.prompt : '';
    if (els.reviewSend) els.reviewSend.disabled = !pendingSendReview;
  }

  function enterSendReview(review) {
    pendingSendReview = {
      mode: review.mode,
      prompt: String(review.prompt || '').trim(),
      segmentId: review.segmentId || newID(),
      targetLang: review.targetLang || config.translateTargetLang || 'ko',
      directIntent: review.directIntent || { direct: true, search: false },
      chatSession: review.chatSession !== false,
      wakeToken: review.wakeToken,
      chatEpoch: review.chatEpoch ?? chatEpoch,
      scrollOffset: 0,
    };
    if (pendingSendReview.mode === 'ai') {
      stopWakeBlink();
      answerIsWakeInput = false;
      wakeInputListening = false;
      answerTitle = '전송 확인';
      answerText = pendingSendReview.prompt;
      answerVoicePrompt = pendingSendReview.prompt;
      answerAutoCloseEligible = false;
      aiScrollOffset = 0;
    }
    if (els.chatQuestion) els.chatQuestion.textContent = pendingSendReview.prompt;
    if (els.hintStatus) els.hintStatus.textContent = `전송 확인 · ${REVIEW_HINT_TEXT}`;
    syncReviewBanner();
    renderLiveHUD();
  }

  function cancelSendReview(notice = '전송 취소됨') {
    if (!pendingSendReview) return false;
    const wasAIMode = pendingSendReview.mode === 'ai';
    if (pendingSendReview.wakeToken) voiceWakeJobs.delete(pendingSendReview.wakeToken);
    pendingSendReview = null;
    pendingTrigger = false;
    tapQuestionAfterSequence = null;
    submittedVoiceSegment = '';
    if (wasAIMode) {
      stopWakeBlink();
      answerIsWakeInput = false;
      wakeInputListening = false;
      answerTitle = '';
      answerText = '';
      answerVoicePrompt = '';
      answerAutoCloseEligible = false;
      aiScrollOffset = 0;
    }
    if (els.hintStatus) els.hintStatus.textContent = notice;
    setHUDNotice(notice);
    syncReviewBanner();
    renderLiveHUD();
    return true;
  }

  function confirmSendReview() {
    if (!pendingSendReview) return false;
    const review = pendingSendReview;
    pendingSendReview = null;
    syncReviewBanner();
    if (review.mode === 'chat') {
      const chatTurnId = review.segmentId || newID();
      resetChatPendingSpeech();
      aiChatHistory.startTurn(chatTurnId, review.prompt);
      if (els.chatQuestion) els.chatQuestion.textContent = review.prompt;
      if (els.hintStatus) els.hintStatus.textContent = 'AI 채팅 · 대화 히스토리에 추가됨';
      renderLiveHUD();
      enqueueAI(review.segmentId, review.prompt, '', 'chat', review.targetLang, {
        directQuestion: true,
        forceSearch: review.directIntent.search,
        chatSession: true,
        chatTurnId,
        traceId: review.segmentId,
        chatEpoch: review.chatEpoch,
      });
      return true;
    }
    const wakeName = triggerLabels()[0] || 'AI';
    setWakeSubmitted(wakeName, review.prompt);
    if (els.hintStatus) els.hintStatus.textContent = 'AI 채팅 · 이전 질문·답변 참조';
    renderLiveHUD();
    enqueueAI(review.segmentId, review.prompt, '', 'ai', review.targetLang, {
      directQuestion: true,
      forceSearch: review.directIntent.search,
      chatSession: review.chatSession,
      wakeToken: review.wakeToken,
      traceId: review.segmentId,
      chatEpoch: review.chatEpoch,
    });
    return true;
  }

  function buildChatInputBarText() {
    if (captureFailure) return `> ${captureFailure.split('\n')[0]}`;
    if (pendingSendReview && pendingSendReview.mode === 'chat') {
      const win = reviewDraftWindow(pendingSendReview.prompt, pendingSendReview.scrollOffset);
      pendingSendReview.scrollOffset = win.offsetLine;
      return win.visibleText || '> ';
    }
    if (processingAI || isThinking) return '> 처리 중... / 길게 탭해서 취소';
    if ((draining || pendingClips.length) && !isChatManualListening()) return '> 음성 처리 중...';
    if (isChatLongPressMode() && !chatLongPressListening) return '> 대기 중... / 길게 눌러 입력';
    if (isChatHoldToTalkMode() && !chatHoldListening) return '> 대기 중... / 누르는 동안 말하기';
    const micActive = isRecording || capturePreparing || pendingMicOpen;
    if (!micActive) return '> 대기 중... / 탭해서 마이크 켜기';
    const draft = captionVisible(captionDraftAt) ? (captionStable + captionDraft).trim() : '';
    if (draft) return `> ${draft}`;
    if (capturePreparing || pendingMicOpen) return '> 마이크 준비 중...';
    if (draining || pendingClips.length) return '> 음성 처리 중...';
    return isChatHoldToTalkMode() ? (config.confirmBeforeSend ? '> 듣는 중... (떼면 확인)' : '> 듣는 중... (떼면 전송)') : '> 듣는 중...';
  }

  function buildTranscriptSectionText() {
    if (captureFailure) return captureFailure;
    const draft = captionVisible(captionDraftAt)?captionStable + captionDraft:'';
    const transcriptLines = [
      captionVisible(captionFinalAt)?captionFinal:'',
      draft ? draft + (captionDraft ? ' …' : '') : ''
    ].filter(Boolean);
    if (transcriptLines.length) {
      return transcriptLines.join('\n');
    }
    if (transcriptStatusMessage) return transcriptStatusMessage;
    const status=captureStatus();
    if(status && (capturePreparing || pendingMicOpen || isRecording))return status;
    return captureListening()
      ? (config.voiceMode === 'continuous' ? '듣는 중... 말하는 동안 자막이 갱신됩니다.' : '듣는 중... 다시 탭하면 전송합니다.')
      : '녹음 정지';
  }

  function renderHUDContainers(aiFullText, aiWindowText, aiMetaLabel, transcriptFullText, pageInfo = 'P 1/1', scrollRatio = 0) {
    const badgeLabel = glassesModeBadgeText(config.glassesMode, config.translateTargetLang);
    const activeMode=normalizeGlassesMode(config.glassesMode);
    const translateMode=activeMode==='translate';
    const chatMode=activeMode==='chat';
    const body=currentBodyLayout();
    const bottomPhoneText=translateMode?translationReplyText(translationDisplay):chatMode?buildChatInputBarText():transcriptFullText;
    if (els.hudScreen) {
      els.hudScreen.classList.toggle('hud-subtitles',subtitleOnly());
      els.hudScreen.classList.toggle('hud-ai-mode',!translateMode && !chatMode);
      els.hudScreen.classList.toggle('hud-chat-mode',chatMode);
      els.hudScreen.classList.toggle('hud-hint-stack',(body.cards?.length || 0)>1);
      const aiCursor = !chatMode && !body.hint && !hintLifetime.active && (isThinking || processingAI) && !(translateMode && config.chromeTranslation!==false) ? '<span class="hud-cursor"></span>' : '';
      const aiTranslation=!!visibleAITranslation();
      const txCursor = (!translateMode && !chatMode && !aiTranslation && !isThinking && !processingAI && isRecording) ? '<span class="hud-cursor"></span>' : '';
      const previewBody=escapeHtml(aiFullText);
      const stackedMarkup=body.cards?.map((card,i)=>`<div class="hud-ai-box hud-hint-box" data-hint-card="${card.id}" style="flex:0 0 auto;--hud-content-lines:${card.rows}"><div class="hud-ai-header"><span id="${i?'hud-ai-badge-older':'hud-ai-badge'}" class="hud-ai-badge">${escapeHtml(card.title)}</span><span id="${i?'hud-ai-meta-older':'hud-ai-meta'}" class="hud-ai-meta">${card.remaining===null?'':`${card.remaining}초`}</span></div><div id="${i?'hud-ai-body-older':'hud-ai-body'}" class="hud-ai-body">${escapeHtml(card.text)}</div></div>`).join('');
      if(subtitleOnly()){
        els.hudScreen.innerHTML=`<div class="hud-subtitle-status-text">${escapeHtml(currentHUDHeader())}</div><div id="hud-ai-body" class="hud-subtitle-text" style="height:${subtitleLineCount()*27}px;flex:0 0 ${subtitleLineCount()*27}px">${escapeHtml(aiWindowText)}</div>`;
      }
      else els.hudScreen.innerHTML =
        (stackedMarkup || (body.show?`<div class="hud-ai-box${body.hint?' hud-hint-box':''}${body.borderless?' hud-ai-borderless':''}"${!translateMode?` style="flex:0 0 auto;--hud-content-lines:${body.contentLines}"`:''}>` +
          (translateMode || body.titleHeight?`<div class="hud-ai-header">` +
            `<span id="hud-ai-badge" class="hud-ai-badge">${escapeHtml(body.hint?body.title:badgeLabel)}</span>` +
            `<span id="hud-ai-meta" class="hud-ai-meta">${escapeHtml(!translateMode?(hintLifetime.active?`${hintLifetime.remaining}초`:''):config.chromeTranslation!==false?'':aiMetaLabel)}</span>` +
          `</div>`:'') +
          `<div id="hud-ai-body" class="hud-ai-body">${previewBody}${aiCursor}</div>` +
        `</div>`:'')) +
        (body.showTranscript?`<div class="hud-transcript-box${translateMode?' hud-translation-replies':chatMode?' hud-chat-input-box':''}">` +
          (chatMode?'':`<div class="hud-transcript-label">${translateMode?'예상 답변':aiTranslation?'번역':'전사'}</div>`) +
          `<div id="hud-transcript-body" class="hud-transcript-body">${escapeHtml(bottomPhoneText)}${txCursor}</div>` +
        `</div>`:'');
      const aiBodyEl = typeof document.getElementById === 'function' ? document.getElementById('hud-ai-body') : null;
      if (!body.cards && aiBodyEl && typeof aiBodyEl.scrollHeight === 'number' && typeof aiBodyEl.clientHeight === 'number') {
        const maxScroll = Math.max(0, aiBodyEl.scrollHeight - aiBodyEl.clientHeight);
        aiBodyEl.scrollTop = Math.round(maxScroll * Math.max(0, Math.min(1, scrollRatio)));
      }
    }
    if(body.cards)for(let i=0;i<body.cards.length;i++){
      const card=body.cards[i],el=document.getElementById(i?'hud-ai-body-older':'hud-ai-body');
      if(el && typeof el.scrollHeight==='number')el.scrollTop=Math.round(Math.max(0,el.scrollHeight-el.clientHeight)*(card.maxOffset?card.offsetLine/card.maxOffset:0));
    }
    if (els.hudPageIndicator) {
      els.hudPageIndicator.hidden=subtitleOnly();
      els.hudPageIndicator.textContent = pageInfo;
    }

    applyHUDPreviewBrightness();
    const nextTitle=body.show && !translateMode && (body.cards || body.titleHeight)?(body.titles?.[0] || aiTitleLine(body.title,hintLifetime.remaining)):'';
    const titleChanged=nextTitle!==lastAITitleContent;lastAITitleContent=nextTitle;
    const nextSecondTitle=body.titles?.[1] || '',secondTitleChanged=nextSecondTitle!==lastSecondAITitleContent;lastSecondAITitleContent=nextSecondTitle;
    const nextAI=body.show?String((body.cards?.length>1?body.cards[0].visibleText:aiWindowText) || (subtitleOnly()?' ':'')).slice(0,2000):'';
    if(translateMode && translationPaint && translationPaint.content!==nextAI)translationPaint={...translationPaint,content:nextAI,acked:false};
    const nextTx=body.showTranscript?String(transcriptFullText || '').slice(0,2000):'';
    const aiCaptionPaint=visibleAITranslation()?translationPaint:null;
    if(aiCaptionPaint && aiCaptionPaint.content!==nextTx){
      translationPaint={...aiCaptionPaint,content:nextTx,acked:false};
    }
    const txBrightness=hudTextBrightness(4),txBrightnessChanged=txBrightness!==lastTranscriptBrightness;
    lastTranscriptBrightness=txBrightness;
    const txPreview=document.getElementById('hud-transcript-body');
    if(txPreview){
      txPreview.style.opacity='1';
      txPreview.style.color=hudPreviewColor(txBrightness);
      txPreview.style.textShadow=txBrightness===4?'':'none';
    }
    const nextOlderBody=body.cards?.length>1?(body.cards[1].visibleText || ' '):'',olderBodyChanged=nextOlderBody!==lastOlderBodyHUDContent;lastOlderBodyHUDContent=nextOlderBody;
    const aiChanged=nextAI!==lastAIHUDContent,txChanged=nextTx!==lastTranscriptHUDContent;
    lastAIHUDContent=nextAI;lastTranscriptHUDContent=nextTx;
    if(displayReady){
      if(!translateMode && body.show && !body.images && (body.cards || body.titleHeight) && titleChanged)pendingHUD.set(9,{containerID:9,containerName:'ai-title',content:nextTitle});
      if(translateMode || !body.show || body.images || (!body.cards && !body.titleHeight))pendingHUD.delete(9);
      if(body.cards?.length>1 && secondTitleChanged)pendingHUD.set(10,{containerID:10,containerName:'hint-title-older',content:nextSecondTitle});
      if(!(body.cards?.length>1)){pendingHUD.delete(10);pendingHUD.delete(12);}
      if(body.cards?.length>1 && olderBodyChanged)pendingHUD.set(12,{containerID:12,containerName:'hint-body-older',content:nextOlderBody,auditHints:body.cards[1].auditMeta?[body.cards[1].auditMeta]:[]});
      if(!(body.cards?.length>1))pendingHUD.delete(12);
      if(body.show && aiChanged)pendingHUD.set(1,{containerID:1,containerName:'gateway',content:nextAI,auditHints:body.cards?.length>1?(body.cards[0].auditMeta?[body.cards[0].auditMeta]:[]):visibleHintAudits(),translationPaint:translateMode?translationPaint:null});
      if(!body.show)pendingHUD.delete(1);
      if(!body.showTranscript)pendingHUD.delete(4);
      if(body.showTranscript && (txChanged || txBrightnessChanged || aiCaptionPaint && !aiCaptionPaint.acked)){
        pendingHUD.set(4,{containerID:4,containerName:'transcript',content:nextTx,translationPaint:aiCaptionPaint?translationPaint:null});
      }
      if(pendingHUD.size || nativeTranslateLayout!==translateMode || nativeBodyLayoutKey!==body.key || nativeHeaderLayoutKey!==currentHeaderLayout(translateMode).key)flushHUD();
    }
  }

  function updateHUD(text, pageInfo = 'P 1/1') {
    transcriptStatusMessage = String(text || '');
    renderLiveHUD(pageInfo);
  }

  function acknowledgeTranslationPaint(paint,content){
    if(!paint || paint.content!==content)return;
    const values={sdk_failed:0};
    if(!paint.acked){paint.acked=true;values.sdk_ms=Date.now()-paint.at;}
    translationMetrics.record(paint.id,values);
  }

  // Serialize and coalesce updates so streamed tokens do not flood Bluetooth.
  async function flushHUD() {
    if (sendingHUD || !hudTransport.ready) return;
    sendingHUD = true;let sendingHintMeta=[],sendingPaint=null;
    try {
      while (displayReady && hudTransport.ready) {
        sendingHintMeta=[];sendingPaint=null;
        if(headPaused){
          if(!nativeHeadBlank){
            if(!await hudTransport.call(()=>bridge.rebuildPageContainer(blankHeadPage())))throw Error('빈 화면 전환 실패');
            nativeHeadBlank=true;nativePickerKey='';nativeBodyLayoutKey='';nativeHeaderLayoutKey='';lastNativeHeaderText='';
          }
          pendingHUD.clear();if(!headPaused)continue;break;
        }
        if(nativeHeadBlank){nativeHeadBlank=false;nativeBodyLayoutKey='';nativeHeaderLayoutKey='';}
        if(settingsPicker){
          const picker=settingsPicker;
          if(nativePickerKey!==picker.pageKey){
            if(!await hudTransport.call(()=>bridge.rebuildPageContainer(settingsPickerPage(picker))))throw Error('설정 선택 화면 생성 실패');
            nativePickerKey=picker.pageKey;
            continue;
          }
          break; // Retain coalesced HUD updates until the picker closes.
        }
        const translate=normalizeGlassesMode(config.glassesMode)==='translate';
        const header=currentHeaderLayout(translate);
        const body=currentBodyLayout();
        if(nativeBodyLayoutKey!==body.key || nativePickerKey || nativeMenuSource!==config.audioInputSource || nativeTranslateLayout!==translate || nativeHeaderLayoutKey!==header.key){
          const paint=translationPaint;const shownHints=visibleHintAudits();sendingHintMeta=shownHints;
          const page=hudPage(translate,header,body);
          const paintContainer=translate?1:visibleAITranslation()?4:null;
          const paintText=page.textObject.find(c=>c.containerID===paintContainer)?.content;
          sendingPaint=paint?.content===paintText?paint:null;
          const success=await hudTransport.call(()=>bridge.rebuildPageContainer(page));
          if(!success)throw new Error('안경 화면 배치 변경 실패');
          acknowledgeTranslationPaint(sendingPaint,paintText);
          if(!translate && body.show)shownHints.forEach(hintDeviceDisplayed);
          const allowed=new Set([...page.textObject,...page.imageObject].map(c=>c.containerID));
          for(const id of pendingHUD.keys())if(!allowed.has(id))pendingHUD.delete(id);
          nativePickerKey='';nativeMenuSource=config.audioInputSource;nativeTranslateLayout=translate;nativeHeaderLayoutKey=header.key;nativeBodyLayoutKey=body.key;
          if(!body.show)pendingHUD.delete(1);
          if(translate || !body.show || body.images || (!body.cards && !body.titleHeight))pendingHUD.delete(9);
          if(!(body.cards?.length>1)){pendingHUD.delete(10);pendingHUD.delete(12);}
          if(!body.showTranscript)pendingHUD.delete(4);
          lastNativeHeaderText=page.textObject.find(c=>c.containerID===3)?.content || '';
          if(body.images){
            chatImageContainers(body.images.length).forEach((container,index)=>{
              pendingHUD.set(container.containerID,{containerID:container.containerID,containerName:container.containerName,imageData:body.images[index]});
            });
          }
          continue;
        }
        if(subtitleOnly())for(const id of [...pendingHUD.keys()])if(![1,3].includes(id))pendingHUD.delete(id);
        if(!pendingHUD.size)break;
        const [id, update] = pendingHUD.has(1)?[1,pendingHUD.get(1)]:pendingHUD.entries().next().value;
        pendingHUD.delete(id);
        if(update.imageData){
          try{
            const result=await hudTransport.call(()=>bridge.updateImageRawData(update));
            if(result!=='success')throw Error(`이미지 전송 실패: ${result}`);
          }catch(error){
            if(!hudTransport.ready)throw error;
            console.warn('Chat image unavailable; showing text:',error);
            clearAnswerImages();
            renderLiveHUD();
          }
        }else{
          const {auditHints:shownHints=[],translationPaint:paint,...payload}=update;sendingHintMeta=shownHints;sendingPaint=paint?.content===payload.content?paint:null;
          const success = await hudTransport.call(()=>bridge.textContainerUpgrade({...payload,textColor:hudTextBrightness(id)}));
          if (!success) throw new Error('안경 화면 갱신 실패');
          acknowledgeTranslationPaint(sendingPaint,payload.content);
          shownHints.forEach(hintDeviceDisplayed);
        }

      }
    } catch (err) {
      if(sendingPaint)translationMetrics.record(sendingPaint.id,{sdk_failed:1});
      sendingHintMeta.forEach(meta=>auditHint(meta,'device_error',{reason:'sdk_transport_error',text:JSON.stringify({message:String(err.message || err).slice(0,240),connected:hudTransport.connected})}));
      console.warn('Bridge display push error:', err);
      updateConnectionState(false, err.message);
    } finally {
      sendingHUD = false;
    }
  }

  function renderHUDStatus() {
    const date=new Date();
    const text = hudStatusText(glassesBattery,date);
    if(els.hudStatus)els.hudStatus.textContent = text;
    if (displayReady && !iconOnlyHeader() && !subtitleOnly() && text !== lastStatus) {
      pendingHUD.set(2, {containerID: 2, containerName: 'status', content: rightAlignedStatusText(glassesBattery,date)});
      flushHUD();
    }
    lastStatus = text;
  }

  function currentTranslationHeader(){
    const micOn=captureListening();
    return translationHeaderText({
      compact:subtitleOnly(),
      source:translationDirection.pair.split('>')[0] || config.translateSourceLang || 'auto',
      target:translationDirection.pair.split('>')[1] || config.translateTargetLang,
      micOn,
      running:isRecording || capturePreparing || processingAI || isThinking || translating,
      listening:micOn,
      detail:captureStatus() || (draining || pendingClips.length?'전사 중...':''),
      phase:(isThinking || processingAI)?aiPhaseTitle:'',
      translating,
      elapsedSec:currentPhaseElapsedSec(),
      error:captureFailure || micCloseUncertain?'오류':translationFailure
    });
  }
  function captureListening(){return (config.audioInputSource!=='glasses' || hudTransport.connected) && isRecording && !capturePreparing && !pendingMicOpen && !micCloseUncertain && !micStopPromise;}
  function captureStatus(){
    if(config.audioInputSource==='glasses' && !hudTransport.connected)return '안경 연결 대기';
    if(micStopPromise || pendingMicCloses.size)return '마이크 정지 중...';
    if(pendingMicOpen)return '마이크 연결 중...';
    if(capturePreparing)return '음성 엔진 준비 중...';
    if(!captureListening())return '';
    if(!receivedCaptureAudio)return '듣는 중';
    if(activeFinalClip?.busyAttempts)return '전사 처리 중...';
    return '';
  }
  function setHUDNotice() {
    queueHudIcons();
  }
  function currentHUDHeader(){
    const mode=normalizeGlassesMode(config.glassesMode);
    if(mode==='translate')return currentTranslationHeader();
    const micOn=captureListening();
    const error=micCloseUncertain?'마이크 종료 확인 실패':captureFailure?'전사 오류':'';
    const detail=captureStatus() || (pendingSendReview?'전송 확인':aiHoldListening?(config.confirmBeforeSend?'듣는 중 (떼면 확인)':'듣는 중 (떼면 전송)'):pendingTrigger?'질문 대기':draining || pendingClips.length?'전사 중...':'');
    return modeHeaderText({
      mode,
      compact:iconOnlyHeader(),
      micOn,
      listening:micOn,
      running:isRecording || capturePreparing || processingAI || isThinking || draining || pendingClips.length>0,
      phase:(isThinking || processingAI)?aiPhaseTitle:'',
      elapsedSec:currentPhaseElapsedSec(),
      error,
      detail,
      trigger:triggerLabels()[0] || ''
    });
  }
  function triggerLabels() {
    const seen = new Set();
    return config.triggerWord.split(/[,，;\n]/u).map(value=>value.trim()).filter(value=>{
      const key=value.normalize('NFC').replace(/\s/gu,'').toLowerCase();
      if(!key || seen.has(key))return false;
      seen.add(key);return true;
    });
  }
  function transcriptNotice() { setHUDNotice(); }
  function renderLiveHUD(overridePageInfo) {
    updateCaptionExpiry();
    if(headPaused){
      if(els.hudScreen)els.hudScreen.innerHTML='<div class="hud-head-paused">화면/STT 일시정지 · 고개 제스처 또는 재개 버튼으로 다시 켜기</div>';
      els.headResume.hidden=false;flushHUD();return;
    }
    queueHudIcons();
    if(subtitleOnly()){const text=subtitleWindow();renderHUDContainers(text,text,'','','',1);return;}
    const chromeTranslateMode=normalizeGlassesMode(config.glassesMode)==='translate' && config.chromeTranslation!==false;
    const notice=currentHUDHeader();if(!els.hudNotice || els.hudNotice.textContent!==notice)setHUDNotice(notice);
    const triggerQuestion=normalizeGlassesMode(config.glassesMode)==='ai' && config.triggerTranscriptOnly?triggerTranscriptText():'';
    const transcriptRaw=visibleAITranslation() || triggerQuestion || buildTranscriptSectionText();
    const body=currentBodyLayout();
    const transcriptWin = sliceHUDWindow(transcriptRaw, Infinity, Math.max(1,body.transcriptLines), TRANSCRIPT_WIDTH_PX);
    const transcriptGlassesText = normalizeGlassesMode(config.glassesMode)==='translate'
      ? translationReplyText(translationDisplay,TRANSCRIPT_WIDTH_PX) : body.showTranscript?(transcriptWin.visibleText || transcriptRaw):'';


    if(normalizeGlassesMode(config.glassesMode)==='chat'){
      if(body.images && answerText){
        const win=sliceHUDWindow(aiPresentationText(),aiScrollOffset,aiVisibleLines(),AI_BOX_WIDTH_PX);
        const ratio=win.maxOffset>0?win.offsetLine/win.maxOffset:0;
        renderHUDContainers(answerText,win.visibleText,'이미지 · 탭하여 닫기','',overridePageInfo || `P ${win.page}/${win.totalPages}`,ratio);
        return;
      }
      const chatInputText = (pendingSendReview && pendingSendReview.mode === 'chat')
        ? buildChatInputBarText()
        : (sliceHUDWindow(buildChatInputBarText(),Infinity,2,TRANSCRIPT_WIDTH_PX).visibleText || '> 듣는 중...');
      const chatBottomNative=`${horizontalHUDRule(TRANSCRIPT_WIDTH_PX)}\n${chatInputText}`;
      if(aiChatHistory.length){
        const win=aiChatHistory.window(body.contentLines);
        const ratio=win.maxOffset>0?win.offsetLine/win.maxOffset:1;
        renderHUDContainers(win.fullText,win.visibleText,win.follow?'채팅':`P ${win.page}/${win.totalPages}`,chatBottomNative,overridePageInfo || `P ${win.page}/${win.totalPages}`,ratio);
        return;
      }
      renderHUDContainers(' ',' ','대기',chatBottomNative,overridePageInfo || 'P 1/1',0);
      return;
    }

    if(normalizeGlassesMode(config.glassesMode)==='translate' && translationHistory.entries.length){
      const win=translationHistory.window();
      const ratio=win.maxOffset>0?win.offsetLine/win.maxOffset:0;
      renderHUDContainers(win.fullText,win.visibleText,'',transcriptGlassesText,overridePageInfo || `P ${win.page}/${win.totalPages}`,ratio);
      return;
    }

    if(pendingSendReview && pendingSendReview.mode==='ai' && normalizeGlassesMode(config.glassesMode)==='ai'){
      const win=sliceHUDWindow(pendingSendReview.prompt,pendingSendReview.scrollOffset,body.contentLines,AI_BOX_WIDTH_PX);
      pendingSendReview.scrollOffset=win.offsetLine;
      const ratio=win.maxOffset>0?win.offsetLine/win.maxOffset:0;
      renderHUDContainers(pendingSendReview.prompt,win.visibleText,'전송 확인','',overridePageInfo || `P ${win.page}/${win.totalPages}`,ratio);
      return;
    }
    if(body.cards){renderHUDContainers(answerText,body.nativeBody,'',transcriptGlassesText,overridePageInfo || `카드 ${body.cards.length}/${config.hintCardCount}`);return;}
    if (answerText) {
      const win = !chromeTranslateMode && normalizeGlassesMode(config.glassesMode)==='ai' && hintLifetime.active?hintCountdownWindow(answerText,answerTitle,aiScrollOffset,bottomCaptionHidden(),hintLifetime.remaining):body.hint?hintWindow(answerText,answerTitle,aiScrollOffset,bottomCaptionHidden()):sliceHUDWindow(aiPresentationText(), chromeTranslateMode && liveTranslationDraft?Infinity:aiScrollOffset, aiVisibleLines(), AI_BOX_WIDTH_PX);
      const pageInfo = overridePageInfo || `P ${win.page}/${win.totalPages}`;
      const ratio = win.maxOffset > 0 ? win.offsetLine / win.maxOffset : 0;
      const meta = win.maxOffset > 0
        ? `자동 스크롤 ${win.offsetLine + 1}/${win.maxOffset + 1}`
        : '응답 완료';
      renderHUDContainers(answerText, win.visibleText, meta, transcriptGlassesText, pageInfo, ratio);
      return;
    }

    const mode = normalizeGlassesMode(config.glassesMode);
    let idleAI = 'AI 대기 중 · 길게 누르거나 호출어로 부른 뒤 질문하세요.';
    if (mode === 'ai') {
      idleAI = 'AI 모드 · 평소에는 힌트, 길게 누르기 또는 호출어 뒤 질문에는 AI 채팅으로 답합니다.';
    } else if (mode === 'translate') {
      const langShort = targetLanguageLabel(config.translateTargetLang, true);
      idleAI = `번역 모드 (→${langShort}) · 말하면 번역과 긍정/부정 답변을 표시합니다.`;
    }
    if(chromeTranslateMode)idleAI='';
    renderHUDContainers(idleAI, idleAI, '대기', transcriptGlassesText, overridePageInfo || 'P 1/1', 0);
  }

  function applyGlassesStatus(status) {
    if (!glassesSN || status?.sn !== glassesSN) return;
    if(status.connectType){hudTransport.setConnected(status.connectType==='connected');if(!hudTransport.connected)receivedCaptureAudio=false;}
    if (status.connectType === 'disconnected' || status.connectType === 'none'){glassesBattery = null;headImuActive=false;headDetector.reset();}
    else{if (typeof status.batteryLevel === 'number') glassesBattery = status.batteryLevel;if(config.headGestureEnabled && displayReady)syncHeadIMU().catch(headGestureError);}
    renderHUDStatus();renderLiveHUD();
  }
  async function refreshGlassesBattery() {
    if (typeof bridge?.getDeviceInfo !== 'function') return;
    try {
      const info = await storageCall(bridge.getDeviceInfo());
      if (!info) { glassesBattery = null; renderHUDStatus(); return; }
      if (!['g1', 'g2'].includes(info.model)) return;
      if (glassesSN !== info.sn) glassesBattery = null;
      glassesSN = info.sn;
      applyGlassesStatus(info.status);
    } catch (err) { console.warn('Glasses battery unavailable:', err.message); }
  }
  function startHUDStatus() {
    renderHUDStatus();
    if (typeof bridge.onDeviceStatusChanged === 'function') {
      unsubscribeDeviceStatus = bridge.onDeviceStatusChanged(status => {
        if (!glassesSN) refreshGlassesBattery();
        else applyGlassesStatus(status);
      });
    }
    refreshGlassesBattery();
    function tickStatus() {
      renderHUDStatus();
      refreshGlassesBattery();
      statusTimer = setTimeout(tickStatus, 60000 - Date.now()%60000);
    }
    statusTimer = setTimeout(tickStatus, 60000 - Date.now()%60000);
    window.addEventListener?.('pagehide', () => {
      clearTimeout(statusTimer);
      unsubscribeDeviceStatus?.();
      displayReady = false;cancelHeadCalibration();syncHeadIMU().catch(()=>{});
      pendingHUD.clear();
    }, {once:true});
  }

  // --- Voice capture, continuous VAD and durable transcript pipeline ---
  function newID() { return window.crypto?.randomUUID?.() || `${Date.now()}-${Math.random().toString(36).slice(2)}`; }
  function resetCaptureTimers() {
    clearTimeout(captureTimer); clearTimeout(manualTimer);
    captureTimer = manualTimer = null;
  }
  function setVoiceHint(text) { if (els.actionHint) els.actionHint.textContent = text; }

  async function microphoneCall(promise) {
    let timer;
    try {
      return await Promise.race([promise,new Promise((_,reject)=>{
        timer=setTimeout(()=>reject(new Error('마이크 응답 시간 초과')),5000);
      })]);
    } finally {clearTimeout(timer);}
  }
  function showMicStopped() {
    els.voiceBtn?.classList.remove('active');
    els.voiceBtn?.setAttribute?.('aria-pressed','false');
    els.voiceBtn?.setAttribute?.('aria-label','녹음 시작');
    els.voiceMode.disabled=false;els.triggerWord.disabled=false;els.sttEngine.disabled=false;els.audioInputSource.disabled=false;syncGlassesInputUI();
    if (!captureFailure && !micCloseUncertain) transcriptStatusMessage = '';
    setHUDNotice(pendingClips.length || draining ? '녹음 정지 · 남은 전사 처리 중' : '녹음 정지');
    setVoiceHint(pendingClips.length || draining ? '마이크 꺼짐 · 남은 음성만 처리 중' : '마이크 꺼짐 · 탭하면 녹음 시작');
    if(!captureFailure && !pendingClips.length && !draining)renderLiveHUD();
  }
  async function confirmMicrophoneOff() {
    const generation=captureGeneration;
    const closing=Promise.resolve().then(()=>bridge.audioControl(false));
    pendingMicCloses.add(closing);
    closing.then(()=>pendingMicCloses.delete(closing),()=>pendingMicCloses.delete(closing));
    const closed = await microphoneCall(closing);
    if(generation!==captureGeneration)return;
    if (!closed) throw new Error('Even 앱이 마이크 종료를 확인하지 않았습니다.');
    if (pendingMicOpen) {
      micCloseUncertain=true;
      setHUDNotice('마이크 정지 확인 중');
      setVoiceHint('마이크 시작 응답을 기다린 뒤 종료를 다시 확인합니다.');
    } else {
      micMayBeOpen=false;micCloseUncertain=false;
      showMicStopped();
    }
  }

  async function toggleVoiceRecording({fromSourceSwitch=false,fromHeadResume=false,fromStartup=false}={}) {
    if(!fromStartup)startupSTT.cancel();
    if(headPaused && !fromHeadResume){if(!fromSourceSwitch)return resumeHeadSession();return;}
    if(inputSwitchPromise && !fromSourceSwitch){resumeAfterSettings=false;await stopVoiceRecording();return;}
    // Stop has priority even while warmup or microphone-open is awaiting a reply.
    if (isRecording || capturePreparing || pendingMicOpen || micCloseUncertain || pendingMicCloses.size) {
      await stopVoiceRecording();return;
    }
    if (micBusy || micStopPromise || (inputSwitchPromise && !fromSourceSwitch)) return;
    if (!displayReady) { updateHUD('Even 앱에서 G2에 연결한 뒤 시작하세요.'); return; }
    micBusy=true;capturePreparing=true;
    const generation=++captureGeneration;
    const controller=new AbortController();captureAbort=controller;
    els.voiceBtn?.classList.add('active');
    els.voiceBtn?.setAttribute?.('aria-label','녹음 준비 취소');
    setHUDNotice('녹음 준비 중 · MIC로 취소');
    let startingTask;
    try {
      startingTask=startVoiceRecording(generation,controller.signal);
      captureTask=startingTask;await startingTask;
    } catch (err) {
      if(generation!==captureGeneration || controller.signal.aborted){
        if(pendingMicOpen){micCloseUncertain=true;setHUDNotice('마이크 상태 확인 필요');setVoiceHint('마이크 시작 응답이 없습니다. 앱을 완전히 닫아주세요.');}
        return;
      }
      isRecording=false;chatHoldListening=false;clearAIHoldState();resetCaptureTimers();
      if(micMayBeOpen || pendingMicOpen) await stopVoiceRecording(false);
      else showMicStopped();
      setVoiceHint('녹음 실패 · 마이크 권한과 G2 연결을 확인하세요');
      updateHUD(`마이크 오류: ${err.message}`);
    } finally {
      if(captureAbort===controller)captureAbort=null;
      capturePreparing=false;micBusy=false;
      if(captureTask===startingTask)captureTask=null;
    }
  }

  function cancelCurrentVoiceQuestion(){
    dismissedQuestionThroughSequence=nextCaptureSequence;
    submittedVoiceSegment='';
    for(const id of [activeUtterance?.id,previewWakeId])if(id)dismissedVoiceSegments.add(id);
    while(dismissedVoiceSegments.size>32)dismissedVoiceSegments.delete(dismissedVoiceSegments.values().next().value);
    previewWakeId='';previewWakePrompt='';previewIntent.reset();
  }

  function startAIHoldToTalk() {
    if (aiHoldListening || headPaused || normalizeGlassesMode(config.glassesMode) !== 'ai') return;
    startupSTT.cancel();
    ++tapChatGeneration;
    if (!isRecording) {
      if (micCloseUncertain || pendingMicCloses.size) {
        setVoiceHint('마이크 종료 상태를 확인한 뒤 MIC 버튼으로 다시 시작하세요');
        return;
      }
      aiHoldListening = true;
      aiHoldBuffer = [];
      aiHoldBytes = 0;
      if (aiHoldTimer) clearTimeout(aiHoldTimer);
      aiHoldTimer = setTimeout(() => { finishAIHoldToTalk(true); }, 60000);
      if (answerText) dismissAIWindow();
      else { chatEpoch++; aiAbortController?.abort(); pendingAI.length = 0; }
      hintGate.reset();
      hintLifetime.clear();
      clearHintStack();
      voiceWakeJobs.clear();
      pendingTrigger = false;
      submittedVoiceSegment = '';
      tapQuestionAfterSequence = nextCaptureSequence;
      const name = triggerLabels()[0] || 'AI';
      answerAutoCloseEligible = false;
      answerVoicePrompt = '';
      setWakeListening(name, '');
      if (els.hintStatus) {
        els.hintStatus.textContent = config.confirmBeforeSend
          ? 'AI 질문 듣는 중 · 누르는 동안 말하고 떼면 확인'
          : 'AI 질문 듣는 중 · 누르는 동안 말하고 떼면 전송';
      }
      setHUDNotice(config.confirmBeforeSend ? '듣는 중 (떼면 확인)' : '듣는 중 (떼면 전송)');
      renderLiveHUD();
      const startHold = () => {
        if (normalizeGlassesMode(config.glassesMode) === 'ai' && aiHoldListening && !isRecording && !capturePreparing && !pendingMicOpen) {
          toggleVoiceRecording().catch(console.warn);
        }
      };
      if (!capturePreparing && !pendingMicOpen) {
        if (micStopPromise) micStopPromise.finally(startHold);
        else startHold();
      }
      return;
    }
    // Archive pre-hold speech so it never consumes the held question.
    const prior = segmenter?.flush();
    if (prior) enqueueClip(prior, true, recordingStarted + recordedBytes / 32, activeUtterance?.id || newID());
    activeUtterance = null;
    abortPendingPreview();
    previewIntent.reset();
    previewWakeId = '';
    previewWakePrompt = '';
    if (answerText) dismissAIWindow();
    else { chatEpoch++; aiAbortController?.abort(); pendingAI.length = 0; }
    hintGate.reset();
    hintLifetime.clear();
    clearHintStack();
    voiceWakeJobs.clear();
    pendingTrigger = false;
    submittedVoiceSegment = '';
    tapQuestionAfterSequence = nextCaptureSequence;
    aiHoldListening = true;
    aiHoldBuffer = [];
    aiHoldBytes = 0;
    if (aiHoldTimer) clearTimeout(aiHoldTimer);
    aiHoldTimer = setTimeout(() => { finishAIHoldToTalk(true); }, 60000);
    const name = triggerLabels()[0] || 'AI';
    answerAutoCloseEligible = false;
    answerVoicePrompt = '';
    setWakeListening(name, '');
    if (els.hintStatus) {
      els.hintStatus.textContent = config.confirmBeforeSend
        ? 'AI 질문 듣는 중 · 누르는 동안 말하고 떼면 확인'
        : 'AI 질문 듣는 중 · 누르는 동안 말하고 떼면 전송';
    }
    setHUDNotice(config.confirmBeforeSend ? '듣는 중 (떼면 확인)' : '듣는 중 (떼면 전송)');
    renderLiveHUD();
  }

  function finishAIHoldToTalk(submit = true) {
    if (!aiHoldListening) return;
    const bytes = aiHoldBuffer.length ? mergePCM(aiHoldBuffer) : null;
    const segId = activeUtterance?.id || newID();
    clearAIHoldState();
    activeUtterance = null;
    abortPendingPreview();
    segmenter?.reset?.();
    if (submit && bytes && bytes.length >= 3200) {
      submittedVoiceSegment = segId;
      const name = triggerLabels()[0] || 'AI';
      stopWakeBlink();
      wakeInputListening = false;
      answerText = previewWakePrompt ? `${name}: ${previewWakePrompt}` : `${name}: 질문 전사 중…`;
      if (els.chatOutput) els.chatOutput.textContent = answerText;
      if (els.hintStatus) {
        els.hintStatus.textContent = config.confirmBeforeSend
          ? '음성 입력 완료 · 전사 후 전송 확인'
          : '음성 입력 완료 · 질문 전사 중';
      }
      setHUDNotice('질문 전사 중');
      renderLiveHUD();
      enqueueClip(bytes, false, recordingStarted + recordedBytes / 32, segId, { holdQuestion: true });
      return;
    }
    tapQuestionAfterSequence = null;
    previewWakeId = '';
    previewWakePrompt = '';
    stopWakeBlink();
    answerIsWakeInput = false;
    wakeInputListening = false;
    answerTitle = '';
    answerText = '';
    answerVoicePrompt = '';
    if (els.chatOutput) els.chatOutput.textContent = '';
    if (els.hintStatus) els.hintStatus.textContent = '';
    setHUDNotice();
    renderLiveHUD();
  }

  async function handleAIChatTap({ allowTrigger = true } = {}){
    if(aiHoldListening){
      finishAIHoldToTalk(false);
      return;
    }
    if(isRecording && !submittedVoiceSegment && (pendingTrigger || previewWakeId) && submitBufferedVoiceQuestion())return;
    if(answerText || pendingTrigger || tapChatPromise){
      ++tapChatGeneration;cancelCurrentVoiceQuestion();
      pendingTrigger=false;tapQuestionAfterSequence=null;
      if(answerText)dismissAIWindow();
      else {
        chatEpoch++;aiAbortController?.abort();pendingAI.length=0;
        previewWakeId='';previewWakePrompt='';voiceWakeJobs.clear();hintGate.reset();
        stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerTitle=answerVoicePrompt='';renderLiveHUD();
      }
      return;
    }
    if(!allowTrigger)return;
    return requestTappedAIChat();
  }

  function submitBufferedVoiceQuestion(){
    const queued=pendingClips.find(clip=>clip.mode==='ai' && clip.epoch===recognitionEpoch &&
      clip.sequence>dismissedQuestionThroughSequence && !dismissedVoiceSegments.has(clip.segmentId) &&
      (pendingTrigger && (tapQuestionAfterSequence===null || clip.sequence>tapQuestionAfterSequence) || clip.segmentId===previewWakeId));
    const bytes=queued?null:segmenter?.flush();
    if(!queued && !bytes)return false;
    submittedVoiceSegment=queued?.segmentId || activeUtterance?.id || newID();
    const name=triggerLabels()[0] || 'AI';
    answerText=previewWakePrompt?`${name}: ${previewWakePrompt}`:`${name}: 질문 전사 중…`;
    els.chatOutput.textContent=answerText;
    els.hintStatus.textContent='음성 입력 완료 · 질문 전사 중';
    setHUDNotice('질문 전사 중');renderLiveHUD();
    if(bytes){
      activeUtterance=null;
      enqueueClip(bytes,true,recordingStarted+recordedBytes/32,submittedVoiceSegment);
    }
    return true;
  }

  function requestTappedAIChat(){
    if(tapChatPromise)return tapChatPromise;
    startupSTT.cancel();
    const generation=++tapChatGeneration;
    const work=(async()=>{
      // A tap requests a question; it must never toggle off a running/opening mic.
      const preparingGeneration=captureGeneration;
      if(captureTask){await captureTask;if(captureGeneration!==preparingGeneration)return;}
      if(generation!==tapChatGeneration || headPaused || normalizeGlassesMode(config.glassesMode)!=='ai')return;
      if(!isRecording){
        if(micCloseUncertain || pendingMicCloses.size || micStopPromise){setVoiceHint('마이크 종료 상태를 확인한 뒤 MIC 버튼으로 다시 시작하세요');return;}
        await toggleVoiceRecording();
        return;
      }
      if(generation!==tapChatGeneration || !isRecording || normalizeGlassesMode(config.glassesMode)!=='ai')return;
      // Archive pre-tap speech, but do not let it consume the armed question.
      const prior=segmenter?.flush();
      if(prior)enqueueClip(prior,true,recordingStarted+recordedBytes/32,activeUtterance?.id || newID());
      activeUtterance=null;abortPendingPreview();previewIntent.reset();previewWakeId='';previewWakePrompt='';
      if(answerText)dismissAIWindow();
      else {chatEpoch++;aiAbortController?.abort();pendingAI.length=0;}
      hintGate.reset();hintLifetime.clear();clearHintStack();voiceWakeJobs.clear();
      tapQuestionAfterSequence=nextCaptureSequence;pendingTrigger=true;
      const name=triggerLabels()[0] || 'AI';
      answerAutoCloseEligible=false;answerVoicePrompt='';setWakeListening(name,'');
      els.hintStatus.textContent='AI 질문 대기 · 호출어 없이 말씀하세요';
      setHUDNotice('질문 대기');renderLiveHUD();
    })();
    tapChatPromise=work;
    return work.finally(()=>{if(tapChatPromise===work)tapChatPromise=null;});
  }

  function setTranscriptHidden(hidden){
    settingsEdited=true;config.hideTranscript=!!hidden;els.hideTranscript.checked=config.hideTranscript;
    renderLiveHUD();persistSettings().catch(console.warn);
  }
  function setTriggerTranscriptOnly(){
    settingsEdited=true;config.triggerTranscriptOnly=els.triggerTranscriptOnly.checked===true;
    renderLiveHUD();persistSettings().catch(console.warn);
  }
  function dismissAIWindow(cardID){
    if(pendingSendReview){return cancelSendReview();}
    const mode=normalizeGlassesMode(config.glassesMode);
    if(mode==='chat'){
      if(!answerImages.length)return false;
      clearAnswerImages();aiScrollOffset=0;renderLiveHUD();return true;
    }
    if(mode!=='ai' || !answerText)return false;
    hintHistory.exit();
    const stacked=hintStackActive();
    cancelCurrentVoiceQuestion();
    chatEpoch++;pendingTrigger=false;tapQuestionAfterSequence=null;voiceWakeJobs.clear();
    for(const job of pendingAI)if(job.hint)hintGate.complete(job);
    pendingAI.length=0;hintGate.pending=null;clearTimeout(hintGate.timer);hintGate.timer=null;hintGate.inflight?.controller.abort();
    aiAbortedByModeSwitch=true;if(activeAIJob?.hint)activeAIJob.cancelReason='user_dismissed';aiAbortController?.abort();hintLifetime.clear();
    clearTimeout(answerTimer);stopAIAutoScroll();
    if(stacked){hintStack.remove(typeof cardID==='string'?cardID:undefined);return true;}
    clearAnswerImages();
    clearHintStack();answerText=answerTitle=answerVoicePrompt='';answerAutoCloseEligible=false;aiScrollOffset=0;answerHoldUntil=0;
    renderLiveHUD();return true;
  }
  // The card scrolls. Fitting a whole sentence into the first viewport used
  // to return an empty string for long sentences and silently drop the card.
  function fitHintContent(text){return limitHUDResponse(text.replace(/\s*[\r\n\u2028\u2029]\s*/gu,' '));}
  function syncCaptureSettings(){
    els.aiForeignTranslation.checked=config.aiForeignTranslation;
    if(els.chatInputMode)els.chatInputMode.value=normalizeChatInputMode(config.chatInputMode);
    if(els.chatScrollUnit)els.chatScrollUnit.value=normalizeChatScrollUnit(config.chatScrollUnit);
    if(els.confirmBeforeSend)els.confirmBeforeSend.checked=config.confirmBeforeSend===true;
    if(els.optKeepToolPreamble)els.optKeepToolPreamble.checked=config.keepToolPreamble===true;
    syncModeUI();syncGlassesInputUI();
    els.audioInputSource.value=config.audioInputSource;
    els.sttEngine.value=config.sttEngine;
    if(els.sttTranscriptMode)els.sttTranscriptMode.value=config.sttTranscriptMode==='verbatim'?'verbatim':'clean';
    syncCohereTranscriptModeUI(config.sttEngine);
    els.translationEngine.value=config.translationEngine;
    els.chromeTranslation.checked=config.translationEngine!=='llm';
    els.translateExcludeSelf.checked=config.translateExcludeSelf!==false;
  }
  async function applyLiveSettings(patch){
    if(!Object.entries(patch).some(([key,value])=>JSON.stringify(value)!==JSON.stringify(pendingSettings[key] ?? config[key])))return inputSwitchPromise;
    // These controls affect only future PCM frames or translation requests.
    // Reopening STT here flushes a segment and competes with its finalization.
    if(!inputSwitchPromise && Object.keys(patch).every(key=>['glassesInput','translationEngine','chatInputMode','chatScrollUnit','confirmBeforeSend','keepToolPreamble','sttTranscriptMode'].includes(key))){
      Object.assign(config,patch);settingsEdited=true;config.chromeTranslation=config.translationEngine!=='llm';
      if(Object.prototype.hasOwnProperty.call(patch,'chatScrollUnit')){
        config.chatScrollUnit=normalizeChatScrollUnit(config.chatScrollUnit);
      }
      if(Object.prototype.hasOwnProperty.call(patch,'keepToolPreamble')){
        config.keepToolPreamble=config.keepToolPreamble===true;
      }
      if(Object.prototype.hasOwnProperty.call(patch,'confirmBeforeSend')){
        config.confirmBeforeSend=config.confirmBeforeSend===true;
        if(!config.confirmBeforeSend && pendingSendReview)cancelSendReview('전송 전 확인 해제됨');
      }
      if(patch.chatInputMode){
        config.chatInputMode=normalizeChatInputMode(config.chatInputMode);
        chatLongPressListening=false;
        chatHoldListening=false;
        if(isChatManualInputMode()){
          if(isRecording)stopVoiceRecording(false).catch(console.warn);
        }else{
          ensureAlwaysOnMic();
        }
      }
      if(patch.glassesInput){
        activeGlassesInput=normalizeGlassesInput(config.glassesInput);
        activeInputProcessor.configure(activeGlassesInput);
        if(segmenter)segmenter.threshold=inputSegmentOptions(activeSttEngine,config.glassesMode,activeAudioInputSource,activeGlassesInput).threshold;
      }
      if(patch.translationEngine){
        aiCaptionTranslations.reset();
        liveTranslationDraft=false;liveTranslations.reset();translationSentence.reset();stableTranslation.reset();llmStableTranslation.reset();llmTranslationCache.clear();
        translationReplyVersion++;translationFailure='';
        pendingAI.splice(0,pendingAI.length,...pendingAI.filter(job=>!job.translationToken));
        if(activeAIJob?.translationToken)aiAbortController?.abort();
        // Preparation has its own latest-settings queue and must not stop audio.
        prepareSelectedTranslation().catch(()=>{});
      }
      syncCaptureSettings();await persistSettings();renderLiveHUD();return;
    }
    pendingSettings={...pendingSettings,...patch};settingsEdited=true;
    if(inputSwitchPromise){
      // Cancel a superseded engine warmup; the transaction will open only the latest choice.
      if(capturePreparing)stopVoiceRecording(false).catch(console.warn);
      return inputSwitchPromise;
    }
    resumeAfterSettings=isRecording || capturePreparing;
    const work=(async()=>{
      // Let inputSwitchPromise be assigned before any asynchronous work can finish.
      await Promise.resolve();
      try{
        do{
          const starting=captureTask;
          if(isRecording || capturePreparing || micMayBeOpen || pendingMicOpen || micCloseUncertain || pendingMicCloses.size)await stopVoiceRecording(true);
          if(starting)await starting.catch(()=>{});
          if(micMayBeOpen || pendingMicOpen || micCloseUncertain || pendingMicCloses.size)throw Error('기존 마이크 종료를 확인한 뒤 다시 변경해 주세요.');
          const next=pendingSettings;pendingSettings={};
          const wasChatManual=isChatManualInputMode();
          const preserveDisplay=config.glassesMode==='translate' && (!next.glassesMode || next.glassesMode==='translate');
          Object.assign(config,next);config.chromeTranslation=config.translationEngine!=='llm';
          config.chatInputMode=normalizeChatInputMode(config.chatInputMode);
          chatLongPressListening=false;
          chatHoldListening=false;
          recognitionEpoch++;
          resetQueuesForModeSwitch(config.glassesMode,true,preserveDisplay);
          syncCaptureSettings();await persistSettings();
          // Translation preparation may fall back to LLM; STT readiness is checked before opening.
          await prepareSelectedTranslation().catch(()=>{});
          if(Object.keys(pendingSettings).length)continue;
          if(isChatManualInputMode())autoPrepareEngines();
          else if(resumeAfterSettings || (wasChatManual && shouldKeepMicOn()))await toggleVoiceRecording({fromSourceSwitch:true});
          else autoPrepareEngines();
        }while(Object.keys(pendingSettings).length);
      }catch(error){pendingSettings={};syncCaptureSettings();els.hintStatus.textContent=`설정 변경 실패 · ${error.message}`;setVoiceHint(`설정 변경 실패 · ${error.message}`);}
    })();
    inputSwitchPromise=work;
    try{await work;}finally{if(inputSwitchPromise===work){inputSwitchPromise=null;resumeAfterSettings=false;syncGlassesInputUI();}}
  }
  function switchAudioInputSource(){
    if(inputSwitchPromise)return inputSwitchPromise;
    return applyLiveSettings({audioInputSource:config.audioInputSource==='phone'?'glasses':'phone'});
  }


  async function startVoiceRecording(generation, signal) {
    receivedCaptureAudio=false;
    translationSentence.reset();
    abortPendingPreview();
    hintGate.reset();
    config.aiHintMode=true;
    config.hintContextTokens=normalizeHintBudget(els.hintContextTokens.value);
    config.hintSensitivity=els.hintSensitivity.value || 'balanced';
    config.hintWebSearch=els.hintWebSearch?.checked!==false;
    config.aiHeaderLayout=normalizeAIHeaderLayout(els.aiHeaderLayout.value);if(els.aiIconPosition)config.aiIconPosition=normalizeAIIconPosition(els.aiIconPosition.value);
    config.hideTranscript=els.hideTranscript.checked===true;
    config.triggerTranscriptOnly=els.triggerTranscriptOnly.checked===true;
    config.hintCardCount=hintCardCount(els.hintCardCount.value);config.hintAutoClose=els.hintAutoClose.checked===true;config.hintSecondsPerLine=secondsPerHintLine(els.hintSecondsPerLine.value);
    if (els.glassesMode?.value) config.glassesMode = normalizeGlassesMode(els.glassesMode.value);
    if (els.chatInputMode?.value) config.chatInputMode = normalizeChatInputMode(els.chatInputMode.value);
    if (els.chatScrollUnit?.value) config.chatScrollUnit = normalizeChatScrollUnit(els.chatScrollUnit.value);
    if (els.confirmBeforeSend) config.confirmBeforeSend = els.confirmBeforeSend.checked === true;
    if (els.translateSourceLang?.value) config.translateSourceLang = els.translateSourceLang.value;
    if (els.translateTargetLang?.value) config.translateTargetLang = els.translateTargetLang.value;
    config.voiceMode = 'continuous';
    config.triggerWord = els.triggerWord.value.trim();
    if (els.useKws) config.useKws = els.useKws.checked !== false;
    if (els.kwsModel) config.kwsModel = ['ko', 'zh-en'].includes(els.kwsModel.value) ? els.kwsModel.value : 'en';
    if (els.kwsSilenceGate) config.kwsSilenceGate = els.kwsSilenceGate.checked !== false;
    if (els.audioCodec) config.audioCodec = els.audioCodec.value === 'adpcm' ? 'adpcm' : 'pcm';
    config.speechFilter = els.speechFilter.value === 'standard' ? 'standard' : 'strict';
    config.audioInputSource=els.audioInputSource.value==='phone'?'phone':'glasses';
    config.glassesInput=readGlassesInputControls();
    config.sttEngine=normalizeSTTEngine(els.sttEngine.value);config.sttFallback=els.sttFallback.checked!==false;
    if(els.sttTranscriptMode)config.sttTranscriptMode=els.sttTranscriptMode.value==='verbatim'?'verbatim':'clean';
    syncCohereTranscriptModeUI(config.sttEngine);
    config.speakerScope = els.speakerScope.value === 'self' ? 'self' : 'conversation';
    config.translateExcludeSelf=els.translateExcludeSelf?.checked!==false;
    config.chromeTranslation=els.chromeTranslation?.checked!==false;
    const mode = normalizeGlassesMode(config.glassesMode);
    const continuousCapture = isContinuousCaptureMode(mode);
    const labels = triggerLabels();
    if (mode === 'ai' && (labels.length>8 || labels.some(label=>Array.from(label.replace(/\s/gu,'')).length>40))) throw new Error('AI 호출어는 최대 8개, 각각 40자 이하로 입력하세요.');
    activeSttEngine=config.sttEngine;els.sttEngine.disabled=false;
    activeAudioInputSource=config.audioInputSource==='phone'?AudioInputSource.Phone:AudioInputSource.Glasses;
    activeGlassesInput=normalizeGlassesInput(config.glassesInput);activeInputProcessor=new GlassesInputProcessor(activeGlassesInput);lastInputMeterAt=0;
    els.glassesInputMeter.value=-72;els.glassesInputLevel.textContent='오디오 수신 대기';
    const captureAudioSource=activeAudioInputSource;els.audioInputSource.disabled=false;syncGlassesInputUI();
    if(activeSttEngine!=='whisper'){
      try{await prepareSelectedStt(signal,true);}
      catch(error){if(signal.aborted)throw error;if(!config.sttFallback)throw error;const failedEngine=activeSttEngine;activeSttEngine='whisper';els.sttEngineStatus.textContent=`${sttEngineLabel(failedEngine)} 준비 실패 · Whisper 사용 (${error.message})`;}
    }
    if(activeSttEngine==='whisper'){
    setHUDNotice('음성 엔진 준비 중');
    await prepareSelectedStt(signal,true,'whisper');
    }else els.sttEngineStatus.textContent=activeSttEngine==='chrome-online'?'Chrome 온라인 STT · 음성은 Google로 전송됩니다':`${sttEngineLabel(activeSttEngine)} 로컬 STT · 서버에서 음성 처리 중`;
    if(generation!==captureGeneration || signal.aborted)return;
    captureFailure = '';
    for(const clip of pendingClips)clip.attempts=0;
    sessionId = newID(); pendingTrigger = false;if(!aiHoldListening)tapQuestionAfterSequence=null;submittedVoiceSegment='';
    activeUtterance = null; pendingPreview = null; draftUtteranceId = '';
    captionStable = captionDraft = ''; captionFinal = '';
    aiTranslatedCaption=null;
    transcriptNotice(continuousCapture ? '실시간 전사 중' : '녹음 중');
    audioBuffer = []; recordedBytes = 0; recordingStarted = Date.now();
    segmenter = new SpeechSegmenter(inputSegmentOptions(activeSttEngine,mode,activeAudioInputSource,activeGlassesInput));
    isRecording = true;
    els.voiceMode.disabled = true; els.triggerWord.disabled = true;els.sttEngine.disabled=false;
    els.voiceBtn?.classList.add('active');
    updateHUD(continuousCapture
      ? '말씀하세요. 말하는 동안 자막이 갱신됩니다.' : '말씀하세요. 다시 탭하면 전송합니다.');
    micMayBeOpen=true;
    setHUDNotice('마이크 여는 중 · MIC로 취소');
    const opening = Promise.resolve().then(()=>bridge.audioControl(true,captureAudioSource));
    pendingMicOpen=opening;
    // A delayed successful open must never undo a newer stop request.
    opening.then(async opened=>{
      if(pendingMicOpen===opening)pendingMicOpen=null;
      if(!opened)micMayBeOpen=false;
      if(generation!==captureGeneration && opened){
        try {
          if(micStopPromise)await micStopPromise;
          await confirmMicrophoneOff();
        } catch(err) {
          micCloseUncertain=true;setHUDNotice('마이크 종료 확인 실패');setVoiceHint('MIC 버튼으로 종료를 재시도하거나 앱을 완전히 닫아주세요.');
        }
      }
    },()=>{if(pendingMicOpen===opening)pendingMicOpen=null;});
    const opened = await microphoneCall(opening);
    if(generation!==captureGeneration || signal.aborted)return;
    if (!opened) { els.voiceMode.disabled = false; els.triggerWord.disabled = false; throw new Error(`${captureAudioSource===AudioInputSource.Phone?'휴대폰':'안경'} 마이크를 켤 수 없습니다. Even 앱의 마이크 권한을 확인하세요.`); }
    capturePreparing=false;micCloseUncertain=false;
    els.voiceBtn?.setAttribute?.('aria-pressed','true');
    els.voiceBtn?.setAttribute?.('aria-label','녹음 정지');
    transcriptNotice(continuousCapture?'실시간 전사 중':'녹음 중');
    renderLiveHUD();
    captureTimer = setTimeout(() => {
      if (isRecording && !receivedCaptureAudio) {
        captureFailure=captureAudioSource===AudioInputSource.Phone?'휴대폰 마이크 입력이 없습니다.\n휴대폰 설정에서 Even 앱의 마이크 권한을 확인한 뒤 다시 시작해 주세요.':'마이크는 열렸지만 오디오가 오지 않습니다.\nG2 연결과 마이크 권한을 확인하고 앱을 다시 여세요.';
        stopVoiceRecording().then(()=>setVoiceHint(captureFailure)).catch(console.warn);
        updateHUD(captureFailure);
      }
    }, 6000);
    if (!continuousCapture) manualTimer = setTimeout(() => { chatHoldListening = false; stopVoiceRecording().catch(console.warn); }, 60000);
    setVoiceHint(`${captureAudioSource===AudioInputSource.Phone?'휴대폰':'안경'} 마이크 켜짐 · ${receivedCaptureAudio?'오디오 수신 중':'오디오 수신 대기'}`);
    syncKWSConnection(mode);
    if (pendingClips.length) drainClips();
  }

  function readGlassesInputControls(){return normalizeGlassesInput({sensitivity:els.glassesSensitivity.value,gain:els.glassesGain.value});}
  function syncGlassesInputUI(){
    const settings=normalizeGlassesInput(config.glassesInput);
    els.glassesInputSettings.hidden=config.audioInputSource!=='glasses';
    els.glassesSensitivity.value=settings.sensitivity;els.glassesGain.value=String(settings.gain);
    els.glassesSensitivity.disabled=config.audioInputSource!=='glasses';els.glassesGain.disabled=config.audioInputSource!=='glasses';
  }
  function updateGlassesInputMeter(signal,excluded){
    if(activeAudioInputSource!==AudioInputSource.Glasses || Date.now()-lastInputMeterAt<150)return;
    lastInputMeterAt=Date.now();
    const db=value=>Number.isFinite(levelDb(value))?`${Math.round(levelDb(value))} dBFS`:'무음';
    els.glassesInputMeter.value=Math.max(-72,Math.min(0,levelDb(signal.outputLevel)));
    const detected=signal.rawLevel>=signal.threshold;
    els.glassesInputLevel.textContent=`수신 ${db(signal.rawLevel)} → 적용 후 ${db(signal.outputLevel)} · ${excluded?'화자 필터로 제외':detected?'입력 감지':'감지 기준 미만'}${activeGlassesInput.sensitivity==='auto'?` · 자동 기준 ${db(signal.threshold)}`:''}${activeGlassesInput.gain==='auto'?` · 자동 증폭 ${signal.effectiveGain.toFixed(1)}배`:''}${signal.limited?' · 큰 소리 증폭 제한':''}`;
  }

  function chatCaptureMuted() {
    return normalizeGlassesMode(config.glassesMode) === 'chat' && (processingAI || isThinking || pendingAI.length > 0);
  }

  function resetChatPendingSpeech() {
    activeUtterance = null;
    audioBuffer = [];
    abortPendingPreview();
    captionStable = '';
    captionDraft = '';
    segmenter?.reset?.();
  }

  function receivePCM(bytes, speakerRole = 'unknown') {
    if (chatCaptureMuted()) {
      recordedBytes += bytes.length;
      if (activeUtterance || audioBuffer.length || segmenter?.parts?.length || segmenter?.preRoll?.length) {
        resetChatPendingSpeech();
      }
      return;
    }
    // Preserve the audio clock and silence boundaries when excluding a speaker.
    const signal=activeInputProcessor.process(bytes,activeAudioInputSource);
    bytes=filterSpeakerPCM(signal.bytes,speakerRole,config);
    const excluded=bytes!==signal.bytes;
    // Gain changes STT input volume, not which background frames count as speech.
    const level=excluded?0:signal.rawLevel;
    segmenter.threshold=signal.threshold;
    updateGlassesInputMeter(signal,excluded);
    recordedBytes += bytes.length;
    if(!receivedCaptureAudio && bytes.length){receivedCaptureAudio=true;renderLiveHUD();}
    if(level>=segmenter.threshold)lastVoiceFrameAt=recordingStarted+recordedBytes/32;
    const continuousCapture = isContinuousCaptureMode();
    setVoiceHint(`${continuousCapture ? '연속 감지 중' : '녹음 중'} · ${(recordedBytes/32000).toFixed(1)}초 · 음량 ${Math.round(level*1000)} · 대기 ${pendingClips.length}`);
    if (normalizeGlassesMode(config.glassesMode) === 'ai' && aiHoldListening) {
      aiHoldBuffer.push(bytes);
      aiHoldBytes += bytes.length;
      const previewStep = previewStepBytes(activeSttEngine);
      if (!activeUtterance) activeUtterance = { id: newID(), revision: 0, lastPreviewBytes: 0, agreement: new LocalAgreement() };
      if (aiHoldBytes - activeUtterance.lastPreviewBytes >= previewStep) {
        activeUtterance.lastPreviewBytes = aiHoldBytes;
        const endedAt = recordingStarted + recordedBytes / 32;
        pendingPreview = {
          bytes: mergePCM(aiHoldBuffer),
          sessionId,
          segmentId: activeUtterance.id,
          engine: activeSttEngine,
          revision: ++activeUtterance.revision,
          startedAt: new Date(endedAt - aiHoldBytes / 32).toISOString(),
          endedAt: new Date(endedAt).toISOString(),
          mode: 'ai',
          sourceLang: config.translateSourceLang || 'auto',
          targetLang: config.translateTargetLang || 'ko',
          speechFilter: config.speechFilter,
        };
        drainPreview();
      }
      return;
    }
    if (!continuousCapture) {
      audioBuffer.push(bytes);
      const previewStep = previewStepBytes(activeSttEngine);
      if(!activeUtterance)activeUtterance={id:newID(),revision:0,lastPreviewBytes:0,agreement:new LocalAgreement()};
      if(recordedBytes-activeUtterance.lastPreviewBytes>=previewStep){
        activeUtterance.lastPreviewBytes=recordedBytes;
        pendingPreview={bytes:mergePCM(audioBuffer),sessionId,segmentId:activeUtterance.id,engine:activeSttEngine,revision:++activeUtterance.revision,startedAt:new Date(recordingStarted).toISOString(),endedAt:new Date(recordingStarted+recordedBytes/32).toISOString(),mode:normalizeGlassesMode(config.glassesMode),sourceLang:config.translateSourceLang || 'auto',targetLang:config.translateTargetLang || 'ko',speechFilter:config.speechFilter};
        drainPreview();
      }
      return;
    }
    if(normalizeGlassesMode(config.glassesMode)==='ai'){
      if(kwsClient.ready && !pendingTrigger && !headPaused)kwsClient.sendPCM(bytes,{speech:level>=segmenter.threshold});
      segmenter.silenceMs=(pendingTrigger || (previewWakeId && previewWakePrompt))?Math.min(segmenter.baseSilenceMs,500):previewWakeId?Math.min(segmenter.baseSilenceMs,650):segmenter.baseSilenceMs;
    }
    const clip = segmenter.push(bytes,level);
    if (clip) {
      const id = activeUtterance?.id || newID();
      activeUtterance = null; abortPendingPreview();
      enqueueClip(clip, true, recordingStarted + recordedBytes/32, id);
      return;
    }
    if (!segmenter.parts.length) { activeUtterance = null; pendingPreview = null; return; }
    if (!activeUtterance) activeUtterance = {id:newID(),revision:0,lastPreviewBytes:0,agreement:new LocalAgreement()};
    if (recordedBytes-activeUtterance.lastPreviewBytes < previewStepBytes(activeSttEngine)) return;
    const snapshot = segmenter.snapshot();
    if (!snapshot) return;
    activeUtterance.lastPreviewBytes = recordedBytes;
    const endedAt = recordingStarted + recordedBytes/32;
    pendingPreview = {bytes:snapshot,sessionId,segmentId:activeUtterance.id,engine:activeSttEngine,
      revision:++activeUtterance.revision,startedAt:new Date(endedAt-snapshot.length/32).toISOString(),
      endedAt:new Date(endedAt).toISOString(),speechFilter:config.speechFilter,
      mode:normalizeGlassesMode(config.glassesMode),
      sourceLang:config.translateSourceLang || 'auto',
      targetLang:config.translateTargetLang || 'ko'};
    drainPreview();
  }

  function fallbackTranslateSourceLang(clip) {
    const target = String(clip?.targetLang || config.translateTargetLang || 'ko').toLowerCase();
    return target === 'ko' ? 'en' : 'ko';
  }

  function resolveTranslateSourceLang(clip) {
    const explicit = String(clip?.sourceLang || config.translateSourceLang || 'auto').trim().toLowerCase();
    if (/^[a-z]{2}$/.test(explicit)) return explicit;
    return fallbackTranslateSourceLang(clip);
  }

  function resolveSTTLanguage(clip) {
    const engine=clip.engine || activeSttEngine;
    const source=String(clip.sourceLang || config.translateSourceLang || 'auto').trim().toLowerCase();
    const target=clip.targetLang || config.translateTargetLang || 'ko';
    // Native recognizers require a locale; local models support automatic detection.
    if(localSTTEngine(engine)) {
      if(clip.mode==='ai' && (clip.aiForeignTranslation ?? config.aiForeignTranslation))return 'auto';
      if(clip.mode==='translate' && target==='ko')return 'auto';
      return /^[a-z]{2}$/.test(source)?source:'auto';
    }
    if(clip.mode==='ai')return target;
    return resolveTranslateSourceLang({...clip,sourceLang:source,targetLang:target});
  }

  function sttPayload(clip, overrideLang = '') {
    const lang=overrideLang || resolveSTTLanguage(clip);
    const useAdpcm=config.audioCodec==='adpcm';
    const rawBytes=clip.bytes || new Uint8Array(0);
    const wireBytes=(useAdpcm && rawBytes.length>0)?encodeIMAADPCM(rawBytes):rawBytes;
    const format=useAdpcm?'adpcm':'pcm';
    const engine=clip.engine || activeSttEngine;
    return {engine,fallback:config.sttFallback!==false,audio:uint8ArrayToBase64(wireBytes),format,sampleRate:16000,language:lang,
      ...(isCohereSTTEngine(engine)?{transcriptMode:config.sttTranscriptMode==='verbatim'?'verbatim':'clean'}:{}),
      realtime:clip.mode==='ai',sessionId:clip.sessionId,segmentId:clip.segmentId,revision:clip.revision || 0,
      startedAt:clip.startedAt,endedAt:clip.endedAt,triggerWord:clip.triggerWord || '',speechFilter:clip.speechFilter};
  }

  async function drainPreview() {
    if (previewBusy || previewRetryTimer || !pendingPreview || !isRecording) return;
    // Each engine has one recognizer. Wait for final inference, but allow a
    // newer preview after stt.recognized while the old result is being archived.
    if((activeFinalClip && !activeFinalClip.inferenceDone && activeFinalClip.engine===pendingPreview.engine) || pendingClips.some(clip=>!clip.inferenceDone && clip.engine===pendingPreview.engine))return;
    if(localSTTEngine(pendingPreview.engine) && activeUtterance?.id===pendingPreview.segmentId){
      const delay=(activeUtterance.previewReadyAt || 0)-Date.now();
      if(delay>0){
        previewRetryTimer=setTimeout(()=>{previewRetryTimer=null;drainPreview();},delay);
        return;
      }
    }
    const snapshot = pendingPreview; pendingPreview = null; previewBusy = true;
    const controller = new AbortController();
    previewAbortController = controller;
    const timeout = setTimeout(() => controller.abort(),15000);
    try {
      const upload=audioUpload.prepare(snapshot);let uploadedBytes=upload.bytes.length;
      let payload = {...sttPayload({...snapshot,bytes:upload.bytes}),audioDelta:upload.audioDelta,audioOffset:upload.audioOffset};
      const sttSentAt=Date.now();
      let res = await gatewayFetch(`${config.serverUrl}/api/stt/preview`, {
        method:'POST',headers:getAuthHeaders({'Content-Type':'application/json'}),
        body:JSON.stringify(payload),signal:controller.signal,
      });
      if(res.status===409){
        audioUpload.resync(snapshot);payload=sttPayload(snapshot);uploadedBytes+=snapshot.bytes.length;
        res=await gatewayFetch(`${config.serverUrl}/api/stt/preview`,{method:'POST',headers:getAuthHeaders({'Content-Type':'application/json'}),body:JSON.stringify(payload),signal:controller.signal});
      }
      if (res.status===429) {
        // The native engine may still be finalizing audio. Keep only the newest
        // snapshot and retry independently of transcript persistence/backlog.
        if(isRecording && sessionId===snapshot.sessionId && activeUtterance?.id===snapshot.segmentId){
          if(!pendingPreview)pendingPreview=snapshot;
          previewRetryTimer=setTimeout(()=>{previewRetryTimer=null;drainPreview();},300);
        }
        return;
      }
      if (!res.ok) throw new Error(`임시 전사 HTTP ${res.status}`);
      const data = await res.json();
      if (!isRecording || sessionId!==snapshot.sessionId || activeUtterance?.id!==snapshot.segmentId ||
          data.sessionId!==snapshot.sessionId || data.segmentId!==snapshot.segmentId || data.revision!==snapshot.revision) return;
      audioUpload.acknowledge(snapshot,data);
      if(localSTTEngine(snapshot.engine)){
        const urgent=pendingTrigger || aiHoldListening || previewWakeId;
        const engineMs=data.timings?.engine_ms ?? Date.now()-sttSentAt;
        activeUtterance.previewReadyAt=Date.now()+Math.min(urgent?250:1200,Math.max(0,engineMs/2));
      }
      translationMetrics.record(snapshot.segmentId,{stt_http_ms:Date.now()-sttSentAt,stt_server_ms:data.timings?.server_ms ?? data.timings?.stt_ms,stt_lock_ms:data.timings?.lock_ms,stt_engine_ms:data.timings?.engine_ms,upload_bytes:uploadedBytes,audio_bytes:snapshot.bytes.length});
      if(data.rejected){reconcileHintTranscript(snapshot.segmentId,'');hintGate.withdraw(snapshot.segmentId);previewIntent.reset();if(previewWakeId===snapshot.segmentId){previewWakeId='';previewWakePrompt='';}return;}
      if (!data.text?.trim()) return;
      const agreed = (data.engine==='apple' || data.engine?.startsWith('chrome-'))
        ? typeof data.stableText==='string' && typeof data.draftText==='string'
          ? {stable:data.stableText+(data.stableText && data.draftText?' ':''),draft:data.draftText}
          : {stable:'',draft:data.text}
        : activeUtterance.agreement.update(data.text);
      observeAIPreview(snapshot,data,agreed);
      if(draftUtteranceId!==snapshot.segmentId || captionStable!==agreed.stable || captionDraft!==agreed.draft)captionDraftAt=Date.now();
      draftUtteranceId = snapshot.segmentId;
      captionStable = agreed.stable; captionDraft = agreed.draft;
      if(snapshot.mode==='translate'){
        const translationText=localEngine()==='llm'?stableTranslationPreview(data.text,agreed.stable.trim()):data.text;
        if(translationText)enqueueTranslation(snapshot.segmentId,translationText,'',snapshot.sourceLang || 'auto',snapshot.targetLang,{sessionId:snapshot.sessionId,draft:true,stableText:agreed.stable.trim(),revision:snapshot.revision,detectedLanguage:data.language,sttEngine:data.engine || snapshot.engine,joinSentence:String(snapshot.engine||'').startsWith('chrome-') && isContinuousCaptureMode(),startedAt:snapshot.startedAt,endedAt:snapshot.endedAt});
      }
      transcriptStatusMessage = '';
      transcriptNotice('실시간 전사 중');
      renderLiveHUD();
    } catch (err) {
      if (isRecording && !controller.signal.aborted) setVoiceHint(`임시 자막 지연 · 최종 전사는 계속합니다 (${err.message})`);
    } finally {
      clearTimeout(timeout);
      if (previewAbortController === controller) previewAbortController = null;
      previewBusy = false;
      if (pendingClips.length) drainClips();
      if (pendingPreview) drainPreview();
    }
  }

  function enqueueClip(bytes, continuous, endedAt = Date.now(), segmentId = newID(), { holdQuestion = false } = {}) {
    abortPendingPreview();
    const mode = normalizeGlassesMode(config.glassesMode);
    const sourceLang = config.translateSourceLang || 'auto';
    const targetLang = config.translateTargetLang || 'ko';
    const triggerWord = mode==='ai' ? config.triggerWord : '';
    const queuedAt=Date.now();
    if(mode==='ai') {
      if(lastVoiceFrameAt>=endedAt-bytes.length/32 && lastVoiceFrameAt<=endedAt){
        voiceLatency.mark(segmentId,'last_voice',lastVoiceFrameAt);
        translationMetrics.record(segmentId,{stt_finalize_ms:endedAt-lastVoiceFrameAt});
      }
      voiceLatency.mark(segmentId,'clip_end',endedAt);
      // Wake words are unknown until final STT. Preserve queued PCM until
      // recognition; dropping an older clip here can silently drop a wake call.
    }
    pendingClips.push({ sequence:++nextCaptureSequence, epoch:recognitionEpoch, bytes, continuous, sessionId, segmentId, mode, sourceLang, targetLang,engine:activeSttEngine,aiForeignTranslation:config.aiForeignTranslation,queuedAt,
      startedAt:new Date(endedAt-bytes.length/32).toISOString(),endedAt:new Date(endedAt).toISOString(),
      triggerWord, speechFilter:config.speechFilter, holdQuestion:!!holdQuestion });
    if(isRecording && (pendingClips.length>=MAX_PENDING_CLIPS || pendingClips.reduce((sum,clip)=>sum+clip.bytes.length,0)>=MAX_PENDING_AUDIO_BYTES)) {
      // Preserve every queued segment; bound growth by stopping capture, not deleting audio.
      stopVoiceRecording().then(()=>{
        if(!captureFailure && !isRecording) {
          setHUDNotice('처리 지연 · 녹음 일시정지');
          setVoiceHint('대기 음성을 전사·저장하고 있습니다. 처리 후 탭하면 다시 녹음합니다.');
        }
      }).catch(console.warn);
    }
    drainClips();
  }

  async function stopVoiceRecording(flush = true) {
    if(micStopPromise)return micStopPromise;
    if(!isRecording && !capturePreparing && !pendingMicOpen && !micMayBeOpen && !micCloseUncertain && !pendingMicCloses.size)return;
    hintGate.reset();
    kwsClient.close();
    previewIntent.reset();previewWakeId='';previewWakePrompt='';
    const hadCapture=isRecording;
    const continuousCapture = isContinuousCaptureMode();
    ++captureGeneration;
    captureAbort?.abort();capturePreparing=false;
    isRecording=false;chatHoldListening=false;clearAIHoldState();resetCaptureTimers();
    const segmentId=activeUtterance?.id || newID();
    if(!flush)stopChromeSegment(segmentId);
    activeUtterance=null;abortPendingPreview();
    const clip=hadCapture ? (continuousCapture?segmenter?.flush():mergePCM(audioBuffer)) : null;
    if(pendingTrigger && (!flush || !clip || clip.length<3200) &&
      !(flush && submittedVoiceSegment && pendingClips.some(item=>item.segmentId===submittedVoiceSegment))){
      pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';
    clearAIHoldState();
    pendingSendReview=null;ignoreNextLongRelease=false;syncReviewBanner();
    }
    audioBuffer=[];
    if((!flush || !clip) && liveTranslations.hasDraft()){liveTranslationDraft=false;liveTranslations.reset();}
    setHUDNotice('마이크 정지 중');
    setVoiceHint('마이크를 끄고 있습니다. 남은 전사는 계속 처리합니다.');
    els.voiceBtn?.setAttribute?.('aria-label','마이크 정지 중');
    const stopping=(async()=>{
      try {
        if(micMayBeOpen || pendingMicOpen || micCloseUncertain)await confirmMicrophoneOff();
        else showMicStopped();
      } catch(err) {
        micCloseUncertain=true;
        setHUDNotice('마이크 종료 확인 실패');
        setVoiceHint('MIC 버튼으로 종료를 재시도하거나 앱을 완전히 닫아주세요.');
        updateHUD(`마이크 종료를 확인하지 못했습니다.\n${err.message}\nMIC 버튼으로 재시도하거나 앱을 완전히 닫아주세요.`);
      }
    })();
    micStopPromise=stopping;
    try {await stopping;} finally {if(micStopPromise===stopping)micStopPromise=null;}
    if(flush && clip?.length>=3200)enqueueClip(clip,continuousCapture,recordingStarted+recordedBytes/32,segmentId);
    if(!micCloseUncertain && !pendingMicOpen && !pendingMicCloses.size)showMicStopped();
  }

  async function drainClips() {
    if (previewBusy) abortPendingPreview();
    if (draining || sttRetryTimer) return;
    draining = true;
    try {
      while (pendingClips.length) {
        const clip = pendingClips[0];
        activeFinalClip=clip;
        let data;
        try {
          data = await processAudioTranscription(clip);
          if(clip.mode==='ai')voiceLatency.mark(clip.segmentId,'stt_final');
        } catch (err) {
          // A mode switch can clear the old request while new audio is queued.
          // Never shift a new segment in response to an old cancellation/failure.
          if(!pendingClips.includes(clip))continue;
          if(err.busy){
            clip.busyAttempts=(clip.busyAttempts || 0)+1;
            if(clip.busyAttempts<=8){
              if(clip.epoch===recognitionEpoch){setVoiceHint('음성 엔진 처리 대기 · 자동 재시도 중');setHUDNotice('전사 처리 대기');}
              await new Promise(resolve=>setTimeout(resolve,Math.min(1000,250*clip.busyAttempts)));continue;
            }
          }
          const submittedQuestion=submittedVoiceSegment===clip.segmentId || !!clip.holdQuestion;
          if(clip.mode==='ai' && !(submittedQuestion && err.retryable!==false)) {
            if(submittedVoiceSegment===clip.segmentId)submittedVoiceSegment='';
            if(clip.holdQuestion && !pendingSendReview && !processingAI){
              stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerTitle='';answerText='';answerVoicePrompt='';
              if(els.chatOutput)els.chatOutput.textContent='';
            }
            hintGate.withdraw(clip.segmentId);if(previewWakeId===clip.segmentId)previewWakeId='';
            pendingClips.splice(pendingClips.indexOf(clip),1);
            if(clip.epoch===undefined || clip.epoch===recognitionEpoch){
              els.hintStatus.textContent=`음성 처리 지연 · 해당 구간 생략, 새 대화 계속 (${err.message})`;
              setHUDNotice('지난 음성 생략 · 계속 듣는 중');
              setVoiceHint('실시간 AI · 처리하지 못한 구간은 버리고 최신 대화를 듣습니다.');
            }
            // Avoid a hot loop on repeated server failures without stopping capture.
            await new Promise(resolve=>setTimeout(resolve,200));
            continue;
          }
          clip.attempts=(clip.attempts || 0)+1;
          if(err.retryable!==false && clip.attempts<=3) {
            setHUDNotice(`전사 재시도 ${clip.attempts}/3 · 음성 보관 중`);
            setVoiceHint(`일시적인 전사 지연 · ${pendingClips.length}개 보관 · 자동 재시도합니다.`);
            await new Promise(resolve=>setTimeout(resolve,300 * 2**(clip.attempts-1)));
            continue;
          }
          if(err.retryable!==false){
            // Retain the same segment/audio through a temporary outage. The
            // existing bounded backlog still pauses capture if it fills.
            showSTTFailure(clip,err);
            clip.attempts=0;clip.busyAttempts=0;
            setVoiceHint(`전사 재시도 대기 · ${pendingClips.length}개 음성 보관 · ${err.message}`);
            setHUDNotice('전사 재시도 대기 · 음성 보관 중');
            sttRetryTimer=setTimeout(()=>{sttRetryTimer=null;if(pendingClips.includes(clip))drainClips();},5000);
            return;
          }
          throw err;
        }
        if(!pendingClips.includes(clip))continue;
        pendingClips.splice(pendingClips.indexOf(clip),1);
        if(submittedVoiceSegment===clip.segmentId)submittedVoiceSegment='';
        if (draftUtteranceId === clip.segmentId) { captionStable = captionDraft = ''; draftUtteranceId = ''; }
        if(previewWakeId===clip.segmentId)previewWakeId='';
        if(data.rejected || !data.text?.trim()){
          if(clip.mode==='ai')reconcileHintTranscript(clip.segmentId,'');
          hintGate.withdraw(clip.segmentId);
          if(clip.holdQuestion && !pendingSendReview && !processingAI){
            stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerTitle='';answerText='';answerVoicePrompt='';
            if(els.chatOutput)els.chatOutput.textContent='';
          }
        }
        if (data.rejected) { setVoiceHint('불확실하거나 반복되는 인식 결과 제외 · 다시 말씀하세요'); renderLiveHUD(); continue; }
        if (!data.text?.trim()) { setVoiceHint('음성 필터 · 인식할 말소리 없음'); renderLiveHUD(); continue; }
        const text = data.text.trim();

        const time = new Date(clip.startedAt).toLocaleTimeString();
        transcriptText += `[${time}] ${text}\n`;
        els.transcriptLog.textContent = transcriptText;
        if(headPaused || clip.epoch!==undefined && clip.epoch!==recognitionEpoch)continue;
        if(clip.mode!=='translate' || !(Date.parse(clip.startedAt)<translationDirection.latest)){captionFinal=text;captionFinalAt=Date.now();transcriptStatusMessage='';}
        transcriptContext.push(text);if(transcriptContext.length>8)transcriptContext.shift();
        const clipMode = normalizeGlassesMode(clip.mode || config.glassesMode);
        const clipTargetLang = clip.targetLang || config.translateTargetLang || 'ko';
        let prompt = '';
        let directIntent={direct:false,search:false};
        let chatSession=false,wakeToken;
        if(clipMode==='ai') {
          translateForeignCaption(clip,data,text);
          reconcileHintTranscript(clip.segmentId,text);
          if(pendingSendReview){renderLiveHUD();continue;}
          const eligible=!submittedVoiceSegment && clip.sequence>dismissedQuestionThroughSequence && !dismissedVoiceSegments.has(clip.segmentId) && (tapQuestionAfterSequence===null || clip.sequence>tapQuestionAfterSequence);
          const route=eligible?routeAIUtterance(data,{waiting:pendingTrigger || !!clip.holdQuestion,name:triggerLabels()[0] || data.matchedTrigger || 'AI'}):{kind:'ambient',waiting:pendingTrigger};
          if(route.kind!=='ambient')tapQuestionAfterSequence=null;
          pendingTrigger=(clip.holdQuestion && route.kind==='ack')?false:route.waiting;
          if(route.kind==='ack'){
            if(clip.holdQuestion){
              stopWakeBlink();answerIsWakeInput=false;wakeInputListening=false;answerTitle='';answerText='';answerVoicePrompt='';
              if(els.chatOutput)els.chatOutput.textContent='';
              setHUDNotice('질문 없음');renderLiveHUD();continue;
            }
            voiceWakeJobs.clear();previewWakeId='';previewWakePrompt='';
                  const wakeName=triggerLabels()[0] || data.matchedTrigger || 'AI';
            chatEpoch++;hintGate.reset();aiAbortController?.abort();pendingAI.length=0;
            clearHintStack();hintLifetime.clear();answerAutoCloseEligible=false;answerVoicePrompt='';setWakeListening(wakeName,'');
            els.hintStatus.textContent='호출어 확인 · 다음 문장을 AI 채팅 질문으로 받습니다';
            setHUDNotice('질문 대기');renderLiveHUD();continue;
          }
          if(route.kind==='chat'){
            const wakeName=triggerLabels()[0] || data.matchedTrigger || 'AI';
            previewWakeId='';previewWakePrompt='';
            hintLifetime.clear();clearHintStack();answerAutoCloseEligible=false;
            answerVoicePrompt='';
            chatSession=true;prompt=route.prompt;wakeToken=++nextWakeJob;voiceWakeJobs.set(wakeToken,prompt);
            directIntent={...directQuestionIntent(prompt),direct:true};
            hintGate.reset();if(activeAIJob?.hint){activeAIJob.cancelReason='chat_priority';aiAbortController?.abort();}
            if(config.confirmBeforeSend){
              enterSendReview({mode:'ai',prompt,segmentId:clip.segmentId,targetLang:clipTargetLang,directIntent,chatSession:true,wakeToken,chatEpoch});
              continue;
            }
            setWakeSubmitted(wakeName,route.prompt);
            els.hintStatus.textContent='AI 채팅 · 이전 질문·답변 참조';
          }else if(isRecording && normalizeGlassesMode(config.glassesMode)==='ai' && eligible && !pendingTrigger && Date.now()-Date.parse(clip.endedAt)<=20000){
            // Ambient questions are observed conversation too. Only the wake
            // route (or typed input) authorizes a conversational AI response.
            hintGate.observe(text,{id:clip.segmentId,at:Date.parse(clip.endedAt)});
          }
        }else if(clipMode==='chat'){
          if(processingAI || isThinking || pendingAI.length>0 || pendingSendReview){continue;}
          chatSession=true;prompt=text;pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';
          directIntent={...directQuestionIntent(prompt),direct:true};
          if(config.confirmBeforeSend){
            if(isChatManualInputMode()){
              chatLongPressListening=false;
              chatHoldListening=false;
              if(isRecording)stopVoiceRecording(false).catch(console.warn);
            }
            enterSendReview({mode:'chat',prompt,segmentId:clip.segmentId,targetLang:clipTargetLang,directIntent,chatSession:true,chatEpoch});
            continue;
          }
          const chatTurnId=clip.segmentId || newID();
          resetChatPendingSpeech();
          aiChatHistory.startTurn(chatTurnId,prompt);
          els.chatQuestion.textContent=prompt;
          els.hintStatus.textContent='AI 채팅 · 대화 히스토리에 추가됨';
          if(isChatManualInputMode()){
            chatLongPressListening=false;
            chatHoldListening=false;
            if(isRecording)stopVoiceRecording(false).catch(console.warn);
          }
          renderLiveHUD();
          enqueueAI(clip.segmentId,prompt,'','chat',clipTargetLang,{directQuestion:true,forceSearch:directIntent.search,chatSession:true,chatTurnId,traceId:clip.segmentId,chatEpoch});
          continue;
        }else if(clipMode==='translate'){prompt=text;pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';}
        if (prompt) {
          const context=chatSession?'':clip.continuous?transcriptContext.slice(0,-1).slice(-2).join('\n').slice(-800):'';
          if(clipMode==='translate')enqueueTranslation(clip.segmentId,prompt,context,clip.sourceLang || 'auto',clipTargetLang,{sessionId:clip.sessionId,detectedLanguage:data.language,sttEngine:data.engine || clip.engine,joinSentence:String(clip.engine||'').startsWith('chrome-') && clip.continuous,startedAt:clip.startedAt,endedAt:clip.endedAt});
          else enqueueAI(clip.segmentId,prompt,context,clipMode,clipTargetLang,directIntent.direct?{directQuestion:true,forceSearch:directIntent.search,chatSession,wakeToken,traceId:clip.segmentId,chatEpoch:chatSession?chatEpoch:undefined}:{});
        } else {
          if (pendingTrigger) setHUDNotice('AI 호출됨 · 질문을 말씀하세요');
          else transcriptNotice('전사 저장됨');
          renderLiveHUD();
        }
      }
    } catch (err) {
      showSTTFailure(activeFinalClip,err);
      await stopVoiceRecording(false).catch(console.warn);
      captureFailure = `전사/저장 실패: ${err.message}\n처리하지 못한 음성 ${pendingClips.length}개를 앱 안에 보관 중입니다. 다시 탭하면 재시도합니다. 앱을 닫으면 미저장 음성은 사라집니다.`;
      setHUDNotice('전사 오류 · 미저장 음성 대기'); renderLiveHUD();
      setVoiceHint(`오류로 녹음 중지 · ${err.message} · 상세 오류를 확인한 뒤 다시 시작하세요`);
    } finally {
      activeFinalClip=null;
      draining = false;
      if(!isRecording && !pendingClips.length){pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';}
      renderLiveHUD();
      if (!isRecording && !pendingClips.length && !micStopPromise && !pendingMicOpen && !micCloseUncertain && !pendingMicCloses.size) setVoiceHint('마이크 꺼짐 · 전사 저장 완료');
      if (pendingPreview) drainPreview();
    }
  }

  function showSTTFailure(clip,error){
    const detail={at:new Date().toISOString(),engine:clip?.engine || activeSttEngine,segmentId:clip?.segmentId || '',status:error.status || null,message:String(error.message || error).slice(0,600)};
    if(els.sttLastError){els.sttLastError.hidden=false;els.sttLastError.textContent=`최근 전사 오류 · ${detail.engine}${detail.status?` · HTTP ${detail.status}`:''}\n${detail.at}\n${detail.message}`;}
    console.warn('STT request failed',detail);
  }

  async function processAudioTranscription(clip) {
    const controller = new AbortController();
    clipAbortController = controller;
    let timedOut=false;
    // Worker inference allows 90s plus cold-start time; a 20s client limit caused
    // abandoned requests and repeated inference under load.
    const timeout = setTimeout(() => {timedOut=true;controller.abort();}, 120000);
    try {
      if(clip.mode==='ai')voiceLatency.mark(clip.segmentId,'stt_sent');
      const sttSentAt=Date.now();
      clip.inferenceDone=false;
      // Match the native app: one JSON response after durable save. Live
      // translation uses /preview without a long-lived archival SSE request.
      const deltaUpload=(clip.continuous && clip.segmentId)?audioUpload.prepare(clip):null;
      const useFinalDelta=Boolean(deltaUpload && deltaUpload.audioDelta && deltaUpload.audioOffset>0);
      let uploadedBytes=useFinalDelta?deltaUpload.bytes.length:clip.bytes.length;
      let payload=useFinalDelta
        ? {...sttPayload({...clip,bytes:deltaUpload.bytes}),audioDelta:true,audioOffset:deltaUpload.audioOffset,stream:false}
        : {...sttPayload(clip),stream:false};
      let res = await gatewayFetch(`${config.serverUrl}/api/stt/transcribe`, {
        method: 'POST', headers: getAuthHeaders({ 'Content-Type': 'application/json' }),
        body: JSON.stringify(payload), signal: controller.signal,
      });
      if (useFinalDelta && (res.status === 409 || res.status === 400)) {
        audioUpload.resync(clip);
        uploadedBytes += clip.bytes.length;
        payload = {...sttPayload(clip),stream:false};
        res = await gatewayFetch(`${config.serverUrl}/api/stt/transcribe`, {
          method: 'POST', headers: getAuthHeaders({ 'Content-Type': 'application/json' }),
          body: JSON.stringify(payload), signal: controller.signal,
        });
      }
      if (!res.ok) {
        const err=new Error(`HTTP ${res.status}: ${(await res.text()).slice(0,300)}`);
        err.status=res.status;
        err.busy=res.status===429;
        err.retryable=[408,425,429].includes(res.status) || res.status>=500;
        throw err;
      }
      audioUpload.resync(clip);
      const data = await readFinalTranscription(res,{signal:controller.signal,onRecognized:recognized=>{
        if(!recognized || recognized.sessionId!==clip.sessionId || recognized.segmentId!==clip.segmentId)return;
        clip.inferenceDone=true;
        translationMetrics.record(clip.segmentId,{stt_first_result_ms:Date.now()-sttSentAt});
        if(clip.epoch===recognitionEpoch && sessionId===clip.sessionId && normalizeGlassesMode(config.glassesMode)==='translate' && recognized.text?.trim() && !recognized.rejected){
          enqueueTranslation(clip.segmentId,recognized.text.trim(),transcriptContext.slice(-2).join('\n').slice(-800),clip.sourceLang || 'auto',clip.targetLang || 'ko',
            {sessionId:clip.sessionId,detectedLanguage:recognized.language,sttEngine:recognized.engine || clip.engine,joinSentence:String(clip.engine || '').startsWith('chrome-') && clip.continuous,startedAt:clip.startedAt,endedAt:clip.endedAt});
        }
        if(pendingPreview)drainPreview();
      }});
      if(data.warning)els.sttEngineStatus.textContent=data.warning;
      translationMetrics.record(clip.segmentId,{stt_queue_ms:sttSentAt-clip.queuedAt,stt_http_ms:Date.now()-sttSentAt,stt_server_ms:data.timings?.server_ms ?? data.timings?.stt_ms,stt_lock_ms:data.timings?.lock_ms,stt_engine_ms:data.timings?.engine_ms,save_ms:data.timings?.save_ms,upload_bytes:uploadedBytes,audio_bytes:clip.bytes.length});
      if (data.text?.trim() && !data.saved) {
        const err=new Error('서버에서 전사 저장을 확인하지 못했습니다. 서버를 업데이트하세요.');
        err.retryable=false;throw err;
      }
      return data;
    } catch(err) {
      if(timedOut){const timeoutError=new Error('전사 서버 응답 시간 초과 · 음성 보관 중');timeoutError.retryable=true;throw timeoutError;}
      if(err.retryable===undefined)err.retryable=err.name==='NetworkError' || err instanceof TypeError && /load failed|failed to fetch|network|connection/i.test(err.message || '');
      throw err;
    } finally {
      clearTimeout(timeout);
      if (clipAbortController === controller) clipAbortController = null;
    }
  }

  function openTranscriptModal() {
    recordReturnFocus = document.activeElement;
    previousBodyOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    els.transcriptModal.hidden = false;
    els.btnCloseTranscripts.focus();
  }
  function closeTranscriptModal() {
    els.transcriptModal.hidden = true;
    document.body.style.overflow = previousBodyOverflow;
    recordReturnFocus?.focus?.();
  }

  async function loadTranscripts() {
    const date = els.transcriptDate.value;
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
    const res = await gatewayFetch(`${config.serverUrl}/api/stt/transcripts?date=${encodeURIComponent(date)}&tz=${encodeURIComponent(tz)}`, {headers:getAuthHeaders()});
    if (!res.ok) throw new Error(`전사 조회 실패: HTTP ${res.status}`);
    const data = await res.json();
    transcriptText = data.entries.map(entry => `[${new Date(entry.startedAt).toLocaleTimeString()} – ${new Date(entry.endedAt).toLocaleTimeString()}] ${entry.text}`).join('\n');
    els.transcriptLog.textContent = transcriptText || '저장된 전사 기록이 없습니다.';
  }

  function enqueueTranslation(id,prompt,context,source,target,options={}){
    if(options.sessionId && options.sessionId!==sessionId)return;
    if(!localSTTEngine(options.sttEngine))source=resolveTranslateSourceLang({sourceLang:source,targetLang:target});
    const direction=translationDirection.route({source,target,detected:options.detectedLanguage,engine:options.sttEngine,text:prompt,startedAt:options.startedAt});
    if(!direction){els.chromeTranslationStatus.textContent='상대 언어를 먼저 인식하거나 출발 언어를 선택하세요';return;}
    if(direction.changed){
      liveTranslations.reset();translationSentence.reset();translationHistory.reset();
      stableTranslation.reset();llmStableTranslation.reset();
      translationDisplay={translation:'',positive:'',negative:''};answerText='';
      els.chatOutput.textContent='';renderLiveHUD();
    }
    const job={id,prompt,context:direction.changed?'':context,source:direction.source,target:direction.target,engine:localEngine(),...options};
    const sentence=options.joinSentence?translationSentence.update(job):job;
    if(sentence)liveTranslations.submit(sentence);
  }

  function translationStale(job){return job.replyOnly && job.replyVersion!==undefined?job.replyVersion!==translationReplyVersion:job.translationToken && job.translationToken!==translationToken;}

  function enqueueAI(id, prompt, context, mode = config.glassesMode, targetLang = config.translateTargetLang, options = {}) {
    if(options.replyOnly && subtitleOnly())return;
    if(options.replyOnly && pendingAI.some(job=>job.mode==='translate' && !job.replyOnly))return;
    if (knownAIJobs.has(id)){finishWakeJob(options.wakeToken);return;}
    knownAIJobs.add(id);
    if (knownAIJobs.size>1000) knownAIJobs.delete(knownAIJobs.values().next().value);
    const normMode = normalizeGlassesMode(mode);
    const normLang = targetLang || 'ko';
    if(options.chatSession){
      for(const dropped of pendingAI)if(dropped.hint){auditHint(dropped,'skipped',{reason:'pending_replaced'});hintGate.complete(dropped);}
      pendingAI.splice(0,pendingAI.length,...pendingAI.filter(job=>job.chatSession));
      if(pendingAI.length>=8){finishWakeJob(options.wakeToken);els.hintStatus.textContent='AI 채팅 질문 8개 대기 중 · 답변 후 다시 말씀하세요';return;}
    }else if(pendingAI.some(job=>job.chatSession)){
      if(options.hint)hintGate.complete(options);
      return;
    }
    if (pendingAI.length > 0 && !options.chatSession) {
      const last = pendingAI[pendingAI.length - 1];
      if(options.hint){for(const dropped of pendingAI)if(dropped.hint){auditHint(dropped,'skipped',{reason:'pending_replaced'});hintGate.complete(dropped);}pendingAI.length=0;}
      else if (last.mode === normMode && last.targetLang === normLang && !last.hint && !last.replyOnly && !options.replyOnly && !options.translationToken && !last.translationToken) {
        last.prompt = `${last.prompt}\n${prompt}`.trim();
        if (context) last.context = context;
        return;
      }
      pendingAI.length = 0;
    }
    if(options.traceId)voiceLatency.mark(options.traceId,'chat_queued');
    pendingAI.push({...options,chatEpoch:options.chatEpoch || (normMode==='ai'?chatEpoch:undefined),translationHistoryId:options.translationHistoryId || (normMode==='translate'?id:undefined),prompt, context, mode: normMode, targetLang: normLang});
    drainAI();
  }
  async function drainAI() {
    if (processingAI || !pendingAI.length) return;
    clearTimeout(hintDrainTimer);hintDrainTimer=null;
    const wait=pendingAI[0].hint?hintGate.displayDelay():0;
    if(wait>0){
      els.hintStatus.textContent='새 힌트 대기 · 표시 간격 조절 중';
      hintDrainTimer=setTimeout(()=>{hintDrainTimer=null;drainAI();},wait);
      return;
    }
    processingAI = true; clearTimeout(answerTimer); stopAIAutoScroll();
    aiAbortedByModeSwitch = false;
    try {
      while (pendingAI.length) {
        if(pendingAI[0].hint && hintGate.displayDelay()>0)break;
        const job = pendingAI.shift();
        if(job.replyOnly && subtitleOnly())continue;
        if(job.hint && !hintGate.relevant(job,job.hintPlan?.topic)){auditHint(job,'skipped',{reason:hintGate.rejectionReason(job)});hintGate.complete(job);continue;}
        if(job.hint && !hintGate.beginGeneration(job)){auditHint(job,'skipped',{reason:hintGate.rejectionReason(job)});hintGate.complete(job);continue;}
        activeAIJob=job;
        clearAnswerImages();
        if(job.traceId)voiceLatency.mark(job.traceId,'chat_start');
        if(translationStale(job) || job.chatEpoch && job.chatEpoch!==chatEpoch){finishWakeJob(job.wakeToken);continue;}
        if(job.mode==='translate')translationFailure='';
        aiScrollOffset = 0;
        aiPhaseStartedAt = Date.now();
        aiPhaseTitle = job.mode === 'translate' ? (job.replyOnly ? '예상답변 생성 중' : '번역 중') : '생각 중';
        aiPhaseDetail = '';
        aiReasoningPreview = '';
        if(!job.hint && !captureFailure)setHUDNotice(isRecording ? 'AI 답변 중 · 전사 계속' : '녹음 정지 · AI 답변 중');
        renderLiveHUD();
        try{await queryDKSTChat(job.prompt, job.context, job.mode, job.targetLang,job);}
        finally{finishWakeJob(job.wakeToken);activeAIJob=null;}
      }
    } finally {
      activeAIJob=null;
      processingAI = false;
      aiPhaseStartedAt = 0;
      stopThinkingAnimation();
      if (!aiAbortedByModeSwitch) {
        const win = sliceHUDWindow(aiPresentationText(), 0, aiVisibleLines(), AI_BOX_WIDTH_PX);
        aiScrollOffset = 0;
        const holdMs = Math.max(8000, AI_SCROLL_START_MS + win.maxOffset * AI_SCROLL_LINE_MS + 4000);
        answerHoldUntil = Date.now() + holdMs;
        transcriptNotice(isRecording ? (isContinuousCaptureMode() ? '실시간 전사 중' : '녹음 중') : '전사 저장됨');
        renderLiveHUD();
        const curMode = normalizeGlassesMode(config.glassesMode);
        if (win.maxOffset > 0 && curMode !== 'translate' && curMode !== 'chat') {
          startAIAutoScroll(win.maxOffset);
        }
        answerTimer = setTimeout(() => { answerHoldUntil=0; if(isRecording)renderLiveHUD(); }, holdMs);
      }
      aiAbortedByModeSwitch = false;
      if (pendingAI.length) drainAI();
    }
  }

  function finalChatText(data) {
    if(typeof data.final_assistant_content==='string')return data.final_assistant_content;
    const output=data.result?.output || data.output;
    if(!Array.isArray(output))return null;
    const messages=output.filter(item=>item.type==='message' && typeof item.content==='string');
    return messages.length ? messages.map(item=>item.content).join('') : null;
  }

  // --- LLM Chat Execution ---
  async function queryDKSTChat(prompt, conversationContext = '', mode = config.glassesMode, targetLang = config.translateTargetLang, options = {}) {
    const activeMode = normalizeGlassesMode(mode);
    const translationOnly=activeMode==='translate' && subtitleOnly();
    if(translationOnly && options.replyOnly)return;
    const modelConfig={model:config.model,roleModels:normalizeRoleModels(config.roleModels)};
    const requestChatScope=chatScope();
    const chatContext=options.chatSession?chatMemory.context(requestChatScope):'';
    let enrichmentPlan=null;let hintProof=null;
    const recordHintProof=proof=>{
      hintProof=proof;
      if(!proof)return;
      const records=Array.isArray(proof.records)?proof.records:[];
      auditHint(options,'decision_response',{reason:'source_records',topic:proof.topic || '',text:JSON.stringify({
        mode:proof.mode,
        source:proof.source,
        task:String(proof.task || enrichmentPlan?.question || '').slice(0,300),
        ...(proof.search_query?{searchQuery:proof.search_query,searchQueryFallback:proof.search_query_fallback===true}:{}),
        model:proof.model || '',
        promptRevision:proof.prompt_revision || '',
        records:records.slice(0,4).map((record,index)=>({record:index+1,title:String(record.title || '').slice(0,100),sentences:record.spans?.length || 0}))
      })});
    };
    let repliesReplaced=false;
    let receivedVisibleAnswer=false;
    let chromeText=options.chromeTranslationText || '';let chromeSource=options.translationSource || resolveTranslateSourceLang({targetLang});
    let cueDisplayed=false;let cueTopic='';let hintSkipReason='not_completed';
    aiStatusError='';
    const controller = new AbortController();
    aiAbortController = controller;
    const deadline=chatDeadline(controller,{chatSession:options.chatSession===true,hint:options.hint===true,setTimer:setTimeout,clearTimer:clearTimeout});
    if (!options.hint) {
      isThinking = true;
      stopAIAutoScroll();
      aiPhaseTitle = activeMode === 'translate' ? (translationOnly?'번역 중':'번역 및 답변 생성 중') : '생각 중';
      aiPhaseDetail = '대화 설정 확인 중';
      aiReasoningPreview = '';
      aiReasoningStartMs = 0;
      els.chatQuestion.textContent=prompt;
      if(!chromeText)els.chatOutput.textContent=answerText;
      startThinkingAnimation();
      renderLiveHUD();
    }
    try {
      if(activeMode==='translate' && config.chromeTranslation!==false && !chromeText && !options.chromeAttempted){
        aiPhaseTitle=localLabel()+' 로컬 번역 중';renderLiveHUD();
        const local=await translateLocal({text:prompt,source:chromeSource,target:targetLang || config.translateTargetLang},controller.signal);
        if(local.ok){
          chromeText=local.text;translationDisplay={...translationDisplay,translation:chromeText};answerText=chromeText;
          translationHistory.update(options.translationHistoryId,chromeText,{final:true,revision:options.translationRevisionId || options.translationHistoryId});
          els.chatOutput.textContent=translationPhoneText(translationDisplay);
          if(translationOnly){els.chromeTranslationStatus.textContent=localLabel()+' 번역 완료';renderLiveHUD();return;}
          els.chromeTranslationStatus.textContent=localLabel()+' 로컬 번역 완료 · 답변 예시 생성 중';
          aiPhaseTitle='긍정·부정 답변 생성 중';renderLiveHUD();
        }else els.chromeTranslationStatus.textContent=`LLM 번역 사용 · ${local.reason}`;
      }
      const chatPayload=request=>({
        model:resolveRoleModel(llmRequestRole({mode:activeMode,chatSession:options.chatSession,translated:!!chromeText}),modelConfig),
        stream:true,glasses_request:{version:1,...request}
      });
      if(options.hint) {
        aiPhaseTitle='정보 조회 중';aiPhaseDetail='';setHUDNotice();
        els.hintStatus.textContent='보충할 정보 찾는 중';
        let cue=options.hintPlan;
        if(!cue){
          const planRes=await gatewayFetch(`${config.serverUrl}/api/chat`,{
            method:'POST',headers:getAuthHeaders({'Content-Type':'application/json'}),signal:controller.signal,
            body:JSON.stringify(chatPayload({task:'plan',text:prompt,context:conversationContext,category:options.category,preferWeb:config.hintWebSearch!==false,keyword:options.keyword || ''}))
          });
          cue=parseCueResponse(await abortableWait(readHintPlanResponse(planRes),controller.signal),[conversationContext,prompt].join('\n'));
        }
        if(options.chatEpoch && options.chatEpoch!==chatEpoch)return;
        if(cue)els.hintStatus.textContent=`주제: ${cue.topic} · ${cue.question || '내부 지식 힌트'}`;
        if(cue?.fact)cue={...cue,fact:undefined,question:cue.question || `${cue.topic}의 확인 가능한 설명`,source:cue.source || 'internal',knownFacts:cue.knownFacts || [prompt]};
        if(cue && !isInformationHintPlan(cue)){hintSkipReason='conversation_summary_disabled';els.hintStatus.textContent='보탤 정보 없음 · 계속 듣는 중';return;}
        enrichmentPlan=cue;
        if(!enrichmentPlan || !hintGate.relevant(options,enrichmentPlan.topic)){
          hintSkipReason=enrichmentPlan?hintGate.rejectionReason(options):'no_research_plan';
          els.hintStatus.textContent='새로 보탤 도움 없음 · 계속 듣는 중';return;
        }
        aiPhaseTitle=enrichmentPlan.source==='web'?'웹에서 근거 찾는 중':enrichmentPlan.source==='memory'?'기억에서 근거 찾는 중':'내부 지식에서 정보 찾는 중';
        aiPhaseDetail=enrichmentPlan.topic || '';setHUDNotice();
        els.hintStatus.textContent=enrichmentPlan.source==='web'?'웹에서 근거 찾는 중':enrichmentPlan.source==='memory'?'기억에서 근거 찾는 중':'내부 지식에서 정보 찾는 중';
      }
      if(options.hint && enrichmentPlan?.source==='web'){els.hintStatus.textContent='선별한 내용 웹검색 중';}
      const separateLLMReplies=activeMode==='translate' && !translationOnly && !chromeText && resolveRoleModel('translation',modelConfig)!==resolveRoleModel('translationReply',modelConfig);
      const request={
        task:options.hint?'answer':(translationOnly || separateLLMReplies)?'translation_only':chromeText?'translation_replies':activeMode==='translate'?'translation':'chat',
        text:prompt,source:chromeSource,target:targetLang || config.translateTargetLang || 'ko',translated:chromeText,
        concise:config.conciseMode,chatSession:options.chatSession===true,
        context:options.chatSession?chatContext:conversationContext,
        directQuestion:options.directQuestion===true,forceSearch:options.forceSearch===true,
      };
      if(options.hint)Object.assign(request,{plan:enrichmentPlan,observed:options.observedText || prompt,
        anchor:Array.from(enrichmentPlan.evidence || options.focusText || prompt).slice(0,160).join(''),preferWeb:config.hintWebSearch!==false});
      const payload=chatPayload(request);
      if(config.keepToolPreamble && request.task==='chat')payload.keep_tool_preamble=true;
      if(!payload.model)throw Error('설정에서 기본 모델 또는 해당 역할의 LLM 모델을 선택하세요.');
      if (!options.hint) {
        aiPhaseTitle = activeMode === 'translate' ? (translationOnly?'번역 중':'번역 및 답변 생성 중') : '생각 중';
        aiPhaseDetail = '';
        if(!chromeText)els.chatOutput.textContent = answerText;
        renderLiveHUD();
      }
      const chatTurnId = activeMode === 'chat' ? (options.chatTurnId || '') : '';
      const chatHeaders = getAuthHeaders({ 'Content-Type': 'application/json' });
      if (request.task === 'chat') {
        const locationHeader = await requestOneShotLocation({ bridge, signal: controller.signal });
        if (locationHeader) chatHeaders['X-User-Location'] = locationHeader;
      }
      if(options.traceId)voiceLatency.mark(options.traceId,'chat_sent');
      if(options.hint && !hintGate.beginGeneration(options)){hintSkipReason='canceled_before_generation';els.hintStatus.textContent='힌트 요청 전 취소 · 새 발화 대기';return;}
      if(options.hint)auditHint(options,'generation',{reason:'request_sent',text:JSON.stringify({model:payload.model,task:request.task}),topic:enrichmentPlan.topic,kind:enrichmentPlan.kind || options.hintPlan?.kind || 'key',source:enrichmentPlan.source});
      let res = await gatewayFetch(`${config.serverUrl}/api/chat`, {
        method:'POST',headers:chatHeaders,body:JSON.stringify(payload), signal: controller.signal
      });
      if(options.hint && res.status===422){const detail=await res.text();if(detail.includes('hint_task_not_actionable')){hintSkipReason='unresolved_hint_task';return;}throw Error(detail);}
      if(!res.ok && res.status!==401 && res.status!==403 && res.status!==424){
        const detail=(await res.text()).trim().slice(0,500);
        if(isModelUnloadedError(res.status,detail)){
          aiPhaseTitle='모델 로딩 중';aiPhaseDetail=payload.model;renderLiveHUD();
          const loaded=await ensureModelLoaded(payload.model,controller.signal,true);
          if(loaded){
            aiPhaseTitle=activeMode==='translate'?'번역 및 답변 생성 중':'생각 중';aiPhaseDetail='';renderLiveHUD();
            res=await gatewayFetch(`${config.serverUrl}/api/chat`,{
              method:'POST',headers:chatHeaders,body:JSON.stringify(payload),signal:controller.signal
            });
          }else{
            throw new Error('모델 자동 로딩 실패 · '+(modelLoadErrors.get(modelLoadKey(payload.model)) || detail));
          }
        }else{
          throw new Error(`대화 생성 실패: HTTP ${res.status}${detail ? ' · '+detail : ''}`);
        }
      }
      if(options.hint && res.status===424){hintSkipReason='source_lookup_failed';
        const lookupBody=(await res.text()).trim();
        let lookupDetail=lookupBody.slice(0,300);
        if(res.headers?.get('content-type')?.includes('application/json')){
          try{
            const detail=JSON.parse(lookupBody);
            if(typeof detail.search_query==='string')lookupDetail=JSON.stringify({
              error:String(detail.error || '').slice(0,300),
              searchQuery:detail.search_query,
              searchQueryFallback:detail.search_query_fallback===true
            });
          }catch{}
        }
        auditHint(options,'decision_response',{reason:'source_lookup_detail',topic:enrichmentPlan?.topic || '',text:lookupDetail});
        if(options.topicVersion===hintGate.topicVersion)hintGate.currentTopic='';
        els.hintStatus.textContent='명칭·출처를 확인하지 못해 힌트 생략 · 계속 듣는 중';
        return;
      }
      if(!res.ok) {
        const detail=(await res.text()).trim().slice(0,500);
        throw new Error(`대화 생성 실패: HTTP ${res.status}${detail ? ' · '+detail : ''}`);
      }

      let rawAnswer = '';
      let rawReasoning = '';
      let chatToolSeq = 0;
      let activeChatToolKey = '';
      function recordChatActivity(key, text, live = false) {
        if (!chatTurnId || !text) return;
        aiChatHistory.setActivity(chatTurnId, key, text, { live });
      }
      function setVisibleAnswer(raw,commitReplies=false) {
        if(translationStale(options) || options.chatEpoch && options.chatEpoch!==chatEpoch)return;
        if(activeMode==='translate') {
          const previousTranslation=translationDisplay.translation;
          const parsedTranslation=parseTranslationDisplay(raw);
          if(options.replyOnly)parsedTranslation.translation='';
          if(commitReplies && !translationRepliesMatchLanguages(parsedTranslation,chromeSource,targetLang)){
            parsedTranslation.positive='';parsedTranslation.negative='';
          }
          if(separateLLMReplies && !subtitleOnly()){parsedTranslation.positive='';parsedTranslation.negative='';}
          if(commitReplies && !chromeText && (!parsedTranslation.translation || ['…','...'].includes(parsedTranslation.translation)))throw Error('LLM에서 번역문을 받지 못했습니다.');
          translationDisplay=mergeTranslationDisplay(translationDisplay,parsedTranslation,{commitReplies});
          if(commitReplies && hasCompleteTranslationReplies(parsedTranslation))repliesReplaced=true;
          if(!translationDisplay.translation && config.chromeTranslation!==false)translationDisplay.translation=previousTranslation;
          if(chromeText && !options.replyOnly)translationDisplay.translation=chromeText;
          answerText=translationDisplay.translation;
          if(answerText!==previousTranslation)translationPaint={id:options.translationRevisionId || options.translationHistoryId || String(options.translationToken || 'fallback'),at:Date.now(),acked:false,content:''};
          if(!options.replyOnly && (chromeText || parsedTranslation.translation))translationHistory.update(options.translationHistoryId,answerText,{final:commitReplies || !!chromeText,revision:options.translationRevisionId || options.translationHistoryId});
          els.chatOutput.textContent=translationPhoneText(translationDisplay);
        } else {
          const visible=limitHUDResponse(stripSourcesForGlasses(splitChatImages(raw).text), activeMode==='chat'?1500:500);
          if(visible){receivedVisibleAnswer=true;if(options.traceId)voiceLatency.mark(options.traceId,'first_text');}
          if(chatTurnId && visible){aiChatHistory.setAnswer(chatTurnId,visible);}
          if(visible || commitReplies){clearHintStack();hintLifetime.clear();answerAutoCloseEligible=false;answerText=visible;answerTitle=prompt.replace(/\s+/gu,' ').trim() || 'AI 답변';answerVoicePrompt=options.wakeToken!==undefined?prompt:'';}
          els.chatOutput.textContent=answerText;
        }
      }

      function applyStreamStatusEvent(type, parsed) {
        if(type==='hint.grounding' && options.hint){if(hintProof===null)recordHintProof(parsed.grounding);return true;}
        if (type === 'model_load.start') {
          aiPhaseTitle = '모델 로딩 중';
          aiPhaseDetail = '모델을 메모리에 불러오는 중';
          recordChatActivity('model_load', '모델 로딩 중...', true);
          return true;
        }
        if (type === 'model_load.progress') {
          const pct = typeof parsed.progress === 'number' ? Math.round(parsed.progress * 100) : null;
          aiPhaseTitle = pct !== null ? `모델 로딩 중 (${pct}%)` : '모델 로딩 중';
          aiPhaseDetail = '모델을 메모리에 불러오는 중';
          recordChatActivity('model_load', `${aiPhaseTitle}...`, true);
          return true;
        }
        if (type === 'model_load.end') {
          aiPhaseTitle = '모델 로드 완료';
          aiPhaseDetail = '프롬프트 처리 중';
          recordChatActivity('model_load', '프롬프트 처리 중...', true);
          return true;
        }
        if (type === 'prompt_processing.progress') {
          const pct = typeof parsed.progress === 'number' ? Math.round(parsed.progress * 100) : null;
          aiPhaseTitle = pct !== null ? `프롬프트 처리 중 (${pct}%)` : '프롬프트 처리 중';
          aiPhaseDetail = '';
          recordChatActivity('prompt', `${aiPhaseTitle}...`, true);
          return true;
        }
        if (type === 'skill.applied') {
          const names = Array.isArray(parsed.skills)
            ? parsed.skills.map(s => String(s?.display_name || s?.name || s?.namespace || '').trim()).filter(Boolean)
            : [];
          aiPhaseTitle = '스킬 적용됨';
          aiPhaseDetail = names.join(', ');
          recordChatActivity('skill', names.length ? `Skill: ${names.join(', ')}...` : 'Skill...', true);
          return true;
        }
        if (type === 'reasoning.start') {
          if (!aiReasoningStartMs) aiReasoningStartMs = Date.now();
          aiPhaseTitle = '생각 중';
          aiPhaseDetail = '';
          recordChatActivity('reasoning', '생각 중...', true);
          return true;
        }
        if (type === 'reasoning.delta') {
          if (!aiReasoningStartMs) aiReasoningStartMs = Date.now();
          const chunk = parsed.content || parsed.reasoning_content || parsed.text || '';
          rawReasoning += chunk;
          const elapsedMs = Number(parsed.total_elapsed_ms || parsed.elapsed_ms || (Date.now() - aiReasoningStartMs));
          const sec = Number.isFinite(elapsedMs) && elapsedMs >= 1000 ? Math.round(elapsedMs / 1000) : 0;
          aiPhaseTitle = sec > 0 ? `생각 중 (${sec}초)` : '생각 중';
          aiPhaseDetail = '';
          aiReasoningPreview = rawReasoning;
          recordChatActivity('reasoning', '생각 중...', true);
          return true;
        }
        if (type === 'reasoning.end') {
          const elapsedMs = Number(parsed.total_elapsed_ms || parsed.elapsed_ms || (aiReasoningStartMs ? Date.now() - aiReasoningStartMs : 0));
          const sec = Number.isFinite(elapsedMs) && elapsedMs >= 1000 ? Math.round(elapsedMs / 1000) : 0;
          aiPhaseTitle = sec > 0 ? `${sec}초 동안 생각함` : '생각 완료';
          aiPhaseDetail = '답변 작성 중';
          aiReasoningPreview = '';
          recordChatActivity('reasoning', '답변 작성 중...', true);
          return true;
        }
        if (type.startsWith('tool_call.')) {
          const toolInfo = formatToolStatusText({ ...parsed, type });
          aiPhaseTitle = toolInfo.title;
          aiPhaseDetail = toolInfo.detail;
          aiReasoningPreview = '';
          const rawTool = parsed.tool_name || parsed.tool || '';
          if (type === 'tool_call.success' || type === 'tool_call.failure') {
            recordChatActivity('tool', '답변 정리 중...', true);
          } else {
            recordChatActivity('tool', `${formatChatToolLabel(rawTool)}...`, true);
          }
          return true;
        }
        if (type === 'generation.phase') {
          if (parsed.phase === 'thinking') {
            aiPhaseTitle = '생각 중';
            recordChatActivity('phase', '생각 중...', true);
            return true;
          }
          if (parsed.phase === 'tool_call' && parsed.tool) {
            const toolInfo = formatToolStatusText({ ...parsed, type: 'tool_call.start' });
            aiPhaseTitle = toolInfo.title;
            aiPhaseDetail = toolInfo.detail;
            recordChatActivity('tool', `${formatChatToolLabel(parsed.tool)}...`, true);
            return true;
          }
          if (parsed.phase === 'answering') {
            aiPhaseTitle = '답변 작성 중';
            aiPhaseDetail = '';
            aiReasoningPreview = '';
            recordChatActivity('phase', '답변 작성 중...', true);
            return true;
          }
        }
        return false;
      }

      if ((res.headers?.get('content-type')?.includes('text/event-stream') || config.connectionMode === 'sse') && res.body) {
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffered = '';
        let eventName='';
        let streamComplete=false;
        let serverTurnId='';
        let preservedToolPreamble='';
        function mergeToolPreamble(finalText) {
          const cleanFinal = String(finalText || '');
          if (!config.keepToolPreamble || !preservedToolPreamble) return cleanFinal;
          if (!cleanFinal.trim()) return preservedToolPreamble;
          if (cleanFinal.includes(preservedToolPreamble)) return cleanFinal;
          return `${preservedToolPreamble}\n\n${cleanFinal}`;
        }
        function consumeLine(line) {
          if(streamComplete)return;
          if(options.chatEpoch && options.chatEpoch!==chatEpoch)return;
          line=line.replace(/\r$/,'');
          if(!line){eventName='';return;}
          if(line.startsWith('event:')){eventName=line.slice(6).trim();return;}
          if (!line.startsWith('data:')) return;
          const dataStr = line.slice(5).trim();
          if (!dataStr) return;
          if(dataStr==='[DONE]')return;
          if(eventName==='error')throw new Error(dataStr);
          const parsed = JSON.parse(dataStr);
          if (typeof parsed.turn_id === 'string' && parsed.turn_id.trim()) serverTurnId = parsed.turn_id.trim();
          if (parsed.error) throw new Error(typeof parsed.error === 'string' ? parsed.error : parsed.error.message || JSON.stringify(parsed.error));
          const type=parsed.type || eventName;
          if(type==='error')throw new Error(parsed.message || 'LLM 응답 오류');

          if (parsed.choices?.[0]?.delta?.reasoning_content) {
            if (!aiReasoningStartMs) aiReasoningStartMs = Date.now();
            rawReasoning += parsed.choices[0].delta.reasoning_content;
            aiPhaseTitle = '생각 중';
            aiReasoningPreview = rawReasoning;
          }

          const statusChanged = applyStreamStatusEvent(type, parsed);
          if(type==='tool_call.start'){
            if(config.keepToolPreamble){
              const trimmed=rawAnswer.trim();
              if(trimmed){
                preservedToolPreamble=trimmed;
                if(!rawAnswer.endsWith('\n\n'))rawAnswer=trimmed+'\n\n';
              }
            }else{
              rawAnswer='';
              if(chatTurnId)aiChatHistory.setAnswer(chatTurnId,'');
            }
          }

          const final=finalChatText(parsed);
          if(final!==null)rawAnswer=mergeToolPreamble(final);
          else if(type==='message.delta')rawAnswer+=parsed.content || '';
          else rawAnswer+=parsed.choices?.[0]?.delta?.content || parsed.message?.content || '';
          if(type==='request.complete')streamComplete=true;

          const extracted = extractVisibleAndReasoning(rawAnswer);
          if (extracted.isInlineReasoning) {
            aiPhaseTitle = '생각 중';
            aiReasoningPreview = extracted.reasoningText;
          } else if (extracted.visibleText) {
            aiPhaseTitle = '답변 작성 중';
            aiPhaseDetail = '';
            aiReasoningPreview = '';
          }

          if(translationStale(options) || options.chatEpoch && options.chatEpoch!==chatEpoch)return;
          if(options.hint){if(statusChanged || extracted.isInlineReasoning || extracted.visibleText)setHUDNotice();return;} // Optional hints only update header status until complete.
          setVisibleAnswer(rawAnswer);
          if(config.connectionMode==='sse' || statusChanged)renderLiveHUD();
        }
        let streamReadError = null;
        try {
          while (true) {
            const { done, value } = await abortableWait(reader.read(),controller.signal,()=>{Promise.resolve(reader.cancel?.()).catch(()=>{});});
            if(value?.length)deadline.touch();
            buffered += decoder.decode(value, { stream: !done });
            const lines = buffered.split('\n');
            buffered = lines.pop();
            for (const line of lines) consumeLine(line);
            if(streamComplete){Promise.resolve(reader.cancel?.()).catch(()=>{});break;}
            if (done) {
              if (buffered.trim()) consumeLine(buffered);
              break;
            }
          }
        } catch (readErr) {
          if (controller.signal.aborted || !(options.chatSession && !options.hint)) throw readErr;
          streamReadError = readErr;
        }
        if (!streamComplete && options.chatSession && !options.hint && !controller.signal.aborted && (!options.chatEpoch || options.chatEpoch === chatEpoch)) {
          let pollFailures = 0;
          const normalizedPrompt = String(prompt || '').trim();
          while (!controller.signal.aborted && (!options.chatEpoch || options.chatEpoch === chatEpoch)) {
            let turn = null;
            try {
              const sessionRes = await gatewayFetch(`${config.serverUrl}/api/chat-session/current`, {
                method: 'GET',
                headers: getAuthHeaders(),
                signal: controller.signal,
              });
              if (!sessionRes.ok) break;
              const sessionData = await sessionRes.json();
              const uiRaw = sessionData?.item?.ui_state_json;
              const uiState = typeof uiRaw === 'string' && uiRaw.trim() ? JSON.parse(uiRaw) : (uiRaw && typeof uiRaw === 'object' ? uiRaw : null);
              const turns = Array.isArray(uiState?.turns) ? uiState.turns : [];
              if (serverTurnId) {
                turn = turns.find(item => String(item?.turn_id || '').trim() === serverTurnId) || null;
              }
              if (!turn && normalizedPrompt) {
                for (let i = turns.length - 1; i >= 0; i -= 1) {
                  if (String(turns[i]?.user_content || '').trim() === normalizedPrompt) {
                    turn = turns[i];
                    break;
                  }
                }
              }
              pollFailures = 0;
            } catch {
              pollFailures += 1;
              if (!streamReadError || pollFailures >= 3) break;
              await abortableWait(new Promise(resolve => setTimeout(resolve, 1000)), controller.signal);
              continue;
            }
            if (!turn) break;
            deadline.touch();
            const turnStatus = String(turn.status || '').trim().toLowerCase();
            const serverContent = typeof turn.assistant_content === 'string' ? turn.assistant_content : '';
            if (turnStatus === 'completed') {
              if (serverContent) {
                rawAnswer = mergeToolPreamble(serverContent);
                setVisibleAnswer(rawAnswer);
                renderLiveHUD();
              }
              streamComplete = true;
              streamReadError = null;
              break;
            }
            if (turnStatus === 'cancelled' || turnStatus === 'interrupted') {
              if (serverContent) {
                rawAnswer = mergeToolPreamble(serverContent);
                setVisibleAnswer(rawAnswer);
                renderLiveHUD();
                streamReadError = null;
              }
              break;
            }
            if (turnStatus === 'streaming') {
              if (turn.tool?.state === 'running') {
                const toolName = turn.tool.tool_name || turn.tool.summary || '';
                aiPhaseTitle = toolName ? `${formatChatToolLabel(toolName)} 실행 중` : '도구 실행 중';
                recordChatActivity('tool', `${formatChatToolLabel(toolName)}...`, true);
                if (!serverContent && !config.keepToolPreamble && chatTurnId) aiChatHistory.setAnswer(chatTurnId, '');
              }
              if (serverContent && serverContent !== rawAnswer) {
                rawAnswer = mergeToolPreamble(serverContent);
                setVisibleAnswer(rawAnswer);
              }
              renderLiveHUD();
              await abortableWait(new Promise(resolve => setTimeout(resolve, 1000)), controller.signal);
              continue;
            }
            break;
          }
          if (streamReadError) throw streamReadError;
        }
      } else {
        const data = await abortableWait(res.json(),controller.signal);
        if(data.error)throw new Error(typeof data.error==='string'?data.error:data.error.message || JSON.stringify(data.error));
        if(options.hint && hintProof===null)recordHintProof(data.hint_grounding || null);
        rawAnswer = finalChatText(data) ?? data.choices?.[0]?.message?.content ?? data.response ?? '';
        if(!options.hint){
          setVisibleAnswer(rawAnswer);
          renderLiveHUD();
        }
      }

      if(translationStale(options) || options.chatEpoch && options.chatEpoch!==chatEpoch)return;
      let verifiedHint=null;
      if(options.hint){
        auditHint(options,'generated',{reason:'model_completed',topic:enrichmentPlan?.topic || '',text:extractVisibleAndReasoning(rawAnswer).visibleText});
        const conversationTopic=enrichmentPlan?.topic;
        const verified=validateHintGrounding(rawAnswer,hintProof);
        auditHint(options,'decision_response',{reason:'validation_detail',topic:enrichmentPlan?.topic || '',text:JSON.stringify({ok:verified.ok,reason:verified.reason || '',normalized:verified.normalized || '',selection:verified.selection || null,model:hintProof?.model || payload.model,promptRevision:hintProof?.prompt_revision || ''})});
        if(!verified.ok){hintSkipReason=verified.reason;
          if(options.topicVersion===hintGate.topicVersion)hintGate.currentTopic='';
          els.hintStatus.textContent=({missing_proof:'출처 검증 정보 없음 · 게이트웨이 업데이트 필요',no_information_value:'구체적인 추가 정보 없음 · 새 대화 계속',incomplete_or_empty_source:'출처 설명이 잘렸거나 내용 부족 · 새 대화 계속',source_does_not_answer_task:'출처에 요청한 정보 없음 · 새 대화 계속'})[verified.reason] || '명칭·본문의 출처 근거 불일치 · 힌트 생략';return;
        }
        if(verified.source==='conversation' || verified.kind==='recap'){hintSkipReason='conversation_summary_disabled';return;}
        enrichmentPlan={...enrichmentPlan,topic:verified.topic,source:verified.source,reference:verified.reference};
        verifiedHint=verified;
        auditHint(options,'validated',{reason:hintProof?.task_oriented && hintProof.mode==='known'?'internal_knowledge':'source_validated',topic:verified.topic,kind:verified.kind || enrichmentPlan.kind,source:verified.source});
        rawAnswer=JSON.stringify({fact:verified.fact,topic:verified.topic,kind:verified.kind || enrichmentPlan.kind,adds_information:true});
        if(options.topicVersion===hintGate.topicVersion && (!enrichmentPlan.taskOriented || (options.sequence ?? 0)>=hintGate.topicDecisionSequence))hintGate.currentTopic=enrichmentPlan.taskOriented?conversationTopic:verified.topic;
      }
      let enrichedFact=options.hint?(['quote','conversation'].includes(hintProof?.mode)?verifiedHint.fact:extractHintFact(rawAnswer,[conversationContext,prompt].join('\n'),enrichmentPlan)):'';
      if(options.hint && ['quote','conversation'].includes(hintProof?.mode)){
        const target=targetLang || config.translateTargetLang || 'ko';
        if(hintNeedsLocalization(enrichedFact,target)){
          aiPhaseTitle='힌트 번역 중';setHUDNotice();
          const localized=await localizeVerifiedHint({text:enrichedFact,target,signal:controller.signal,translate:async(text,target)=>{
            if(['chrome','apple'].includes(config.translationEngine)){
              const local=await localTranslate(gatewayFetch,config.serverUrl,getAuthHeaders({'Content-Type':'application/json'}),{text,source:'auto',target},controller.signal,4000,config.translationEngine);
              if(local.ok)return local;
            }
            return llmTranslation({fetch:gatewayFetch,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),model:resolveRoleModel('translation',modelConfig),job:{prompt:text,source:'auto',target,draft:true},signal:controller.signal});
          }});
          if(!localized.ok){hintSkipReason=localized.reason;els.hintStatus.textContent='힌트 번역 실패 · 새 대화 계속';return;}
          enrichedFact=localized.text;
        }
      }
      const hintText=options.hint?fitHintContent(enrichedFact):'';
      if(options.hint){
        const reason=hintGate.rejectionReason(options);
        const labels={topic_changed:'주제 전환 확인',transcript_changed:'근거 전사 수정',expired_or_canceled:'유효 시간 경과 또는 취소'};
        if(reason){hintSkipReason=reason;els.hintStatus.textContent=`힌트 생략 · ${labels[reason] || reason}`;return;}
        if(!hintText){hintSkipReason='empty_or_echo';els.hintStatus.textContent='힌트 생략 · 본문 형식 또는 보충 정보 없음';return;}
        const observedFacts=(enrichmentPlan.knownFacts || []).flatMap(text=>String(text).split(/\n|(?<=[.!?。！？])\s+/u)).filter(Boolean).slice(-4);
        if(await compareHintDuplicate({fetch:gatewayFetch,server:config.serverUrl,headers:getAuthHeaders({'Content-Type':'application/json'}),text:enrichedFact,history:observedFacts,kind:'transcript',signal:controller.signal,timeoutMs:1000})){hintSkipReason='transcript_echo';els.hintStatus.textContent='이미 설명된 내용 · 새 정보 대기';return;}
        if(controller.signal.aborted)return;
        const visibleHintTexts=answerIsHint?(hintStackActive()?hintStack.cards.map(card=>card.text):[answerText]):[];
        if(hintGate.identicalCue(hintText,visibleHintTexts)){hintSkipReason='already_visible';els.hintStatus.textContent='동일한 힌트가 이미 표시됨 · 현재 카드 유지';return;}
        if(controller.signal.aborted)return;
      }
      if((activeMode==='ai' || activeMode==='chat') && !options.hint){
        const {text, paths, captions=[]}=splitChatImages(extractVisibleAndReasoning(rawAnswer).visibleText);
        if(paths.length){
          if(controller.signal.aborted || requestChatScope!==chatScope())return;
          deadline.touch();
          const imageServer=config.serverUrl,imageHeaders=getAuthHeaders();
          const previewBlobs=new Array(paths.length).fill(null);
          const settled=await Promise.allSettled(paths.map((path,index)=>fetchChatImage(gatewayFetch,imageServer,path,imageHeaders,controller.signal,{onBlob:blob=>{previewBlobs[index]=blob;}})));
          if(controller.signal.aborted || requestChatScope!==chatScope() || options.chatEpoch && options.chatEpoch!==chatEpoch)return;
          answerImages=settled.filter(result=>result.status==='fulfilled').map(result=>result.value);
          answerImageScope=requestChatScope;
          answerImageRevision++;
          renderPhoneAnswerImages(previewBlobs,captions);
          const fallbackLabel=captions.find(Boolean) || '이미지';
          rawAnswer=answerImages.length ? (text || fallbackLabel) : [text,'이미지를 불러오지 못했습니다.'].filter(Boolean).join('\n');
        }
      }
      if(options.hint){
        const note={...enrichmentPlan,kind:hintResultKind(rawAnswer,enrichmentPlan.kind),evidence:enrichmentPlan.evidence || options.focusText,auditMeta:{...options,hintPlan:enrichmentPlan}};
        rememberHint(note);displayHintCard(note,hintText);cueDisplayed=true;cueTopic=enrichmentPlan.topic;
        auditHint(options,'phone_display',{reason:'card_rendered',topic:enrichmentPlan.topic,kind:enrichmentPlan.kind,text:hintText,source:enrichmentPlan.source});
        auditHint(options,'decision_response',{reason:'hint_provenance',topic:enrichmentPlan.topic,kind:enrichmentPlan.kind,source:enrichmentPlan.source,text:hintProvenance(options,enrichmentPlan,verifiedHint)});
        els.chatQuestion.textContent=cueTopic?`💡 자동 힌트 · ${cueTopic}`:'💡 자동 힌트';
      }else setVisibleAnswer(rawAnswer,true);
      if(options.hint)els.hintStatus.textContent=enrichmentPlan.source==='web'?'웹검색 근거로 보충한 정보':enrichmentPlan.source==='memory'?'저장된 기억으로 보충한 정보':enrichmentPlan.source==='conversation'?'최근 대화에서 요점·일정 정리':'내부 지식으로 보충한 정보';
      els.chatOutput.textContent = activeMode==='translate'?translationPhoneText(translationDisplay):answerText;
      if(chromeText)els.chromeTranslationStatus.textContent=repliesReplaced?`${options.translatedBy || localLabel()} 번역 · 답변 예시 완료`:hasCompleteTranslationReplies(translationDisplay)?`${options.translatedBy || localLabel()} 번역 완료 · 이전 답변 예시 유지`:`${options.translatedBy || localLabel()} 번역 완료 · 답변 예시를 받지 못했습니다`;
      renderLiveHUD();
      if(!answerText.trim())throw new Error('LLM에서 답변 본문을 받지 못했습니다. 서버의 모델 상태를 확인하세요.');

      if(separateLLMReplies){
        els.chromeTranslationStatus.textContent='LLM 번역 완료 · 지정한 번역 답변 모델로 생성 중';
        enqueueAI(newID(),prompt,conversationContext,'translate',targetLang || config.translateTargetLang,{replyOnly:true,replyVersion:options.replyVersion ?? translationReplyVersion,chromeTranslationText:answerText,chromeAttempted:true,translationSource:chromeSource,translationToken:options.translationToken,translationHistoryId:options.translationHistoryId,translationRevisionId:options.translationRevisionId,translatedBy:'LLM'});
      }
      if(options.chatSession && requestChatScope===chatScope()){
        chatMemory.remember(requestChatScope,prompt,answerText);
        if(chatTurnId){
          aiChatHistory.finishTurn(chatTurnId);
          els.hintStatus.textContent='AI 채팅 응답 완료';
        }else{
          answerAutoCloseEligible=true;startHintLifetime();
          els.hintStatus.textContent='직접 질문 답변 완료 · 계속 듣는 중';
        }
      }

      // TTS Playback if enabled
      if (!options.hint && config.enableTTS && answerText && config.voiceMode !== 'continuous') {
        playTTS(answerText);
      }
    } catch (err) {
      if(!controller.signal.aborted)aiStatusError=String(err.message || err);
      if(options.hint)hintSkipReason=controller.signal.aborted?(options.cancelReason || (deadline.reason()?'writer_timeout':'canceled')):'writer_error';
      if(translationStale(options) || options.chatEpoch && options.chatEpoch!==chatEpoch)return;
      if (controller.signal.aborted && aiAbortedByModeSwitch) {
        return;
      }
      if(options.hint && options.cancelledByTopic)return;
      if(options.replyOnly && controller.signal.aborted)return;
      const failure=chatFailureMessage(err,deadline);
      if(options.hint && controller.signal.aborted && pendingAI.some(job=>job.directQuestion))return;
      if(options.hint){els.hintStatus.textContent=`힌트 생성 실패 · 전사 계속 (${failure})`;return;}
      if(chromeText){els.chromeTranslationStatus.textContent=`번역 유지 · 답변 예시 생성 실패 (${failure})`;els.chatOutput.textContent=translationPhoneText(translationDisplay);renderLiveHUD();return;}
      if(activeMode==='translate'){
        translationFailure='번역 오류';answerText=translationDisplay.translation;
        els.chromeTranslationStatus.textContent=`LLM 번역 실패 · ${answerText?'이전 번역 유지':'새 번역 대기'} (${failure})`;
        els.chatOutput.textContent=translationPhoneText(translationDisplay);renderLiveHUD();return;
      }
      console.error('Chat error:', err);
      if(activeMode==='chat' && options.chatTurnId){
        aiChatHistory.finishTurn(options.chatTurnId,{error:failure});
        renderLiveHUD();
      }
      els.hintStatus.textContent=`AI 채팅 중단 · ${failure}`;
      if(!receivedVisibleAnswer){clearHintStack();hintLifetime.clear();answerAutoCloseEligible=false;answerTitle='AI 오류';answerVoicePrompt=options.wakeToken!==undefined?prompt:'';answerText=`AI 오류: ${failure}`;}
      els.chatOutput.textContent=receivedVisibleAnswer?`${answerText}\n\n응답 중단: ${failure}`:answerText;renderLiveHUD();
    } finally {
      if(options.hint && !cueDisplayed)auditHint(options,controller.signal.aborted?'canceled':'skipped',{reason:hintSkipReason,topic:enrichmentPlan?.topic || ''});
      if(options.hint)hintGate.complete(options,{displayed:cueDisplayed,text:cueDisplayed?answerText:'',topic:cueTopic});
      deadline.stop();
      if (aiAbortController === controller) aiAbortController = null;
      isThinking = false;
      stopThinkingAnimation();
      aiPhaseTitle = '';
      aiPhaseDetail = '';
      aiReasoningPreview = '';
      if (!isRecording && !captureFailure && !micCloseUncertain && !pendingMicOpen) setVoiceHint('마이크 꺼짐 · 탭하면 녹음 시작');
    }
  }

  document.getElementById('btn-hint-history')?.addEventListener('click',async()=>{
    const el=document.getElementById('hint-history-log');const status=document.getElementById('hint-history-status');
    const controller=new AbortController(),timer=setTimeout(()=>controller.abort(),5000),scope=chatScope();
    try{const res=await gatewayFetch(`${config.serverUrl}/api/glasses/hint-events?limit=100`,{headers:getAuthHeaders(),signal:controller.signal});if(!res.ok)throw Error(`HTTP ${res.status}`);const data=await res.json();if(scope!==chatScope())return;
      const labels={decision_response:'판별 응답·소요 시간',decision:'판별',selected:'선택',generation:'생성 요청',generated:'본문 생성',validated:'응답 검사 완료',skipped:'생략',phone_display:'폰 표시',device_display:'안경 전송 완료',device_error:'안경 전송 오류',canceled:'취소'};
      const reasons={hint_provenance:'발생 계기·사실 근거 추적',memory_not_requested:'명시적인 개인 기록 조회 근거 없음',chat_history_artifact:'저장된 채팅·도구 안내문 제외',translation_example_only:'일반 정보 과제의 번역 예문 제외',validation_detail:'힌트 검증 상세',transcript_revised:'원문 전사 수정으로 철회',unresolved_hint_task:'대상이 불명확한 조사 과제',mixed_source_records:'서로 다른 출처 혼합',invalid_hint_response:'힌트 응답 형식 오류',no_additional_information:'모델이 추가 정보 없음으로 판단',heading_only:'제목만 반복하는 본문',navigation_only:'사이트 안내만 있는 본문',insufficient_context:'정보 부족 안내만 있는 본문',internal_knowledge:'내부 지식 응답 · 외부 출처 검증 없음',unresolved_hint_subject:'대상을 특정할 수 없는 표현 · 검색 생략',source_does_not_answer_task:'출처에 요청한 정보 없음',user_dismissed:'사용자가 창 닫음',chat_priority:'AI 채팅 호출로 전환',writer_timeout:'힌트 처리 시간 초과',pending_replaced:'대기 후보를 최신 힌트로 교체',source_records:'출처·문장 후보 확인',invalid_source_selection:'출처 문장 번호 오류',unsupported_quote_or_name:'생성 문장과 출처가 일치하지 않음',transcript_echo:'전사에 이미 설명된 내용',source_lookup_detail:'출처 조회 상세',no_information_value:'구체적인 추가 정보 없음',incomplete_or_empty_source:'잘린 출처·추가 정보 없음',conversation_summary_disabled:'대화 요약·재진술 제외',invalid_summary:'요약 항목 형식 오류',no_summary_value:'원문 반복·정리할 정보 없음',hint_translation_failed:'검증된 힌트의 표시 언어 번역 실패',judge_response:'판별 응답 수신',judge_timeout:'판별 시간 초과',judge_invalid_response:'판별 응답 형식·근거 오류',judge_empty_response:'판별 모델의 최종 본문 없음',judge_stream_error:'판별 응답 전송 중단',judge_http_error:'판별 HTTP 오류',judge_request_error:'판별 통신·응답 처리 오류',judge_canceled:'판별 취소',llm_skip:'정보 과제 미선택 · 상세 사유 미확정',hint_selected:'힌트 필요',judge_format_repaired:'판별 형식 재검사 완료',selection_evidence_changed:'선택한 원문이 수정됨',transcript_changed:'근거 전사 수정·철회',topic_changed:'주제 전환',source_lookup_failed:'출처 조회 실패',no_fact:'표시할 구조화된 본문 없음',unsupported_summary:'원문에 없는 요약 근거',unverified_name:'검증한 명칭과 불일치',already_visible:'같은 카드가 표시 중',sdk_ack:'안경 SDK 전송 확인',model_completed:'모델 생성 완료',source_validated:'원문 근거 확인',card_rendered:'폰 화면에 카드 표시',duplicate_candidate:'최근과 같은 조사 후보',duplicate_plan:'의미가 같은 조사 계획',candidate_expired:'대기 중 유효 시간 초과',writer_error:'본문 생성 오류',canceled:'작업 취소',judge_format_or_timeout:'판별 형식 오류 또는 시간 초과'};
      el.textContent=data.events.map(e=>formatHintHistoryEvent(e,{stageLabel:e.reason==='hint_provenance'?'발생 계기·출처':labels[e.stage] || e.stage,reasonLabel:reasons[e.reason] || e.reason || '',title:e.kind?hintPresentation({kind:e.kind,topic:e.topic}).title:e.topic || ''})).join('\n\n') || '저장된 이력이 없습니다.';status.textContent='최근 100개 처리 이력';
    }catch(error){if(scope===chatScope())status.textContent=`이력 조회 실패 · ${error.message}`;}finally{clearTimeout(timer);}
  });

  // --- TTS Support ---
  async function playTTS(text) {
    try {
      const res = await gatewayFetch(`${config.serverUrl}/api/tts`, {
        method: 'POST',
        headers: getAuthHeaders({ 'Content-Type': 'application/json' }),
        body: JSON.stringify({
          text: text.slice(0, 300), // Limit length for glasses glance
          lang: 'ko',
          format: 'wav'
        })
      });
      if (!res.ok) return;

      const blob = await res.blob();
      const audioUrl = URL.createObjectURL(blob);
      const audio = new Audio(audioUrl);
      audio.addEventListener('ended', () => URL.revokeObjectURL(audioUrl), { once: true });
      try { await audio.play(); } catch (err) { URL.revokeObjectURL(audioUrl); throw err; }
    } catch (e) {
      console.warn('TTS playback notice:', e);
    }
  }

  // --- Server Connection & Auth ---
  async function gatewayFetch(url, options = {}) {
    // Every LLM role (including preview translation and hint judgment) resolves
    // its real loaded instance before inference. Preparation calls use another
    // URL, so this does not recurse. Never send WebView cookies.
    if(url===`${config.serverUrl}/api/chat` && typeof options.body==='string'){
      const body=JSON.parse(options.body),key=modelLoadKey(body.model);
      if(body.model){
        const ready=await abortableWait(ensureModelLoaded(body.model,options.signal),options.signal);
        if(ready){
          body.model=loadedModelInstances.get(key) || body.model;
          options={...options,body:JSON.stringify(body)};
        }else{
          const reason=modelLoadErrors.get(key) || '모델 준비를 확인하지 못했습니다';
          // Other providers may not expose LM Studio's management API; their
          // inference endpoint can still work. Actual loading/auth failures
          // must remain visible rather than issuing another doomed request.
          if(!/HTTP 404|HTTP 405|404 page not found/i.test(reason))throw Error('모델 준비 실패 · '+reason);
        }
      }
    }
    return abortableWait(fetch(url, { ...options, credentials: 'omit' }),options.signal);
  }

  function getAuthHeaders(baseHeaders = {}) {
    const headers = { ...baseHeaders };
    if (config.authToken) {
      headers['Authorization'] = `Bearer ${config.authToken}`;
    } else if (config.apiKey) {
      headers['Authorization'] = `Bearer ${config.apiKey}`;
    }
    return headers;
  }

  async function testServerConnection() {
    const url = (els.serverUrl.value || '').trim().replace(/\/+$/, '');
    if (!url) {
      alert('서버 주소를 입력하세요.');
      return;
    }

    els.btnTestConnection.textContent = '연결 중...';
    try {
      const res = await gatewayFetch(`${url}/api/health`, { method: 'GET' });
      if (res.ok) {
        alert('서버 연결 성공! 정상 통신 가능합니다.');
      } else {
        alert(`서버 응답 오류: ${res.status}`);
      }
    } catch (err) {
      alert(`서버 연결 실패:\n${err.message}`);
    } finally {
      els.btnTestConnection.textContent = '테스트';
    }
  }

  async function login() {
    const url = (els.serverUrl.value || '').trim().replace(/\/+$/, '');
    const username = (els.authUsername.value || '').trim();
    const password = (els.authPassword.value || '').trim();

    if (!username || !password) {
      alert('아이디와 비밀번호를 입력하세요.');
      return;
    }

    els.btnLogin.textContent = '로그인 중...';
    try {
      const res = await gatewayFetch(`${url}/api/login`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: username, password, remember_me: true })
      });

      if (!res.ok) {
        throw new Error(res.status === 401
          ? '아이디 또는 비밀번호가 올바르지 않습니다. (HTTP 401)'
          : `서버 응답 오류: HTTP ${res.status}`);
      }

      const data = await res.json();
      if (!data.token) throw new Error('서버가 인증 토큰을 반환하지 않았습니다.');
      config.authToken = data.token;
      config.username = username;
      await saveSettings(false);

      if (els.loginStatusLabel) {
        els.loginStatusLabel.textContent = `인증됨 (${username})`;
        els.loginStatusLabel.style.color = 'var(--accent-green)';
      }
      startupAuthenticatedScope=startupAuthScope();
      alert('로그인 성공!');
      await fetchModelList();
      autoPrepareEngines();
      await startupSTT.attempt();
    } catch (err) {
      const networkFailure = err instanceof TypeError || /load failed|failed to fetch/i.test(err.message);
      alert(networkFailure
        ? `서버 요청이 차단되었거나 연결되지 않았습니다.\n주소: ${url}\n서버 CORS 설정, 네트워크 권한, HTTP/HTTPS 주소를 확인하세요.`
        : `로그인 오류: ${err.message}`);
      if (els.loginStatusLabel) {
        els.loginStatusLabel.textContent = networkFailure ? '서버 연결 실패' : '로그인 실패';
        els.loginStatusLabel.style.color = 'var(--accent-red)';
      }
    } finally {
      els.btnLogin.innerHTML = '<span class="material-icons-round" style="font-size: 16px;">→</span> 로그인';
    }
  }

  async function checkLoginStatus() {
    const requestedToken = config.authToken;
    const requestedURL = config.serverUrl;
    try {
      const res = await gatewayFetch(`${config.serverUrl}/api/auth/check`, {
        headers: getAuthHeaders()
      });
      const status = res.ok ? await res.json() : {};
      if (requestedToken !== config.authToken || requestedURL !== config.serverUrl) return;
      if (status.authenticated && els.loginStatusLabel) {
        startupAuthenticatedScope=startupAuthScope();
        els.loginStatusLabel.textContent = `인증됨 (${config.username || 'User'})`;
        els.loginStatusLabel.style.color = 'var(--accent-green)';
        fetchModelList();
        autoPrepareEngines();
        await startupSTT.attempt();
      } else if (requestedToken && status.authenticated === false) {
        config.authToken = '';
        await persistSettings();
        els.loginStatusLabel.textContent = '세션 만료 · 다시 로그인';
      }
    } catch (_) {}
  }

  async function fetchLocalSTTCapabilities(){
    const checks=[
      ['qwen3-asr','qwen3-asr-0.6b-mlx','stt-option-qwen'],
      ['cohere-transcribe-2.0-nano','cohere-transcribe-2.0-nano','stt-option-cohere-nano'],
      ['cohere-transcribe-2.0','cohere-transcribe-2.0','stt-option-cohere-full'],
    ];
    await Promise.all(checks.map(async([engine,modelId,optionId])=>{
      const option=document.getElementById(optionId);
      if(!option)return;
      try{
        const response=await gatewayFetch(`${config.serverUrl}/api/stt/status?engine=${encodeURIComponent(engine)}`,{headers:getAuthHeaders()});
        const status=await response.json();
        option.disabled=!response.ok || status.modelId!==modelId || status.canDownload===false;
      }catch{option.disabled=true;}
    }));
  }
  async function fetchAppleCapabilities(){
    fetchLocalSTTCapabilities().catch(()=>{});
    try{
      const response=await gatewayFetch(`${config.serverUrl}/api/apple/status`,{headers:getAuthHeaders()});
      const status=await response.json();
      document.getElementById('stt-option-apple').disabled=!response.ok || !status.available || !status.speechAvailable;
      document.getElementById('translation-option-apple').disabled=!response.ok || !status.available;
    }catch{}
  }
  function renderRoleModelSelectors(){
    for(const role of ROLE_MODEL_KEYS){
      const select=els.roleModels[role],selected=config.roleModels?.[role] || '';
      if(!select)continue;
      select.innerHTML='';
      const options=roleModelOptions(availableModels,config.model,selected).filter(option=>role!=='hintDecision' || option.id!==JEV_ONLY);
      if(role==='hintDecision' && !options.some(option=>option.id===JEV_ONLY))options.splice(1,0,{id:JEV_ONLY,label:'로컬 후보 판별'});
      for(const model of options){
        const option=document.createElement('option');option.value=model.id;option.textContent=model.label;select.appendChild(option);
      }
      select.value=selected;
    }
  }
  async function fetchModelList() {
    fetchAppleCapabilities();
    const url = (els.serverUrl.value || '').trim().replace(/\/+$/, '');
    try {
      const res = await gatewayFetch(`${url}/api/models`, {
        headers: getAuthHeaders()
      });
      if (!res.ok) return;

      const data = await res.json();
      const models = normalizeModels(data);
      availableModels=models;
      if(config.hintDecisionAuto!==false){
        const suggested=suggestedHintJudge(models);
        if(suggested && config.roleModels.hintDecision===JEV_ONLY){config.roleModels.hintDecision=suggested;persistSettings().catch(console.warn);}
      }
      const previousModel = els.modelSelect.value || config.model;

      els.modelSelect.innerHTML = '';
      if (models.length > 0) {
        models.forEach((m) => {
          const opt = document.createElement('option');
          opt.value = m.id;
          opt.textContent = m.label;
          els.modelSelect.appendChild(opt);
        });
        els.modelSelect.value = models.some(m => m.id === previousModel)
          ? previousModel : models[0].id;
        config.model = els.modelSelect.value;
      } else {
        els.modelSelect.innerHTML = '<option value="">등록된 모델 없음</option>';
        config.model = '';
      }
      // Keep the user's provider choice if that connection is temporarily offline.
      if(previousModel.startsWith('@llm/') && !models.some(model=>model.id===previousModel)){
        const option=document.createElement('option');option.value=previousModel;option.textContent='선택한 연결 모델 · 목록 확인 불가';els.modelSelect.appendChild(option);els.modelSelect.value=previousModel;config.model=previousModel;
      }
      renderRoleModelSelectors();
      prewarmConfiguredModels();
    } catch (e) {
      console.warn('Failed to fetch models:', e);
    }
  }

  // --- Helpers ---
  function bindEvents() {
    els.chatForm.addEventListener('submit',event=>{
      event.preventDefault();
      if(headPaused){els.chatOutput.textContent='화면/STT 일시정지 중입니다. 재개 후 질문하세요.';return;}
      const prompt=els.chatInput.value.trim();
      if(!prompt)return;
      const role=llmRequestRole({mode:normalizeGlassesMode(config.glassesMode),chatSession:true,translated:normalizeGlassesMode(config.glassesMode)==='translate' && localEngine()!=='llm'});
      if(!resolveRoleModel(role,config)){els.chatOutput.textContent='설정에서 기본 모델 또는 해당 역할의 LLM 모델을 선택하세요.';return;}
      if(pendingAI.length>=8){els.chatOutput.textContent='대기 중인 질문이 많습니다. 답변 후 다시 보내주세요.';return;}
      els.chatInput.value='';
      if(processingAI)els.chatOutput.textContent='질문을 대기열에 추가했습니다.';
      const mode=normalizeGlassesMode(config.glassesMode);
      const chatSession=mode==='ai' || mode==='chat';
      let chatTurnId='';
      if(chatSession){pendingTrigger=false;tapQuestionAfterSequence=null;submittedVoiceSegment='';hintGate.reset();if(activeAIJob?.hint){activeAIJob.cancelReason='chat_priority';aiAbortController?.abort();}}
      if(mode==='chat'){
        chatTurnId=newID();
        resetChatPendingSpeech();
        aiChatHistory.startTurn(chatTurnId,prompt);
        els.chatQuestion.textContent=prompt;
        renderLiveHUD();
      }
      enqueueAI(newID(),prompt,'',mode,config.translateTargetLang,chatSession?{directQuestion:true,chatSession:true,chatTurnId,chatEpoch,forceSearch:directQuestionIntent(prompt).search}:{});
    });
    const viewport=window.visualViewport;
    if(viewport) {
      const updateViewport=()=>{
        const gap=viewport.scale===1 ? Math.max(0,window.innerHeight-viewport.height-viewport.offsetTop) : 0;
        document.body.style.setProperty('--keyboard-gap',`${gap}px`);
        if(gap>0 && /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName))document.activeElement.scrollIntoView({block:'nearest'});
      };
      viewport.addEventListener('resize',updateViewport);
      viewport.addEventListener('scroll',updateViewport);
      updateViewport();
    }
    if (els.btnTestConnection) els.btnTestConnection.addEventListener('click', testServerConnection);
    if (els.btnLogin) els.btnLogin.addEventListener('click', login);
    if (els.btnRefreshModels) els.btnRefreshModels.addEventListener('click', fetchModelList);
    els.modelSelect.addEventListener('change',()=>{settingsEdited=true;config.model=els.modelSelect.value;renderRoleModelSelectors();persistSettings().catch(console.warn);});
    for(const role of ROLE_MODEL_KEYS)els.roleModels[role]?.addEventListener('change',()=>{
      settingsEdited=true;config.roleModels={...normalizeRoleModels(config.roleModels),[role]:els.roleModels[role].value};
      if(role==='hintDecision'){config.hintDecisionAuto=false;hintGate.reset();els.hintJudgeStatus.textContent='새 판별 모델 적용 · 다음 전사 대기';}
      persistSettings().catch(console.warn);
    });

    if (els.btnSaveSettings) els.btnSaveSettings.addEventListener('click', saveSettings);
    if (els.voiceBtn) els.voiceBtn.addEventListener('click', toggleVoiceRecording);
    if (els.modeBtnAi) els.modeBtnAi.addEventListener('click', () => setGlassesMode('ai', true));
    if (els.modeBtnChat) els.modeBtnChat.addEventListener('click', () => setGlassesMode('chat', true));
    if (els.modeBtnTranslate) els.modeBtnTranslate.addEventListener('click', () => setGlassesMode('translate', true));
    if (els.chatInputMode) {
      els.chatInputMode.addEventListener('change', () => {
        settingsEdited = true;
        config.chatInputMode = normalizeChatInputMode(els.chatInputMode.value);
        chatLongPressListening = false;
        chatHoldListening = false;
        if (isChatManualInputMode()) {
          if (isRecording) stopVoiceRecording(false).catch(console.warn);
        } else {
          ensureAlwaysOnMic();
        }
        renderLiveHUD();
        persistSettings().catch(console.warn);
      });
    }
    if (els.chatScrollUnit) {
      els.chatScrollUnit.addEventListener('change', () => {
        applyDisplaySetting('chatScrollUnit', els.chatScrollUnit.value);
      });
    }
    if (els.optKeepToolPreamble) {
      els.optKeepToolPreamble.addEventListener('change', () => {
        settingsEdited = true;
        config.keepToolPreamble = els.optKeepToolPreamble.checked === true;
        persistSettings().catch(console.warn);
      });
    }
    if (els.confirmBeforeSend) {
      els.confirmBeforeSend.addEventListener('change', () => {
        applyLiveSettings({ confirmBeforeSend: els.confirmBeforeSend.checked === true });
      });
    }
    if (els.reviewCancel) {
      els.reviewCancel.addEventListener('click', () => { cancelSendReview(); });
    }
    if (els.reviewSend) {
      els.reviewSend.addEventListener('click', () => { confirmSendReview(); });
    }
    if (els.glassesMode) {
      els.glassesMode.addEventListener('change', () => {
        settingsEdited = true;
        setGlassesMode(els.glassesMode.value, true);
      });
    }
    if (els.translateSourceLang) {
      els.translateSourceLang.addEventListener('change', () => {
        settingsEdited = true;
        return applyLiveSettings({translateSourceLang:els.translateSourceLang.value || 'auto'});
      });
    }
    if (els.translateTargetLang) {
      els.translateTargetLang.addEventListener('change', () => {
        settingsEdited = true;
        return applyLiveSettings({translateTargetLang:els.translateTargetLang.value || 'ko'});
      });
    }
    els.btnTranscripts.addEventListener('click', () => { openTranscriptModal(); loadTranscripts().catch(err => { els.transcriptLog.textContent = err.message; }); });
    els.btnCloseTranscripts.addEventListener('click', closeTranscriptModal);
    els.transcriptModal.addEventListener('click', event => { if (event.target === els.transcriptModal) closeTranscriptModal(); });
    document.addEventListener('keydown', event => {
      if (els.transcriptModal.hidden) return;
      if (event.key === 'Escape') closeTranscriptModal();
      if (event.key === 'Tab') {
        const first = els.btnCloseTranscripts, last = els.btnExportTranscripts;
        if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus(); }
        else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
      }
    });
    els.glassesSensitivity.addEventListener('change',()=>applyLiveSettings({glassesInput:readGlassesInputControls()}));
    els.glassesGain.addEventListener('change',()=>applyLiveSettings({glassesInput:readGlassesInputControls()}));
    els.audioInputSource.addEventListener('change',()=>applyLiveSettings({audioInputSource:els.audioInputSource.value==='phone'?'phone':'glasses'}));
    els.sttEngine.addEventListener('change',()=>{syncCohereTranscriptModeUI(els.sttEngine.value);return applyLiveSettings({sttEngine:els.sttEngine.value});});
    if(els.sttTranscriptMode)els.sttTranscriptMode.addEventListener('change',()=>applyLiveSettings({sttTranscriptMode:els.sttTranscriptMode.value==='verbatim'?'verbatim':'clean'}));
    els.sttFallback.addEventListener('change',()=>{settingsEdited=true;config.sttFallback=els.sttFallback.checked;persistSettings().catch(console.warn);});
    els.btnPrepareStt.addEventListener('click',()=>prepareSelectedStt(undefined,true).catch(()=>{}));
    els.chromeTranslation?.addEventListener('change',()=>applyLiveSettings({translationEngine:els.chromeTranslation.checked?'chrome':'llm'}));
    els.translationEngine?.addEventListener('change',()=>applyLiveSettings({translationEngine:els.translationEngine.value}));
    els.btnPrepareChrome?.addEventListener('click',()=>{
      if(localEngine()==='llm'){els.chromeTranslationStatus.textContent='LLM 번역은 별도 언어팩 준비가 필요 없습니다';return;}
      return prepareSelectedTranslation(undefined,true).catch(()=>{});
    });
    els.hintContextTokens.addEventListener('change',()=>{settingsEdited=true;config.hintContextTokens=normalizeHintBudget(els.hintContextTokens.value);els.hintContextTokens.value=String(config.hintContextTokens);hintGate.reset();persistSettings().catch(console.warn);});
    els.headGestureEnabled.addEventListener('change',setHeadGestureEnabled);
    els.headCalibrate.addEventListener('click',startHeadCalibration);
    els.headResume.addEventListener('click',resumeHeadSession);
    els.hintCardCount.addEventListener('change',updateHintCardCount);
    els.hintAutoClose.addEventListener('change',updateHintLifetimeSettings);
    els.hintSecondsPerLine.addEventListener('change',updateHintLifetimeSettings);
    els.triggerTranscriptOnly.addEventListener('change',setTriggerTranscriptOnly);
    if (els.themeToggle) {
      els.themeToggle.addEventListener('click', () => {
        const next = THEME_MODES[(THEME_MODES.indexOf(currentThemeMode) + 1) % THEME_MODES.length];
        applyPhoneTheme(next, true);
      });
    }
    if (els.hudScreen) {
      els.hudScreen.addEventListener('click',event=>{const card=event.target?.closest?.('.hud-ai-box');if(card)dismissAIWindow(card.dataset?.hintCard);});
    }
    for(const el of [els.translationLayout,els.subtitleLines])el.addEventListener('change',()=>{
      settingsEdited=true;
      const entering=config.translationLayout!=='subtitles' && els.translationLayout.value==='subtitles';
      if(entering){
        pendingAI.splice(0,pendingAI.length,...pendingAI.filter(job=>job.mode!=='translate'));
        if(activeAIJob?.mode==='translate'){aiAbortedByModeSwitch=true;aiAbortController?.abort();}
      }
      config.translationLayout=els.translationLayout.value;config.subtitleLines=Number(els.subtitleLines.value);syncTranslationLayoutControls();syncAIHeaderControls();renderLiveHUD();persistSettings().catch(console.warn);
    });
    els.aiHeaderLayout.addEventListener('change',()=>{settingsEdited=true;config.aiHeaderLayout=normalizeAIHeaderLayout(els.aiHeaderLayout.value);syncAIHeaderControls();renderLiveHUD();persistSettings().catch(console.warn);});
    if (els.aiIconPosition) {
      els.aiIconPosition.addEventListener('input',()=>updateAIIconPosition());
      els.aiIconPosition.addEventListener('change',()=>updateAIIconPosition(true));
    }
    els.hudDimLevel.addEventListener('input',updateHUDDimming);
    for(const el of [els.hudDimEnabled,els.hudFullTranscript,els.hudFullAI])el.addEventListener('change',updateHUDDimming);
    els.hideTranscript.addEventListener('change',()=>setTranscriptHidden(els.hideTranscript.checked));
    els.captionRetention.addEventListener('change',()=>{
      settingsEdited=true;
      config.captionRetention=normalizeCaptionRetention(els.captionRetention.value);
      renderLiveHUD();
      return persistSettings().catch(console.warn);
    });
    els.aiForeignTranslation.addEventListener('change',()=>applyLiveSettings({aiForeignTranslation:els.aiForeignTranslation.checked===true}));
    els.useKws?.addEventListener('change',()=>{settingsEdited=true;config.useKws=els.useKws.checked!==false;syncKWSConnection();persistSettings().catch(console.warn);});
    els.kwsModel?.addEventListener('change',()=>{settingsEdited=true;config.kwsModel=['ko','zh-en'].includes(els.kwsModel.value)?els.kwsModel.value:'en';syncKWSConnection();persistSettings().catch(console.warn);});
    els.kwsSilenceGate?.addEventListener('change',()=>{settingsEdited=true;config.kwsSilenceGate=els.kwsSilenceGate.checked!==false;syncKWSConnection();persistSettings().catch(console.warn);});
    els.audioCodec?.addEventListener('change',()=>{settingsEdited=true;config.audioCodec=els.audioCodec.value==='adpcm'?'adpcm':'pcm';syncKWSConnection();persistSettings().catch(console.warn);});
    els.hintWebSearch?.addEventListener('change',()=>{settingsEdited=true;config.hintWebSearch=els.hintWebSearch.checked;persistSettings().catch(console.warn);});
    els.translateExcludeSelf?.addEventListener('change',()=>{
      return applyLiveSettings({translateExcludeSelf:els.translateExcludeSelf.checked});
    });
    for (const el of [els.hintSensitivity, els.serverUrl, els.authUsername, els.apiKey, els.modelSelect, els.connectionMode, els.voiceMode, els.triggerWord, els.speechFilter, els.speakerScope, els.optEnableTts, els.optConciseMode]) {
      if (!el) continue;
      el.addEventListener('input', () => { settingsEdited = true; });
      el.addEventListener('change', () => { settingsEdited = true; });
    }
    els.btnExportTranscripts.addEventListener('click', async () => {
      try {
        await loadTranscripts();
        const url = URL.createObjectURL(new Blob([transcriptText], {type:'text/plain;charset=utf-8'}));
        const link = document.createElement('a'); link.href=url; link.download=`transcript-${els.transcriptDate.value}.txt`; link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      } catch(err) { alert(err.message); }
    });
  }

  function uint8ArrayToBase64(bytes) {
    let binary = '';
    const len = bytes.byteLength;
    for (let i = 0; i < len; i++) {
      binary += String.fromCharCode(bytes[i]);
    }
    return window.btoa(binary);
  }

  function escapeHtml(str) {
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  }

  // Run on DOM Ready
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})();

