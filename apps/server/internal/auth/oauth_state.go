package auth

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

const oauthStateTTL = 10 * time.Minute

type oauthState struct {
	Provider     string
	Redirect     string
	DeviceID     string
	Callback     string
	CodeVerifier string
	ExpiresAt    time.Time
}

var (
	oauthMu     sync.Mutex
	oauthStates = map[string]oauthState{}
)

func newOAuthStateToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func putOAuthState(item oauthState) string {
	token := newOAuthStateToken()
	putOAuthStateAt(token, item)
	return token
}

func putOAuthStateAt(token string, item oauthState) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	item.ExpiresAt = time.Now().Add(oauthStateTTL)
	oauthMu.Lock()
	oauthStates[token] = item
	oauthMu.Unlock()
}

func takeOAuthState(token string) (oauthState, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return oauthState{}, false
	}
	oauthMu.Lock()
	defer oauthMu.Unlock()
	item, ok := oauthStates[token]
	delete(oauthStates, token)
	if !ok || time.Now().After(item.ExpiresAt) {
		return oauthState{}, false
	}
	return item, true
}
