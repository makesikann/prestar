package llm

import (
	"strings"
	"testing"
)

func TestTasteContextInjectedOncePerBatch(t *testing.T) {
	taste := "PERSONAL TASTE CALIBRATION:\n- org/fav [Go/CLI]: fast tool\n"
	inputs := []ScoreInput{
		{FullName: "org/a", TasteContext: taste},
		{FullName: "org/b", TasteContext: taste},
		{FullName: "org/c", TasteContext: taste},
	}

	batch := buildBatchUserPrompt(inputs)
	if cnt := strings.Count(batch, "PERSONAL TASTE CALIBRATION:"); cnt != 1 {
		t.Fatalf("expected taste context exactly once in batch prompt, got %d", cnt)
	}
	single := buildUserPrompt(inputs[0])
	if !strings.Contains(single, "PERSONAL TASTE CALIBRATION:") {
		t.Fatalf("expected taste context in single prompt")
	}
}
