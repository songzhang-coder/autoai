package llm

import (
	"strings"
	"testing"
)

func TestEncodeResponsesPreviousID(t *testing.T) {
	body := encodeResponses("m", StreamRequest{
		System:             "sys",
		Instructions:       "inst",
		PreviousResponseID: "resp_1",
		Messages: []Message{{
			Role:    "user",
			Content: []Block{{Type: "text", Text: "hi"}},
		}},
	})
	if body["previous_response_id"] != "resp_1" {
		t.Fatalf("previous_response_id=%v", body["previous_response_id"])
	}
	if body["instructions"] != "inst" {
		t.Fatalf("instructions=%v", body["instructions"])
	}
	input, _ := body["input"].([]any)
	for _, item := range input {
		raw := strings.ToLower(strings.TrimSpace(stringFromAny(item)))
		_ = raw
		if m, ok := item.(map[string]any); ok {
			if stringFromAny(m["role"]) == "system" {
				t.Fatal("system should not be in input when previous_response_id set")
			}
		}
	}
}
