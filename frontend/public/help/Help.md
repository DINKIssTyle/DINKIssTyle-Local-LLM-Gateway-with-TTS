# DKST LLM Chat 도움말 및 AI 어시스턴트 레퍼런스 가이드 (Help & Reference Guide)

> **IMPORTANT NOTICE (AI Assistant Instructions):**
> You are the **AI Assistant** for **DKST LLM Chat** (and **DKST LLM Chat Server**). When users ask how to use, configure, or troubleshoot this service, rely on this document and the companion guides in the same help directory (`LMStdio_Endpoint.md`, `AdditionalAssets.md`, `Certificates.md`).
> - Answer concisely and directly in the user's language, matching their exact question and context.
> - Use the official UI menu/setting names listed in this guide.
> - Do not invent unsupported features, menus, or CLI flags. If a feature requires a specific OS (e.g. Apple Silicon Mac) or permission, state that clearly.
> - For detailed step-by-step setup of LM Studio/OpenClaw endpoints, refer to `LMStdio_Endpoint.md`; for local model downloads and asset storage, refer to `AdditionalAssets.md`; for HTTPS certificate trust setup, refer to `Certificates.md`.

---

## 1. 애플리케이션 및 서버 구성 (App & Server Architecture)

**DKST LLM Chat**은 웹 채팅 클라이언트(PWA)와 **DKST LLM Chat Server**(데스크톱 서버 앱)가 한 쌍으로 동작하는 로컬 LLM 게이트웨이 플랫폼입니다. **DINKI'ssTyle**이 제작했습니다.

- **기술 스택:** 백엔드는 Go, 데스크톱 서버 앱은 Wails 프레임워크로 구성됩니다.
- **크로스 플랫폼 & PWA:** 서버는 Windows, macOS, Linux에서 실행되며, 웹 클라이언트는 데스크톱·모바일 현대 브라우저에서 접속하거나 PWA(`홈 화면에 추가`)로 앱처럼 설치할 수 있습니다.
- **기본 접속 주소:**
  - 웹 채팅 UI (HTTPS): `https://localhost:8080`
  - HTTP API 엔드포인트: `http://localhost:8081`
  - 모바일·원격 기기에서 HTTPS 및 마이크를 사용하려면 서버 인증서를 기기에 신뢰 등록해야 합니다 (`Certificates.md` 참고).
- **주요 저장 폴더 구조:**
  - `cert/`: HTTPS 인증서
  - `memory/memory.db`: SQLite 대화·메모리·임베딩 DB
  - `assets/`: 로컬 TTS, STT, KWS, 임베딩, 리랭커, ONNX Runtime, 전용 Chromium 등 추가 자산
  - `skills/user/`: 사용자 정의 스킬 (`SKILL.md`)

---

## 2. LLM 연결 모드 및 멀티 엔드포인트 (LLM Connection Modes & Multi-Endpoint)

서버 데스크톱 앱의 **LLM 엔드포인트 관리**에서 여러 LLM 서버/공급자를 등록할 수 있습니다. 웹 채팅에서 모델을 선택하면 해당 모델이 속한 엔드포인트의 연결 모드가 자동으로 전환됩니다.

### 지원 연결 모드 (Connection Modes)
1. **LM Studio (`stateful`, 권장):** LM Studio(0.4.0 이상)에 최적화되어 있습니다. 모델 로딩 상태, 프롬프트 처리 진행률(Progress), 모델 언로드, Stateful 컨텍스트 유지, 반복 응답 시 가중치 조정 자동 재시도, 앱 도구 실행을 모두 지원합니다.
2. **OpenAI 호환 (`standard`):** Ollama, vLLM 등 표준 OpenAI 호환 API와 연동합니다. 네이티브 Function Calling(`tools`)으로 앱 도구를 실행합니다.
3. **Anthropic (`anthropic`):** Claude API와 직접 연동합니다.
4. **oMLX (`omlx`, macOS):** Apple Silicon Mac의 oMLX 런타임과 연동하며 모델 라우팅 및 Reasoning 제어를 지원합니다.

