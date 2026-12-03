package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type kwsWSControlMessage struct {
	Type      string   `json:"type"`
	Token     string   `json:"token,omitempty"`
	Keywords  []string `json:"keywords,omitempty"`
	Score     float64  `json:"score,omitempty"`
	Threshold float64  `json:"threshold,omitempty"`
	Codec     string   `json:"codec,omitempty"`
	Model     string   `json:"model,omitempty"`
}

type kwsWSEvent struct {
	Type     string   `json:"type"`
	Code     string   `json:"code,omitempty"`
	Message  string   `json:"message,omitempty"`
	Keyword  string   `json:"keyword,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
	Codec    string   `json:"codec,omitempty"`
	Model    string   `json:"model,omitempty"`
	At       int64    `json:"at,omitempty"`
}

func kwsWSCheckOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	if evenHubLoopbackOrigin(origin) {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func newKWSSessionID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "kws-" + hex.EncodeToString(b[:])
}

func normalizeKWSConfig(score, threshold float64) (float64, float64) {
	if score <= 0 || score > 5 {
		score = 1.5
	}
	if threshold <= 0 || threshold > 1 {
		threshold = 0.25
	}
	return score, threshold
}

func handleSTTKeywordWS(authMgr *AuthManager) http.HandlerFunc {
	return handleSTTKeywordWSWithValidator(func(token string) (*User, bool) {
		if authMgr == nil {
			return nil, false
		}
		return authMgr.ValidateSession(token)
	})
}

func handleSTTKeywordWSWithValidator(validateSession func(string) (*User, bool)) http.HandlerFunc {
	upgrader := websocket.Upgrader{
		ReadBufferSize:  8192,
		WriteBufferSize: 4096,
		CheckOrigin:     kwsWSCheckOrigin,
	}

	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetReadLimit(256 * 1024)

		sendEvent := func(evt kwsWSEvent) error {
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			return conn.WriteJSON(evt)
		}

		// Require an initial auth/config text frame so tokens are never passed in URLs.
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		msgType, payload, err := conn.ReadMessage()
		if err != nil || msgType != websocket.TextMessage {
			_ = sendEvent(kwsWSEvent{Type: "error", Code: "bad_request", Message: "Initial auth frame required"})
			return
		}
		var initMsg kwsWSControlMessage
		if err := json.Unmarshal(payload, &initMsg); err != nil || initMsg.Type != "auth" {
			_ = sendEvent(kwsWSEvent{Type: "error", Code: "bad_request", Message: "Expected auth control frame"})
			return
		}

		token := strings.TrimSpace(initMsg.Token)
		if token == "" {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			// Do not rely on ambient cookies from cross-origin Even Hub WebViews.
			if origin == "" || !evenHubLoopbackOrigin(origin) {
				token = extractSessionTokenFromRequest(r)
			}
		}
		if token == "" {
			_ = sendEvent(kwsWSEvent{Type: "error", Code: "unauthorized", Message: "Unauthorized"})
			return
		}
		if _, valid := validateSession(token); !valid {
			_ = sendEvent(kwsWSEvent{Type: "error", Code: "unauthorized", Message: "Unauthorized"})
			return
		}

		backend := currentKWSBackend()
		sessionID := newKWSSessionID()
		modelID := normalizeKWSModelID(initMsg.Model)
		score, threshold := normalizeKWSConfig(initMsg.Score, initMsg.Threshold)
		accepted, err := backend.Open(modelID, sessionID, initMsg.Keywords, score, threshold)
		if err != nil {
			_ = sendEvent(kwsWSEvent{Type: "error", Code: "unavailable", Message: err.Error()})
			return
		}
		defer func() {
			_ = backend.CloseSession(modelID, sessionID)
		}()

		codec := strings.ToLower(strings.TrimSpace(initMsg.Codec))
		if codec != "adpcm" {
			codec = "pcm"
		}
		if err := sendEvent(kwsWSEvent{Type: "ready", Keywords: accepted, Codec: codec, Model: kwsModelLang(modelID)}); err != nil {
			return
		}

		for {
			_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			switch mt {
			case websocket.BinaryMessage:
				if len(data) == 0 {
					continue
				}
				if codec == "adpcm" {
					decoded, decodeErr := decodeIMAADPCM(data)
					if decodeErr != nil {
						continue
					}
					data = decoded
				}
				if len(data) == 0 || len(data)%2 != 0 {
					continue
				}
				detected, keyword, err := backend.PushAudio(modelID, sessionID, data)
				if err != nil {
					_ = sendEvent(kwsWSEvent{Type: "error", Code: "runtime_error", Message: err.Error()})
					return
				}
				if detected {
					if err := sendEvent(kwsWSEvent{Type: "wake", Keyword: keyword, At: time.Now().UnixMilli()}); err != nil {
						return
					}
				}
			case websocket.TextMessage:
				var ctrl kwsWSControlMessage
				if err := json.Unmarshal(data, &ctrl); err != nil {
					continue
				}
				switch ctrl.Type {
				case "ping":
					if err := sendEvent(kwsWSEvent{Type: "pong", At: time.Now().UnixMilli()}); err != nil {
						return
					}
				case "reset":
					if err := backend.Reset(modelID, sessionID); err != nil {
						_ = sendEvent(kwsWSEvent{Type: "error", Code: "runtime_error", Message: err.Error()})
						return
					}
				case "config":
					s, th := normalizeKWSConfig(ctrl.Score, ctrl.Threshold)
					accepted, err := backend.Open(modelID, sessionID, ctrl.Keywords, s, th)
					if err != nil {
						_ = sendEvent(kwsWSEvent{Type: "error", Code: "config_error", Message: err.Error()})
						continue
					}
					if err := sendEvent(kwsWSEvent{Type: "ready", Keywords: accepted, Codec: codec, Model: kwsModelLang(modelID)}); err != nil {
						return
					}
				}
			}
		}
	}
}
