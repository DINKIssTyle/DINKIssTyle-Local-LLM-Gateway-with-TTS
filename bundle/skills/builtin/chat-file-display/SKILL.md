---
name: chat-file-display
description: Display local files that can be rendered in chat (images, SVG, markdown, text, code, JSON, YAML, CSV, HTML, logs) directly inside the chat window using show_file_in_chat or attach_image, instead of opening them with desktop apps on the gateway host computer. Use for requests like 파일 보여줘, 이미지 띄워줘, 사진 열어줘, 문서 표시해줘, show/open/preview a local file.
requires-tools: [show_file_in_chat]
triggers: [파일, 이미지, 사진, 그림, 문서, 텍스트, 코드, 로그, 마크다운, 띄워, 보여줘, 열어줘, 표시, 채팅창, png, jpg, jpeg, gif, webp, svg, md, txt, json, csv, yaml, log, show, view, preview, display, file, image, photo]
---

# Chat File Display

사용자가 게이트웨이 호스트 컴퓨터의 로컬 파일을 **보여줘 / 띄워줘 / 열어줘 / 확인해줘**라고 요청하면, 채팅창에 표시할 수 있는 파일은 **항상 채팅창에 직접 표시**한다. 호스트 컴퓨터의 데스크톱 앱으로 띄우지 않는다.

## 핵심 규칙

1. **호스트 앱 실행 금지 (기본값)**:
   - 사용자가 "맥 화면에서 미리보기 앱으로 열어줘", "컴퓨터 앱으로 실행해줘"처럼 **명시적으로 호스트 컴퓨터의 GUI 앱 실행을 요청한 경우**가 아니라면, 절대 `execute_command`의 `open`, `xdg-open`, `start`, `qlmanage` 등이나 `computer_launch_app`으로 파일을 띄우지 않는다.
2. **채팅창 직접 표시 우선**:
   - 이미지(`png`, `jpg`, `jpeg`, `webp`, `gif`, `svg`)와 채팅창에 표시 가능한 텍스트·마크다운·코드·데이터 파일(`md`, `txt`, `json`, `yaml`, `csv`, `html`, `log`, 소스코드 등)은 `show_file_in_chat`을 호출해 채팅창에 직접 표시한다.
   - 웹 이미지 URL을 채팅창에 표시할 때는 `attach_image`를 사용한다.
3. **경로 탐색이 먼저 필요한 경우**:
   - 파일 경로가 모호하거나 이름만 주어진 경우(예: "바탕화면의 image.jpg"), 먼저 `execute_command`의 읽기 전용 명령(`ls`, `find` 등)으로 실제 경로만 확인한 뒤 바로 `show_file_in_chat`을 호출한다.
4. **채팅창에 표시할 수 없는 바이너리 파일**:
   - PDF, Office 문서(`docx`, `xlsx`, `pptx`, `hwp`), 압축 파일(`zip`), 동영상/오디오(`mp4`, `mov`, `mp3`), 실행 파일 등 채팅창에 직접 렌더링할 수 없는 형식은 호스트 앱으로 임의로 열지 않는다.
   - 채팅창에 직접 표시할 수 없는 형식임을 안내하고, 텍스트 추출·요약이 필요한지 또는 호스트 컴퓨터 앱으로 열기를 원하는지 사용자에게 물어본다.
5. **응답 형식**:
   - `show_file_in_chat` / `attach_image`가 반환한 마크다운 이미지 링크(`![...](/api/chat-media/...)`)나 파일 본문을 최종 답변에 그대로 포함해 사용자가 채팅창에서 즉시 볼 수 있게 한다.