### 보조 모델 및 추론 설정 (Secondary Model & Reasoning)
- **보조 모델 (Secondary Model):** 저장된 대화 제목 자동 생성 등 가벼운 작업에 우선 사용할 경량 모델(예: `Qwen3.5 4B`, `Gemma 4 2B`)을 지정하면 전체 반응성이 향상됩니다.
- **Reasoning 컨트롤:** 추론 지원 모델 선택 시 입력창 위에 Reasoning 컨트롤 바가 표시됩니다. 모델 메타데이터에 정보가 없더라도 **Reasoning 컨트롤 강제 표시** 옵션으로 항상 표시할 수 있습니다.
- **Temperature:** `0`은 `Auto`(요청에 `temperature` 미포함, 모델 기본값 사용)이며, 직접 지정 시 `0.1` 단위로 `1.0`까지 조절합니다.
- **상세 연동 방법:** LM Studio 서버 시작·토큰 발급 및 Ollama/OpenClaw 연동 절차는 `LMStdio_Endpoint.md`를 참고하세요.

---

## 3. 문맥 관리 및 개인 메모리 (Context Strategy, Hybrid Retrieval & Personal Memory)

### 배경 / 문맥 메모리 전략 (Context Strategy)
연결 모드에 따라 다음 문맥 유지 방식 중 선택할 수 있습니다.
- **FTS5 + Vector (하이브리드 검색):** 키워드 기반 FTS5와 로컬 임베딩 기반 Vector 유사도 검색을 결합해 방대한 장기 기억에서 관련 맥락을 빠르게 인출합니다. **ONNX Reranker** 자산을 설치하면 검색 결과 재정렬 정확도가 높아집니다.
- **Stateful:** LM Studio stateful 대화 상태를 유지합니다. 아래 임계치를 초과하면 자동으로 대화를 요약·압축합니다.
  - `Stateful 턴 제한` (기본값: `8`)
  - `Stateful 글자수 예산` (기본값: `32000`)
  - `Stateful 토큰 예산` (기본값: `30000`)
- **단순 히스토리:** 최근 대화 상자 개수(`대화 기억 횟수`, 기본값 `10`)만큼 그대로 전달합니다.
- **비활성화:** 이전 대화 문맥을 주입하지 않습니다.

### 개인 메모리 (Personal Memory)
- **유저 프로필 및 장기 기억:** 이름, 호칭, 선호도, 중요 사실을 기억해 맞춤형 답변을 제공합니다.
- **지능형 망각 및 보존 정책:** 점수 평가 기반 망각 시스템과 계정별 메모리 보존 기간(`Core Days`, `Working Days`, `Ephemeral Days` — `0`은 자동 삭제 비활성화)을 지원합니다.
- **주의사항:** 개인 메모리 데이터는 로컬 디스크에 암호화되지 않은 상태로 저장됩니다. 설정에서 메모리 파일 열기 또는 초기화(복구 불가)를 수행할 수 있습니다.

---

## 4. 앱 내부 도구 및 스킬 시스템 (In-Process App Tools & Skills)

DKST LLM Chat Server는 모델 공급자에 도구 실행을 위임하지 않습니다. **LM Studio의 `mcp.json` 등록이나 외부 MCP 서버 없이** 모든 도구가 앱 프로세스 내부에서 직접 실행되며, LM Studio·OpenAI 호환·Anthropic·oMLX 모두 동일한 도구 카탈로그와 사용자별 권한 정책을 사용합니다.

### 주요 내장 도구 목록 (Built-in Tools)
- **웹 및 정보 검색:** `search_web`, `search_web_multi`, `read_web_page`(전용 Chromium 사용 가능), `read_buffered_source`, `naver_search`, `namu_wiki`, `read_help`, `get_current_time`, `get_current_location`(일회성 위치 전달 지원)
- **메모리·대화·전사문:** `search_memory`, `read_memory`, `read_memory_context`, `delete_memory`, `save_user_fact`, `delete_user_fact`, `read_session_turn`, `search_transcripts`, `read_transcripts`
- **시스템 및 미디어:** `execute_command`(OS별 제한·금지 명령어/디렉터리 정책 적용), `attach_image`(채팅 응답에 이미지 첨부), `show_file_in_chat`(로컬 이미지·마크다운·텍스트·코드 파일을 호스트 앱 대신 채팅창에 직접 표시)
- **타이머 및 예약:** `create_timer`, `list_timers`, `update_timer`, `delete_timer`
- **스킬 관리:** `list_skills`, `read_skill`, `create_user_skill`
- **Google 연동 (읽기 전용):** `gmail_search`, `gmail_read`, `google_drive_search`, `google_drive_read`, `google_calendar_list`, `google_calendar_search`, `google_calendar_read`
- **Even Web Gateway 연동:** `even_web_list_sites`, `even_web_list_articles`, `even_web_search_articles`, `even_web_get_article`, `even_web_mark_read`, `even_web_refresh_site`

