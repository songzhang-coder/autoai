package runner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCursorAuthJSONExchangesKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/exchange_user_api_key" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer crsr_ok" {
			http.Error(w, `{"message":"bad auth"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"accessToken":  "access-1",
			"refreshToken": "refresh-1",
		})
	}))
	defer srv.Close()

	raw, err := CursorAuthJSON(context.Background(), srv.URL, "crsr_ok", "")
	if err != nil {
		t.Fatal(err)
	}
	var auth cursorAuthFile
	if err := json.Unmarshal(raw, &auth); err != nil {
		t.Fatal(err)
	}
	if auth.AccessToken != "access-1" || auth.RefreshToken != "refresh-1" {
		t.Fatalf("auth=%+v", auth)
	}

	if raw, err = CursorAuthJSON(context.Background(), srv.URL, "", "crsr_ok"); err != nil || !strings.Contains(string(raw), "access-1") {
		t.Fatalf("auth token as key: raw=%s err=%v", raw, err)
	}
	if _, err := CursorAuthJSON(context.Background(), srv.URL, "", "not-a-key"); err == nil {
		t.Fatal("expected error without a User API Key")
	}
}

func TestExchangeCursorUserAPIKeyInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"error","message":"Invalid User API Key"}`))
	}))
	defer srv.Close()
	_, _, err := exchangeCursorUserAPIKey(context.Background(), srv.URL, "crsr_bad")
	if err == nil || !strings.Contains(err.Error(), "Invalid User API Key") {
		t.Fatalf("err=%v", err)
	}
	if !strings.Contains(err.Error(), "cursor.com/dashboard/api") {
		t.Fatalf("expected recreate hint, err=%v", err)
	}
}

func TestCursorAuthExpiryReadsJWTExp(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	exp := now.Add(time.Hour)
	raw, _ := json.Marshal(cursorAuthFile{AccessToken: testJWT(exp), RefreshToken: "r"})
	got := CursorAuthExpiry(raw, now)
	if !got.Equal(exp) {
		t.Fatalf("exp=%v got=%v", exp, got)
	}
}

func TestCursorAuthExpiryFallbackWithoutJWT(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	raw, _ := json.Marshal(cursorAuthFile{AccessToken: "access-1", RefreshToken: "r"})
	got := CursorAuthExpiry(raw, now)
	if !got.Equal(now.Add(50 * time.Minute)) {
		t.Fatalf("got=%v", got)
	}
}

func TestCursorAuthFreshSkew(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	if !CursorAuthFresh(now.Add(10*time.Minute), now) {
		t.Fatal("10m remaining should reuse")
	}
	if CursorAuthFresh(now.Add(4*time.Minute), now) {
		t.Fatal("4m remaining should renew")
	}
	if CursorAuthFresh(time.Time{}, now) {
		t.Fatal("zero expiry should renew")
	}
}

func testJWT(exp time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix())))
	return header + "." + payload + ".sig"
}
