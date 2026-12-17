package runner

import (
	"testing"
	"time"
)

func TestPromptTimeout_Default(t *testing.T) {
	t.Setenv("AGENT_PROMPT_TIMEOUT", "")
	if got := PromptTimeout(); got != defaultPromptTimeout {
		t.Fatalf("got %v want %v", got, defaultPromptTimeout)
	}
}

func TestPromptTimeout_Duration(t *testing.T) {
	t.Setenv("AGENT_PROMPT_TIMEOUT", "45m")
	if got := PromptTimeout(); got != 45*time.Minute {
		t.Fatalf("got %v", got)
	}
}

func TestPromptTimeout_Seconds(t *testing.T) {
	t.Setenv("AGENT_PROMPT_TIMEOUT", "1800")
	if got := PromptTimeout(); got != 30*time.Minute {
		t.Fatalf("got %v", got)
	}
}

func TestPromptTimeout_InvalidFallsBack(t *testing.T) {
	t.Setenv("AGENT_PROMPT_TIMEOUT", "not-a-duration")
	if got := PromptTimeout(); got != defaultPromptTimeout {
		t.Fatalf("got %v want %v", got, defaultPromptTimeout)
	}
}

func TestInitializeTimeout_Default(t *testing.T) {
	t.Setenv("AGENT_INIT_TIMEOUT", "")
	if got := InitializeTimeout(); got != defaultInitializeTimeout {
		t.Fatalf("got %v want %v", got, defaultInitializeTimeout)
	}
}

func TestInitializeTimeout_Duration(t *testing.T) {
	t.Setenv("AGENT_INIT_TIMEOUT", "2m")
	if got := InitializeTimeout(); got != 2*time.Minute {
		t.Fatalf("got %v", got)
	}
}
