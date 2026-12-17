package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestClassifyHTTPError(t *testing.T) {
	t.Parallel()
	err := classifyHTTPError(400, []byte(`{"error":{"type":"prompt_too_long"}}`))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("400 prompt_too_long: %v", err)
	}
	err = classifyHTTPError(413, []byte("payload too large"))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("413: %v", err)
	}
	err = classifyHTTPError(400, []byte(`{"error":{"code":"context_length_exceeded"}}`))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("context_length_exceeded: %v", err)
	}
	// glm 风格：空格 "context length" + "longer than"。
	err = classifyHTTPError(400, []byte(`{"object":"error","message":"The input (139198 tokens) is longer than the model's context length (131072 tokens)."}`))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("context length longer than: %v", err)
	}
	// "maximum context length" 变体。
	err = classifyHTTPError(400, []byte(`Requested token count exceeds the model's maximum context length of 131072 tokens.`))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("maximum context length: %v", err)
	}
	// Cursor / zyuncs 网关：502 + "exceeds the context window"。
	err = classifyHTTPError(502, []byte(`{"error":{"message":"Your input exceeds the context window of this model. Please adjust your input and try again. (request id: c4ceb97e)","type":"upstream_error","param":"","code":null}}`))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("context window exceeds: %v", err)
	}
	err = classifyHTTPError(400, []byte(`{"error":{"message":"Prompt exceeds max length (request id: 5fb4ffe5)","type":"upstream_error"}}`))
	if !errors.Is(err, ErrPromptTooLong) {
		t.Fatalf("prompt exceeds max length: %v", err)
	}
	err = classifyHTTPError(429, []byte("slow down"))
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("429: %v", err)
	}
	err = classifyHTTPError(500, []byte("boom"))
	if errors.Is(err, ErrPromptTooLong) || errors.Is(err, ErrRateLimited) {
		t.Fatalf("500 should be generic: %v", err)
	}
}

func TestDoStreamPOSTRetries429(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) < 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("rate limited"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("data: ok\n\n"))
	}))
	defer srv.Close()
	rc, err := doStreamPOST(context.Background(), srv.URL, nil, map[string]any{"a": 1})
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if _, err := io.ReadAll(rc); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 3 {
		t.Fatalf("attempts=%d", n.Load())
	}
}