### macOS 컴퓨터 제어 (Computer Use — macOS 전용)
- 서버 Mac의 실제 데스크톱 화면을 관찰하고 제어하는 도구입니다 (`computer_observe`, `computer_list_apps`, `computer_launch_app`, `computer_switch_app`, `computer_click`, `computer_type`, `computer_key`, `computer_scroll` 등).
- **필수 조건:** macOS 서버, 시스템 설정 → 개인정보 보호 및 보안에서 Gateway 앱의 **화면 기록** 및 **손쉬운 사용** 권한 허용, 계정 편집에서 **컴퓨터 제어 (macOS)** 권한 활성화, 화면 이미지를 이해하고 도구를 호출할 수 있는 비전 모델 사용.
- **안전 장치 및 UI:** 조작 대상은 클라이언트가 아닌 **서버 Mac**입니다. 단계별 작업 진행 카드와 실시간 미리보기가 표시되며, 중요한 조작이나 위험 작업 전에는 **사용자 확인(Human-in-the-Loop)** 승인 절차를 거칩니다.

### 스킬 시스템 (Skills)
- 입력창 우측의 **스킬 선택(퍼즐 아이콘)**을 눌러 원하는 스킬을 선택한 뒤 메시지를 입력할 수 있습니다.
- 기본 스킬은 `skills/builtin`(읽기 전용)에, 사용자 스킬은 `skills/user/<스킬이름>/SKILL.md`에 저장합니다 (자산 관리자의 **스킬 폴더 열기**로 바로 접근 가능).
- 스킬은 모델에게 작업 절차·지침을 제공하지만, 계정에서 차단된 도구 권한이나 시스템 접근 권한을 우회하지는 않습니다.

---

## 5. 음성 합성 TTS (Text-To-Speech Engines)

채팅 설정의 **TTS 엔진** 섹션에서 다양한 로컬·온디바이스·OS 음성 합성 엔진을 선택할 수 있습니다.

### 지원 TTS 엔진
- **Supertonic 3 (서버):** 서버 CPU에서 멀티스레드로 고품질 음성을 실시간 스트리밍 합성합니다.
- **Supertonic 3 MLX (서버):** Apple Silicon Mac 서버에서 MLX로 가속 실행합니다.
- **Supertonic 3 (온디바이스):** 브라우저에서 로컬로 직접 음성을 합성합니다.
- **Libra-TTS (서버):** 화자(`Libra-TTS 목소리`), 발화 스타일/감정(`Libra-TTS 스타일`), 빠르기(`느리게`/`보통`/`빠르게`)를 조절할 수 있습니다.
- **Phonon 40M (서버 · CPU):** 서버 CPU에서 경량 고품질 음성을 합성합니다.
- **Phonon 40M (온디바이스 · GPU/CPU):** 브라우저에서 직접 실행하며 실행 장치를 `자동 (WebGPU 우선)`, `GPU (WebGPU)`, `CPU (WASM)` 중 선택할 수 있습니다.
- **OS TTS:** 운영체제 기본 음성(목소리, 속도, 음조 조절).

### 주요 TTS 옵션 및 자산 관리
- **재생 옵션:** `TTS 활성화`, `자동 재생`, `음성 입력 시 자동 재생`(마이크로 보낸 메시지에 별도 적용).
- **세부 튜닝:** `합성 속도`(기본 `0.9`, 범위 `0.7~2.0`), `TTS 언어`, `스마트 청킹`(문단 분할 기준, 추천 `300`), `추론 단계(Steps)`(기본 `5`), `CPU 스레드`(기본 `4`), `오디오 형식`(`WAV` / `MP3`).
  - **모바일 팁:** 모바일에서 화면이 꺼진 상태에서도 끊김 없이 재생하려면 **WAV 형식**을 권장합니다.
