/*
 * Created by DINKIssTyle on 2026.
 * Copyright (C) 2026 DINKI'ssTyle. All rights reserved.
 */

package webpush

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const defaultVAPIDSubject = "mailto:noreply@dinkisstyle.com"

// VAPIDKeys holds a persisted P-256 VAPID key pair.
type VAPIDKeys struct {
	PublicKey  string `json:"public_key"`
	PrivateKey string `json:"private_key"`
	Subject    string `json:"subject"`
}

// Manager owns VAPID keys and sends RFC 8291/8292 Web Push notifications.
type Manager struct {
	mu      sync.RWMutex
	keyPath string
	keys    VAPIDKeys
	privKey *ecdsa.PrivateKey
}

// NewManager loads or generates VAPID keys persisted at keyPath.
func NewManager(keyPath string) (*Manager, error) {
	m := &Manager{keyPath: keyPath}
	if err := m.loadOrGenerate(); err != nil {
		return nil, err
	}
	return m, nil
}

// PublicKey returns the URL-safe base64 uncompressed P-256 public key for PushManager.subscribe().
func (m *Manager) PublicKey() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.keys.PublicKey
}

func (m *Manager) loadOrGenerate() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if data, err := os.ReadFile(m.keyPath); err == nil {
		var saved VAPIDKeys
		if jsonErr := json.Unmarshal(data, &saved); jsonErr == nil && saved.PublicKey != "" && saved.PrivateKey != "" {
			if priv, parseErr := parseVAPIDPrivateKey(saved.PrivateKey); parseErr == nil {
				migrated := false
				subj := strings.TrimSpace(saved.Subject)
				if subj == "" || strings.HasSuffix(strings.ToLower(subj), ".local") {
					saved.Subject = defaultVAPIDSubject
					migrated = true
				}
				m.keys = saved
				m.privKey = priv
				if migrated {
					if raw, err := json.MarshalIndent(saved, "", "  "); err == nil {
						_ = os.WriteFile(m.keyPath, raw, 0600)
					}
				}
				return nil
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("generate VAPID key: %w", err)
	}
	pubBytes := encodeUncompressedP256PublicKey(&priv.PublicKey)
	privBytes := pad32(priv.D.Bytes())

	saved := VAPIDKeys{
		PublicKey:  base64.RawURLEncoding.EncodeToString(pubBytes),
		PrivateKey: base64.RawURLEncoding.EncodeToString(privBytes),
		Subject:    defaultVAPIDSubject,
	}

	if err := os.MkdirAll(filepath.Dir(m.keyPath), 0700); err != nil {
		return fmt.Errorf("create vapid dir: %w", err)
	}
	raw, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(m.keyPath, raw, 0600); err != nil {
		return fmt.Errorf("write vapid keys: %w", err)
	}
	m.keys = saved
	m.privKey = priv
	return nil
}

func encodeUncompressedP256PublicKey(pub *ecdsa.PublicKey) []byte {
	out := make([]byte, 65)
	out[0] = 0x04
	copy(out[1:33], pad32(pub.X.Bytes()))
	copy(out[33:65], pad32(pub.Y.Bytes()))
	return out
}

func pad32(b []byte) []byte {
	if len(b) >= 32 {
		return b[len(b)-32:]
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func parseVAPIDPrivateKey(b64 string) (*ecdsa.PrivateKey, error) {
	raw, err := decodeBase64Flexible(b64)
	if err != nil {
		return nil, err
	}
	if len(raw) != 32 {
		return nil, fmt.Errorf("invalid VAPID private key length: %d", len(raw))
	}
	d := new(big.Int).SetBytes(raw)
	curve := elliptic.P256()
	x, y := curve.ScalarBaseMult(raw)
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{
			Curve: curve,
			X:     x,
			Y:     y,
		},
		D: d,
	}, nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "=")
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "/", "_")
	return base64.RawURLEncoding.DecodeString(s)
}

func (m *Manager) buildVAPIDAuthHeader(endpoint string, now time.Time) (string, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid push endpoint URL")
	}
	audience := parsed.Scheme + "://" + parsed.Host

	m.mu.RLock()
	priv := m.privKey
	pubKeyB64 := m.keys.PublicKey
	subject := m.keys.Subject
	m.mu.RUnlock()

	if priv == nil {
		return "", fmt.Errorf("VAPID keys not initialized")
	}

	headerJSON, _ := json.Marshal(map[string]string{
		"typ": "JWT",
		"alg": "ES256",
	})
	claimsJSON, _ := json.Marshal(map[string]any{
		"aud": audience,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": subject,
	})

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign VAPID JWT: %w", err)
	}
	sig := make([]byte, 64)
	copy(sig[0:32], pad32(r.Bytes()))
	copy(sig[32:64], pad32(s.Bytes()))

	jwt := signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
	return fmt.Sprintf("vapid t=%s, k=%s", jwt, pubKeyB64), nil
}
