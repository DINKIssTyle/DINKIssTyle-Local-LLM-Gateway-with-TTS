package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"dinkisstyle-chat/internal/chatharness"
	"dinkisstyle-chat/internal/computeruse"
)

type desktopRiskAssessment struct {
	Tier                int // 0=safe, 1=standard, 2=high-risk (requires HITL approval)
	Level               string
	Reason              string
	ActionSummary       string
	TakeoverRecommended bool
}

var highRiskLabelKeywords = []string{
	"전송", "보내기", "발송", "삭제", "제거", "지우기", "결제", "구매", "주문", "송금", "이체",
	"승인", "허용", "종료", "초기화", "포맷", "탈퇴", "해지",
	"send", "delete", "remove", "trash", "erase", "pay", "purchase", "checkout", "order",
	"transfer", "confirm", "submit", "allow", "authorize", "quit", "reset", "uninstall",
}

var highRiskApps = []string{
	"terminal", "iterm", "iterm2", "warp", "alacritty", "kitty",
	"system settings", "system preferences", "시스템 설정",
	"keychain access", "키체인 접근", "securityagent", "disk utility", "디스크 유틸리티",
}

var takeoverIndicators = []string{
	"password", "비밀번호", "암호", "passcode", "2fa", "otp", "인증 코드", "인증번호",
	"captcha", "로봇이 아닙니다", "securityagent", "touch id", "sign in", "로그인",
}

func assessDesktopActionRisk(tool string, args json.RawMessage, snap *computeruse.ObservationSnapshot, confirmAllWrites bool) desktopRiskAssessment {
	switch tool {
	case "computer_observe", "computer_ax_state", "computer_browser_dom", "computer_screenshot", "computer_list_apps", "computer_wait", "computer_hover", "computer_scroll":
		return desktopRiskAssessment{Tier: 0, Level: "safe"}
	}

	var req computeruse.Request
	_ = json.Unmarshal(args, &req)

	frontApp := ""
	var targetEl *computeruse.UIElement
	if snap != nil {
		frontApp = strings.ToLower(strings.TrimSpace(snap.Screen.Application))
		if req.ElementID != "" {
			for i := range snap.Screen.Elements {
				if snap.Screen.Elements[i].ID == req.ElementID {
					el := snap.Screen.Elements[i]
					targetEl = &el
					break
				}
			}
		} else if req.X != nil && req.Y != nil {
			for i := range snap.Screen.Elements {
				el := snap.Screen.Elements[i]
				if *req.X >= el.X && *req.X <= el.X+el.Width && *req.Y >= el.Y && *req.Y <= el.Y+el.Height {
					targetEl = &el
					break
				}
			}
		}
	}

	summary := formatDesktopActionSummary(tool, req, targetEl, frontApp)

	// 1. Sensitive password field or security dialog -> always Tier 2 + takeover recommended.
	if targetEl != nil && targetEl.Sensitive {
		return desktopRiskAssessment{
			Tier:                2,
			Level:               "high",
			Reason:              "비밀번호/보안 입력 필드 조작이 감지되었습니다. 직접 입력 후 계속하는 것을 권장합니다.",
			ActionSummary:       summary,
			TakeoverRecommended: true,
		}
	}
	if snap != nil {
		for _, el := range snap.Screen.Elements {
			if el.Focused && el.Sensitive && (tool == "computer_type" || tool == "computer_key") {
				return desktopRiskAssessment{
					Tier:                2,
					Level:               "high",
					Reason:              "현재 포커스가 비밀번호 입력란에 있어 자동 입력 전 사용자 승인이 필요합니다.",
					ActionSummary:       summary,
					TakeoverRecommended: true,
				}
			}
		}
	}
	for _, kw := range takeoverIndicators {
		if frontApp == "securityagent" || (targetEl != nil && strings.Contains(strings.ToLower(targetEl.Label+" "+targetEl.Value), kw) && (tool == "computer_type" || tool == "computer_click")) {
			if kw == "password" || kw == "비밀번호" || kw == "암호" || kw == "captcha" || kw == "로봇이 아닙니다" || kw == "2fa" || kw == "otp" || kw == "인증 코드" || kw == "인증번호" || kw == "touch id" || frontApp == "securityagent" {
				return desktopRiskAssessment{
					Tier:                2,
					Level:               "high",
					Reason:              "인증·비밀번호·보안 확인 UI가 감지되었습니다. 직접 조작 후 계속하거나 승인해 주세요.",
					ActionSummary:       summary,
					TakeoverRecommended: true,
				}
			}
		}
	}

	// 2. High-risk system or shell applications.
	for _, app := range highRiskApps {
		if frontApp != "" && strings.Contains(frontApp, app) && (tool == "computer_type" || tool == "computer_key" || tool == "computer_click") {
			return desktopRiskAssessment{
				Tier:          2,
				Level:         "high",
				Reason:        fmt.Sprintf("시스템·터미널 앱(%s)에 대한 조작은 실행 전 사용자 승인이 필요합니다.", snap.Screen.Application),
				ActionSummary: summary,
			}
		}
	}

	// 3. Destructive / external-effect button or menu labels.
	if tool == "computer_click" && targetEl != nil {
		combined := strings.ToLower(targetEl.Label + " " + targetEl.Value)
		for _, kw := range highRiskLabelKeywords {
			if strings.Contains(combined, kw) {
				return desktopRiskAssessment{
					Tier:          2,
					Level:         "high",
					Reason:        fmt.Sprintf("되돌리기 어렵거나 외부 영향이 있는 버튼(%q) 클릭 전 승인이 필요합니다.", strings.TrimSpace(targetEl.Label)),
					ActionSummary: summary,
				}
			}
		}
	}

	// 4. Destructive shortcuts.
	if tool == "computer_key" {
		hasCmd := slices.Contains(req.Modifiers, "command")
		if hasCmd && (req.Key == "q" || req.Key == "backspace" || req.Key == "delete" || req.Key == "enter") {
			return desktopRiskAssessment{
				Tier:          2,
				Level:         "high",
				Reason:        fmt.Sprintf("고위험 단축키(Command+%s) 실행 전 승인이 필요합니다.", strings.ToUpper(req.Key)),
				ActionSummary: summary,
			}
		}
	}

	// 5. Optional strict mode: require confirmation for all mutating inputs.
	if confirmAllWrites && (tool == "computer_click" || tool == "computer_type" || tool == "computer_key" || tool == "computer_drag" || tool == "computer_window") {
		return desktopRiskAssessment{
			Tier:          2,
			Level:         "medium",
			Reason:        "엄격 승인 모드가 활성화되어 모든 입력 조작 전 확인을 요청합니다.",
			ActionSummary: summary,
		}
	}

	return desktopRiskAssessment{Tier: 1, Level: "standard", ActionSummary: summary}
}