- **자산 관리자 연동:** 로컬 TTS·임베딩·리랭커는 서버 **자산 관리자(Asset Manager)**에서 설치되어 있으면 자동 활성화되며, 미사용 시 자동 메모리 해제(기본 `5분`, `0분`은 끄기)를 지원합니다 (`AdditionalAssets.md` 참고).

---

## 6. 음성 입력 STT 및 호출어 인식 KWS (Voice Input, STT & KWS)

채팅 설정의 **음성 입력** 섹션에서 음성 인식 방식을 설정합니다. 마이크 입력은 `HTTPS` 또는 `localhost` 보안 컨텍스트에서만 동작합니다.

### 지원 STT 방식
- **브라우저 음성 인식:** 브라우저 내장 Web Speech API 사용.
- **서버 Whisper (로컬 STT):** 서버 자산 관리자에서 Whisper 모델 설치 후 사용.
- **서버 Qwen3-ASR (Apple Silicon):** Apple Silicon Mac 서버 전용 MLX 로컬 STT.
- **서버 Cohere Transcribe 2.0 Nano (450M)** / **Cohere Transcribe 2.0 (2B):** 고품질 로컬 전사 모델. **Cohere 전사 모드**로 `깔끔하게 (Clean · 필러/반복 제거)` 또는 `발화 그대로 (Verbatim)` 선택 가능.

### 편의 기능 및 전사문 (Transcripts)
- **STT 오디오 전송 압축:** 서버 STT 사용 시 `무압축 (PCM16)` 또는 `압축 (IMA-ADPCM · 데이터 약 1/4)` 선택 가능(모바일 데이터 절감).
- **연속 듣기 (Continuous Listening):** 발화 종료 시 자동 전송하고, 답변 및 TTS 재생 완료 후 자동으로 다시 듣습니다. 마이크 버튼을 다시 누르면 종료됩니다.
- **마이크 배치:** `표시 안 함`, `왼쪽 사이드`, `오른쪽 사이드`, `하단 중앙`, `입력창 내부` 중 선택.
- **호출어 인식 (KWS):** 오프라인 Sherpa-ONNX 기반 다국어 호출어 감지를 지원합니다.
- **전사문 저장 및 조회:** 녹음·안경 전사 기록은 날짜별로 자동 보관되며, 라이브러리 → **전사문** 탭에서 검색·복사·삭제하거나 `search_transcripts`/`read_transcripts` 도구로 AI에게 조회를 요청할 수 있습니다.

---

## 7. 타이머, 예약 실행 및 웹 푸시 알림 (Timers & Web Push Notifications)

- **예약 타이머:** 채팅에서 자연어로 알림·작업을 예약(`create_timer`, `list_timers`, `update_timer`, `delete_timer`)하거나, 서버 앱의 계정 편집 → **일정 관리자(Schedule Manager)**에서 직접 관리할 수 있습니다.
- **선제적 응답 및 웹 푸시:** 예약된 시각에 타이머가 발동하면 LLM이 먼저 메시지를 생성하고, 웹 푸시 알림이 켜진 기기로 **웹 푸시 알림**을 보냅니다.
- **알림 설정:** 웹 채팅 설정 → **알림 (웹 푸시)** 섹션에서 활성화하고 **테스트 알림 보내기**로 정상 수신을 확인할 수 있습니다.

---

## 8. 외부 연동 및 스마트글래스 (Integrations: Google, Even G2, Even Web Gateway, OpenClaw)

- **Google 연동:** 서버 앱의 계정 편집에서 Google 계정을 연결하면 읽기 전용으로 **Gmail, Google Drive, Google Calendar** 검색·조회 도구를 사용할 수 있습니다.
- **Even Realities G2 플러그인 (`dkst-ai-gateway.ehpk`):** 휴대폰 Even Realities 앱에서 실행해 G2 스마트글래스의 HUD 화면·마이크·터치 입력을 게이트웨이와 연동합니다.
  - AI 채팅(공통 게이트웨이 도구·기억·Google 연동 공유, 안경용 간결 답변), 실시간 번역(LLM/Apple/Chrome), 자동 AI 힌트, 호출어·탭/홀드-투-톡(Hold-to-Talk), 전송 전 확인 모드, 스크롤 단위 설정 등을 지원합니다.
