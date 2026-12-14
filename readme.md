<!--
Created by DINKIssTyle on 2026.
Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
-->

<p align="center">
  <img src="manual/imgs/appicon.png" alt="icon" width="256px">
</p>

# DKST LLM Chat Server

<p align="center">
  <img src="manual/imgs/highlight.png" alt="overview" width="100%">
</p>

DKST LLM Chat Server는 강력한 지능형 기능을 결합한 차세대 로컬 LLM 웹 인터페이스입니다. LM Studio, OpenAI 호환 API 등 다양한 모델 공급자와 앱 내부 도구 런타임, Supertonic 고품질 TTS를 통합해 탁월한 개인 비서 경험을 제공합니다.

특히 **FTS5와 Vector** 기반의 하이브리드 검색은 방대한 장기 기억을 초고속으로 인출하여 프리필(Pre-fill) 속도를 혁신적으로 단축합니다. 여기에 **유저 프로필 기억** 기능으로 개인화된 맞춤형 답변을 제공하며, 점수 평가 기반의 **지능형 망각 시스템**을 통해 불필요한 정보는 걸러내고 핵심적인 기억만을 유지함으로써 개인 비서로써의 품질을 높였습니다.

## 주요 기능 (Key Features)

### 1. 초고속 하이브리드 기억 인출 (Hybrid Memory Retrieval)
*   **FTS5 (Full-Text Search)**: 키워드 매칭을 통한 정확하고 빠른 정보 검색.
*   **Vector Search**: 의미 기반의 유사도 검색으로 맥락에 맞는 정보 탐색.
*   **FTS5 + Vector**: 두 방식의 장점을 결합한 하이브리드 검색으로 방대한 데이터에서도 초고속 기억 인출 구현.

### 2. 유저 프로필 및 기억 시스템 (User Profile & Memory)
*   **유저 프로필**: 이름, 직업, 선호도 등 사용자의 기본 정보를 기억하여 개인화된 답변 제공.
*   **장기 기억**: 대화 중 언급된 중요한 정보들을 자동으로 저장하고 필요 시 검색하여 활용.
*   **지능형 망각**: 점수 평가 기반의 망각 시스템으로 불필요한 정보는 걸러내고 핵심 기억만 유지.

### 3. 고성능 TTS (Supertonic2)
*   **CPU 최적화**: 멀티스레딩 기술로 CPU 환경에서도 고품질 음성 합성.
*   **자연스러운 발음**: 한국어 발음 사전을 통한 정확하고 자연스러운 억양.
*   **실시간 스트리밍**: 음성 합성을 실시간으로 스트리밍하여 지연 없는 대화 경험.

### 4. 공급자 독립 앱 도구
*   **앱 내부 실행**: LM Studio의 `mcp.json` 등록 없이 웹 검색, 메모리 및 시스템 도구를 실행합니다.
*   **공통 도구 카탈로그**: LM Studio와 OpenAI 호환 공급자가 동일한 사용자별 도구 권한을 사용합니다.
*   **웹 검색**: 실시간 웹 정보 검색.
*   **멀티모달 비전**: 이미지 업로드 및 분석 지원 (LM Studio Vision 모델 연동).
*   **개발자 문서**: 새 도구 등록과 공급자 어댑터 구조는 [TOOL_RUNTIME.md](TOOL_RUNTIME.md)를 참고하세요.

## 설치 및 빌드 (Installation & Build)

웹·메일·문서·일정 등 다단계 조회에는 [확정된 후속 판단 재사용](manual/WORKFLOW_REUSE.md)이 기본 적용됩니다. `DKST_HARNESSMM_READS=0`으로 끌 수 있습니다. 타이머 변경은 [타이머 실행 및 평가 안내](manual/HARNESSMM_TIMERS.md)에 따라 `DKST_HARNESSMM_TIMERS=1`로 별도 활성화합니다.

### 전제 조건
*   [Go](https://go.dev/) 1.18 이상
*   [Node.js](https://nodejs.org/) (npm)
*   Wails CLI 도구 설치: `go install github.com/wailsapp/wails/v2/cmd/wails@latest`

### 개발 모드 실행
**Wails dev**

### 빌드 방법
**macOS:** `./build-macOS.sh` | **Windows:** `build-Windows.bat` | **Linux:** `./build-Linux.sh`

## 사용법 (Usage)

1.  앱 실행 후 **Start Server**를 클릭합니다.
    *   **챗봇 접속 (UI)**: `https://localhost:8080`
    *   **HTTP API 연결**: `http://localhost:8081`
2.  **Settings**에서 연동할 로컬 LLM 주소를 입력합니다 (예: `http://localhost:1234`).
3.  저장 폴더 구조는 공통으로 다음처럼 사용합니다.
    *   인증서는 `cert/`
    *   SQLite 메모리 데이터베이스는 `memory/memory.db`
    *   Supertonic 3 자산은 `assets/tts/supertonic3/`
    *   임베딩 모델은 `assets/embeddings/multilingual-e5-small/`
    *   ONNX Runtime은 `assets/runtime/onnxruntime/`
4.  채팅창에서 질문하거나, 이미지를 붙여넣어 비전 기능을 테스트하고, "내 생일은 1월 1일이야" 같이 말해 AI의 기억력을 확인해 보세요.

## 라이선스 (License)

Created by DINKIssTyle on 2026.
Copyright (C) 2026 DINKI'ssTyle. All rights reserved.

<div align="center"><br>
<a href="https://github.com/DINKIssTyle/DINKIssTyle-Markdown-Browser" target="_blank"><img src="https://github.com/DINKIssTyle/DINKIssTyle-Markdown-Browser/blob/main/DKST-Markdown.png?raw=true" width="150"></a><br>
</div>


### Even 플러그인 화면 개발

저장소 루트에서 다음 명령으로 폰 설정 화면의 개발 서버를 실행할 수 있습니다.

~~~sh
npm --prefix plugins/even-realities ci
npm run dev
~~~

기본 주소는 http://127.0.0.1:5173 이며, JS·HTML·CSS·아이콘 변경 시 새로고침됩니다. 게이트웨이 서버는 별도로 실행합니다. 옵션과 자세한 사용법은 [Even 플러그인 개발 안내](plugins/even-realities/README.md)를 참고하세요.