func formatDesktopActionSummary(tool string, req computeruse.Request, el *computeruse.UIElement, frontApp string) string {
	switch tool {
	case "computer_click":
		if el != nil && strings.TrimSpace(el.Label) != "" {
			return fmt.Sprintf("%s의 %q (%s) 클릭", nonEmptyApp(frontApp), el.Label, el.ID)
		}
		if req.ElementID != "" {
			return fmt.Sprintf("%s의 요소 %s 클릭", nonEmptyApp(frontApp), req.ElementID)
		}
		if req.X != nil && req.Y != nil {
			return fmt.Sprintf("%s 좌표 (%d, %d) 클릭", nonEmptyApp(frontApp), *req.X, *req.Y)
		}
	case "computer_type":
		preview := compactText(req.Text, 60)
		return fmt.Sprintf("%s에 텍스트 입력: %q", nonEmptyApp(frontApp), preview)
	case "computer_key":
		if len(req.Modifiers) > 0 {
			return fmt.Sprintf("%s에서 단축키 %s+%s 입력", nonEmptyApp(frontApp), strings.Join(req.Modifiers, "+"), req.Key)
		}
		return fmt.Sprintf("%s에서 키 %q 입력", nonEmptyApp(frontApp), req.Key)
	case "computer_drag":
		return fmt.Sprintf("%s에서 드래그 조작", nonEmptyApp(frontApp))
	case "computer_window":
		return fmt.Sprintf("%s 창 제어 (%s)", nonEmptyApp(frontApp), req.WindowAction)
	}
	return fmt.Sprintf("%s 실행", tool)
}

func nonEmptyApp(app string) string {
	if strings.TrimSpace(app) == "" {
		return "현재 앱"
	}
	return app
}

// ConfirmationDecision represents the user's HITL decision.
type ConfirmationDecision struct {
	Decision string `json:"decision"` // "approve", "deny", "takeover_done", "abort"
	Note     string `json:"note,omitempty"`
}

type pendingConfirmation struct {
	userID string
	ch     chan ConfirmationDecision
}

type desktopConfirmationHub struct {
	mu      sync.Mutex
	pending map[string]*pendingConfirmation
	cancels map[string]struct {
		userID string
		cancel context.CancelFunc
	}
}

var computerConfirmations = &desktopConfirmationHub{
	pending: map[string]*pendingConfirmation{},
	cancels: map[string]struct {
		userID string
		cancel context.CancelFunc
	}{},
}

func newConfirmationID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "cf-" + hex.EncodeToString(b[:])
}