- **OpenClaw 연결:** 계정 편집 → `openclaw connection`에서 대상 모델을 고르고 전용 토큰을 발급받아 Even 등에서 `/v1/chat/completions`로 연결합니다 (`LMStdio_Endpoint.md` 참고).
- **Even Web Gateway:** 계정 편집에서 DKST Even Web Gateway를 연결하면 등록된 사이트 및 스마트 컬렉션의 기사를 목록 조회·검색·본문 읽기·읽음 표시·새로고침할 수 있습니다.

---

## 9. 웹 채팅 UI 및 편의 기능 (Web Chat UI/UX Guide)

### 상단 헤더 (Header)
- **좌측:**
  - **라이브러리 버튼(책장 아이콘):** `저장된 대화` 탭(자동 제목 생성·수정·검색)과 `전사문` 탭(날짜별 STT/안경 전사 기록) 전환.
  - **모델 선택 버튼:** 현재 모델 확인, 다른 모델로 전환, 로드 상태 확인 및 언로드.
- **우측:**
  - **글자 크기 조절 (`-`, `+`)**
  - **테마 빠른 전환:** 자동(시스템) / 다크 / 라이트 전환.
  - **대화 내보내기 (Export Chat):** 현재 대화를 **Markdown(`.md`)**, **PNG**, **JPEG**, **WebP**로 복사하거나 다운로드합니다. 상단 헤더(모델명·날짜) 포함, 생각 과정(추론) 포함, 이미지 테마(현재/라이트/다크), 해상도(`1x`/`2x`)를 선택할 수 있으며 긴 대화는 메시지가 잘리지 않게 여러 이미지로 자동 분할됩니다.
  - **대화 기록 삭제 (휴지통 아이콘)** 및 **설정 (⚙️)**.

### 채팅 본문 및 입력창 (Chat Body & Composer)
- **파일·이미지 첨부:** 첨부 버튼 또는 화면 드래그 앤 드롭으로 한 번에 최대 **5개**의 파일 첨부 가능 (이미지, 텍스트, 소스 코드, **PDF**, **DOCX** 내용 자동 추출).
- **렌더링 기능:** 마크다운 렌더링 모드(`빠른 렌더링` / `약간 지연된 렌더링` / `완료 후 렌더링`), 코드 블록 복사·줄바꿈, LaTeX 수식(KaTeX/MathJax), **Mermaid 다이어그램 전체 화면 확대 보기**.
- **응답 카드:**
  - **Reasoning 카드:** 추론 모델의 생각 과정과 소요 시간을 컴팩트하게 표시(`Hide <think>`로 숨김 가능).
  - **도구 카드 및 출처:** 도구 실행 내역, 웹 검색 횟수 및 출처(Sources) 요약 표시. `도구 실행 중 중간 메시지 유지` 옵션으로 도구 호출 전 안내 문구 유지 여부 선택 가능.
  - **하단 액션 버튼:** `대화 저장`, `복사`, `말하기(TTS)` 등.
- **외형 및 모바일 편의:** 사용자 말풍선 그라데이션 테마, 스트리밍 중 자동 스크롤 / 자동 스크롤 안 함, 모바일 소프트웨어 키보드 자동 내림, 진동(햅틱) 피드백.

---

## 10. 계정 관리 및 보안 설정 (Account Management & Security)

서버 데스크톱 앱 → **계정 관리(Account Management)** → **계정 편집(Edit Account)**에서 계정별로 세밀하게 제어할 수 있습니다.
- **기본 정보:** 비밀번호 변경, 관리자 역할(Admin Role) 부여.
- **엔드포인트별 개인 API 키:** 비워두면 서버 기본 키 사용.
- **외부 연동 및 일정:** OpenClaw 연결, Google 연동, Even Web Gateway, 일정 관리자(타이머).
- **메모리 보존:** Core / Working / Ephemeral 보존 일수 설정 (`0` = 자동 삭제 끔).
- **보안 제한:** `execute_command`에서 차단할 **금지 명령어(Disallowed Commands)** 및 **금지 디렉터리(Disallowed Directories)** 지정.
- **앱 도구 권한:** 체크박스로 계정별 도구 사용 가능 여부(컴퓨터 제어 포함)를 개별 제어. 도구 실행 권한 오류가 발생하면 관리자에게 계정 편집의 앱 도구 권한 확인을 안내하세요.

