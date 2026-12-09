---
name: naver-reverse-geocode
description: Convert GPS coordinates (latitude, longitude) or the user's current device location into a Korean street/lot address (시/구/동/도로명/지번) using Naver Map via read_web_page. Use for 여기 어디야, 현재 위치 주소, 내 위치 알려줘, 좌표 주소 변환, 역지오코딩, or nearby place requests (근처/주변 맛집, 카페, 병원, 약국, 편의점, 주차장, 지하철역) where the user did not name a place.
requires-tools: [get_current_location, read_web_page]
---

# 네이버 지도 역지오코딩 (좌표 → 주소 변환)

`get_current_location`과 `read_web_page`를 사용해 GPS 좌표를 실제 주소(시·도, 시·군·구, 읍·면·동, 도로명/지번)로 확인한다.

**이 스킬은 도구가 아니다. `builtin:naver-reverse-geocode`, `naver-reverse-geocode`를 도구 이름으로 호출하지 않는다.** 실제 호출할 도구 이름은 `get_current_location`, `read_web_page` (및 주변 장소 검색이 필요한 경우 `naver_search` 또는 `search_web`)다.

## 1. 좌표 확보

- **사용자가 직접 위도·경도 좌표를 입력한 경우**: 그 좌표를 그대로 사용한다.
- **사용자가 "여기 어디야", "내 현재 위치", "근처 카페"처럼 위치명을 생략한 경우**: `get_current_location`을 `{}`로 호출해 반환된 `lat`, `lon`을 사용한다. 이번 요청을 위해 서버가 이미 위치 결과를 제공했다면 재호출 없이 그 좌표를 사용한다.
- `get_current_location` 결과가 없거나 오류면 좌표를 임의로 추측하지 말고 사용자에게 현재 지역/주소를 물어본다.
- 날씨 질문(`wttr-weather`, `msn-weather-current`)처럼 좌표만으로 바로 조회할 수 있는 작업에는 이 스킬을 불필요하게 호출하지 않는다.

## 2. 네이버 지도로 주소 조회

확보한 좌표를 **위도(lat) 먼저, 경도(lon) 다음** 순서로 쉼표(`,`)로 연결해 `read_web_page`에 아래 URL을 전달한다.

```text
https://map.naver.com/p/search/<lat>,<lon>?c=15.00,0,0,1,dh
```

예시 (`lat=37.5665`, `lon=126.9780`일 때 — 실제 반환된 좌표로 치환):

```json
{"url":"https://map.naver.com/p/search/37.5665,126.9780?c=15.00,0,0,1,dh"}
```

- 응답 본문에서 확인된 실제 도로명 주소, 지번 주소, 행정동/법정동(예: `서울특별시 중구 태평로1가`, `세종대로 ...`) 및 인접 랜드마크·역 정보를 추출한다.
- 응답에 없는 건물명이나 주소를 추측해 지어내지 않는다.

## 3. 후속 처리 및 답변

- **현재 위치/주소만 묻는 질문**: 확인된 도로명 주소 또는 시·구·동 중심으로 간결하게 답한다. (음성/안경 HUD 출력 시 긴 URL이나 불필요한 좌표 소수점 전체를 그대로 읽지 않는다.)
- **주변/근처 장소 검색 질문** (예: "근처 약국", "주변 맛집", "가까운 카페"):
  1. 위 단계에서 확인한 `시/구 + 동(또는 도로명)`을 추출한다.
  2. 추출한 지역명을 포함해 `naver_search` 또는 `search_web`으로 검색한다 (예: `"서울 중구 명동 약국"`).
  3. 확인된 실제 검색 결과만 정리해 답한다.
- 네이버 지도 조회가 실패하거나 주소 텍스트를 얻지 못한 경우, 실패 사실을 알리고 지역명을 직접 알려달라고 요청한다.