func (h *desktopConfirmationHub) RegisterTask(requestID, userID string, cancel context.CancelFunc) func() {
	if strings.TrimSpace(requestID) == "" {
		return func() {}
	}
	h.mu.Lock()
	h.cancels[requestID] = struct {
		userID string
		cancel context.CancelFunc
	}{userID: strings.TrimSpace(userID), cancel: cancel}
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		delete(h.cancels, requestID)
		h.mu.Unlock()
	}
}

func (h *desktopConfirmationHub) AbortTask(userID, requestID string) bool {
	h.mu.Lock()
	entry, ok := h.cancels[strings.TrimSpace(requestID)]
	if ok && entry.userID != "" && strings.TrimSpace(userID) != entry.userID {
		h.mu.Unlock()
		return false
	}
	if ok {
		delete(h.cancels, strings.TrimSpace(requestID))
	}
	h.mu.Unlock()
	if ok && entry.cancel != nil {
		entry.cancel()
		return true
	}
	return false
}

func (h *desktopConfirmationHub) Wait(ctx context.Context, userID, confirmationID string) (ConfirmationDecision, error) {
	ch := make(chan ConfirmationDecision, 1)
	h.mu.Lock()
	h.pending[confirmationID] = &pendingConfirmation{userID: strings.TrimSpace(userID), ch: ch}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pending, confirmationID)
		h.mu.Unlock()
	}()

	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()
	select {
	case dec := <-ch:
		return dec, nil
	case <-ctx.Done():
		return ConfirmationDecision{Decision: "abort"}, ctx.Err()
	case <-timer.C:
		return ConfirmationDecision{Decision: "deny", Note: "승인 대기 시간이 초과되었습니다."}, nil
	}
}

func (h *desktopConfirmationHub) Resolve(userID, confirmationID string, dec ConfirmationDecision) error {
	h.mu.Lock()
	entry, ok := h.pending[strings.TrimSpace(confirmationID)]
	if !ok {
		h.mu.Unlock()
		return fmt.Errorf("pending confirmation not found or already resolved")
	}
	if entry.userID != "" && strings.TrimSpace(userID) != entry.userID {
		h.mu.Unlock()
		return fmt.Errorf("forbidden: confirmation belongs to another user")
	}
	delete(h.pending, strings.TrimSpace(confirmationID))
	h.mu.Unlock()
	select {
	case entry.ch <- dec:
	default:
	}
	return nil
}

func handleComputerConfirm() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		var body struct {
			ConfirmationID string `json:"confirmation_id"`
			Decision       string `json:"decision"`
			Note           string `json:"note"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		switch body.Decision {
		case "approve", "deny", "takeover_done", "abort":
		default:
			http.Error(w, "Invalid decision", http.StatusBadRequest)
			return
		}
		if err := computerConfirmations.Resolve(userID, body.ConfirmationID, ConfirmationDecision{
			Decision: body.Decision,
			Note:     body.Note,
		}); err != nil {
			status := http.StatusNotFound
			if strings.Contains(err.Error(), "forbidden") {
				status = http.StatusForbidden
			}
			http.Error(w, err.Error(), status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "decision": body.Decision})
	}
}

func handleComputerControl() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		userID := strings.TrimSpace(r.Header.Get("X-User-ID"))
		var body struct {
			RequestID string `json:"request_id"`
			Action    string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		if body.Action != "abort" {
			http.Error(w, "Unsupported control action", http.StatusBadRequest)
			return
		}
		aborted := computerConfirmations.AbortTask(userID, body.RequestID)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "aborted": aborted})
	}
}

func buildTargetPreviewURL(userID string, snap *computeruse.ObservationSnapshot, args json.RawMessage) string {
	if snap == nil || len(snap.RawPNG) == 0 || strings.TrimSpace(userID) == "" {
		return ""
	}
	var req computeruse.Request
	_ = json.Unmarshal(args, &req)
	var targetX, targetY *int
	var box *computeruse.UIElement
	if req.ElementID != "" {
		for i := range snap.Screen.Elements {
			if snap.Screen.Elements[i].ID == req.ElementID {
				el := snap.Screen.Elements[i]
				box = &el
				cx, cy := el.X+el.Width/2, el.Y+el.Height/2
				targetX, targetY = &cx, &cy
				break
			}
		}
	} else if req.X != nil && req.Y != nil {
		targetX, targetY = req.X, req.Y
	}
	pngBytes, err := computeruse.RenderTargetPreview(snap.RawPNG, targetX, targetY, box)
	if err != nil || len(pngBytes) == 0 {
		return ""
	}
	url, err := computerScreenshots.SavePNG(userID, pngBytes)
	if err != nil {
		return ""
	}
	return url
}

// suppress unused import warning if chatharness is referenced by helper
var _ = chatharness.DesktopConfirmation{}