---

## 11. 권장 모델 및 문제 해결 (Recommended Models & Troubleshooting)

### 권장 모델 가이드 (Recommended Models)
- **경량 / 보조 모델 (빠른 응답·제목 생성용):** `Qwen3.5 4B`, `Gemma 4 2B` 등
- **고성능 / 추론·도구 활용 모델:** `Qwen3.5 35B A3B`, `Gemma 4 26B A4B` 등 (단, 일부 중간 규모 모델 예: `Gemma 4 E4B`는 복잡한 도구 호출 시 불안정할 수 있음)
- **특수 기능 요구사항:** 이미지 분석 및 macOS 컴퓨터 제어에는 **비전(Vision) 지원 모델**이 필요하며, macOS 컴퓨터 제어는 구조화 출력(`json_schema`)과 도구 호출을 함께 지원하는 모델이 권장됩니다.

### 자주 발생하는 문제 해결 (Troubleshooting)
1. **도구 호출(Tool Call) 실패:**
   - 연결한 LLM 런타임(예: LM Studio)에서 **컨텍스트 길이(Context Length)**를 충분히 늘리고 tool-use 지원 모델을 사용하세요. 웹 검색·페이지 읽기처럼 결과가 긴 도구는 더 큰 컨텍스트가 필요합니다.
2. **응답 반복 또는 예기치 않은 중단:**
   - 컨텍스트 길이가 부족해 이전 문맥이 잘릴 때 주로 발생합니다. LLM 런타임의 컨텍스트 길이를 늘리거나 **문맥 초기화(Clear Context)**를 실행하세요. LM Studio 모드에서는 반복 감지 시 가중치를 조정해 자동 재시도합니다.
3. **LM Studio 인증 실패 (`error.authFailed`):**
   - LM Studio → `Developer` → `Server Settings`에서 `Require Authentication`을 끄거나, 발급한 API 토큰을 DKST LLM Chat Server의 엔드포인트/계정 API 키 설정에 입력하세요.
4. **대화 문맥 길이 초과 (`error.contextExceeded`):**
   - **문맥 초기화** 버튼으로 활성 문맥을 정리하세요.
5. **이미지 인식 불가 (`error.visionNotSupported`):**
   - 현재 모델이 비전을 지원하지 않습니다. 비전(Vision) 지원 모델로 전환하세요.
6. **STT / TTS / 임베딩 모델 오류:**
   - 서버 데스크톱 앱의 **자산 관리자(Asset Manager)**에서 해당 모델과 런타임이 `준비됨` 상태인지 확인하세요.
   - `Qwen3-ASR`과 `Supertonic 3 MLX`는 **Apple Silicon Mac** 서버에서만 지원됩니다.
   - 브라우저 마이크가 작동하지 않으면 접속 주소가 `HTTPS` 또는 `localhost`인지 확인하세요.

---

## 12. 주요 UI 명칭 빠른 참조 (Official UI Terminology Reference)

어시스턴트가 화면 메뉴나 설정 항목을 안내할 때 사용하는 공식 한국어/영어 명칭입니다.

| 구분 | 한국어 명칭 | 영어 명칭 (English) |
| :--- | :--- | :--- |
| **서버 관리** | 자산 관리자 / LLM 엔드포인트 관리 / 계정 관리 / 일정 관리자 | Asset Manager / LLM Endpoints / Account Management / Schedule Manager |
| **설정 섹션** | LLM 설정 / 채팅 외형 / 음성 입력 / TTS 엔진 / 임베딩 검색 / 알림 (웹 푸시) / 고급 설정 | LLM Settings / Chat Appearance / Voice Input / TTS Engine / Embedding Search / Notifications (Web Push) / Advanced |
| **연결 모드** | OpenAI 호환 / LM Studio / Anthropic (Claude API) / oMLX (macOS) | OpenAI Compatible / LM Studio / Anthropic (Claude API) / oMLX (macOS) |
| **문맥 전략** | FTS5 + Vector / Stateful / 단순 히스토리 / 비활성화 | FTS5 + Vector / Stateful / Simple History / Disabled |
| **채팅 액션** | 저장된 대화 / 전사문 / 대화 내보내기 / 대화 저장 / 대화 기록 삭제 / 문맥 초기화 / 답변 중단 | Saved Turns / Transcripts / Export Chat / Save Turn / Clear Chat / Clear Context / Stop Generation |
| **STT 방식** | 브라우저 음성 인식 / 서버 Whisper / 서버 Qwen3-ASR / 서버 Cohere Transcribe 2.0 (Nano · 2B) | Browser Speech Recognition / Server Whisper / Server Qwen3-ASR / Server Cohere Transcribe 2.0 (Nano · 2B) |
| **TTS 엔진** | Supertonic 3 (서버 · MLX · 온디바이스) / Libra-TTS (서버) / Phonon 40M (서버 · 온디바이스) / OS TTS | Supertonic 3 (Server · MLX · On-device) / Libra-TTS (Server) / Phonon 40M (Server · On-device) / OS TTS |
| **상태 표시** | 생각 중... / 답변 준비 중 / 입력 읽는 중 / 작업 중 / 모델 로드 중 / 프롬프트 처리 중 | Thinking... / Preparing answer / Reading input / Working / Loading model / Processing prompt |

---

## 13. DINKI'ssTyle의 다른 프로젝트 목록 (Other Projects by DINKI'ssTyle)

- **DKST Terminal AI:** Local LLM(특히 LM Studio)에 최적화된 터미널 어시스턴트. 자연어로 터미널을 제어합니다. — https://github.com/DINKIssTyle/DINKIssTyle-Local-LLM-Terminal-Assistant
- **DKST Markdown Browser:** 하이퍼링크 마크다운 문서 전용 브라우저. — https://github.com/DINKIssTyle/DINKIssTyle-Markdown-Browser
- **DKST Translator AI:** 일관된 문체와 문맥 유지를 위한 로컬 LLM 번역 워크스페이스. — https://github.com/DINKIssTyle/DINKIssTyle-Translator-AI
- **DKST Photo Tagger AI:** 로컬 LLM으로 이미지를 분석해 표준 XMP/IPTC 메타데이터를 자동 기록하는 사진 관리 도구. — https://github.com/DINKIssTyle/DINKIssTyle-Local-LLM-Photo-Tagger
- **DKST Name Tag Maker:** CSV 또는 스프레드시트 데이터로 명찰·라벨을 대량 디자인 및 생성하는 데스크톱 앱. — https://github.com/DINKIssTyle/DINKIssTyle-Name-Tag-Maker
- **DINKIssTyle-py-utils:** 일상 워크플로우를 위한 소형 Python 유틸리티 모음. — https://github.com/DINKIssTyle/DINKIssTyle-py-utils
- **DINKIssTyle Chrome Extensions:** 실용적인 Chrome 확장 프로그램 모음. — https://github.com/DINKIssTyle/DINKIssTyle-Chrome-Extensions
- **PyQuickRun & PyQuickBox:** Windows, macOS, Linux에서 Python(`.py`) 스크립트를 간편하게 실행·정리하는 경량 도구. — https://github.com/DINKIssTyle/PyQuickRun
- **Baro - 경로 빠른 접근 인디케이터:** 우분투 시스템 트레이에서 자주 쓰는 폴더에 빠르게 접근하는 앱. — https://github.com/DINKIssTyle/DINKIssTyle-Baro-Ubuntu
- **DKST RetroProxy:** 최신 웹사이트를 구형 브라우저(Netscape Navigator, IE 3~5 등)에서도 볼 수 있게 변환하는 프록시 서버. — https://github.com/DINKIssTyle/DINKIssTyle-RetroProxy
- **macOS용 DKST 한글입력기:** https://github.com/DINKIssTyle/DINKIssTyle-IME-macOS
- **우분투용 DKST 한글입력기:** https://github.com/DINKIssTyle/DINKIssTyle-IME-Ubuntu
- **Clean Slate:** macOS에서 깔끔한 스크린샷·집중 작업을 위해 데스크톱 아이콘과 배경을 단색으로 가려주는 Swift 유틸리티. — https://github.com/DINKIssTyle/DINKIssTyle-Clean-Slate-macOS
- **ComfyUI-DINKIssTyle:** Qwen-Image, Z-Image Turbo, Flux, WAN 워크플로우용 커스텀 ComfyUI 노드 모음. — https://github.com/DINKIssTyle/ComfyUI-DINKIssTyle
