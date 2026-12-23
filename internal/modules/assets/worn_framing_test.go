package assets

import (
	"strings"
	"testing"
)

func TestWornGenerationPromptHonorsFrozenComposition(t *testing.T) {
	req := WornRequest{BodyPart: "neck", Framing: "half_body", Prompt: "Frame the necklace from the collarbone to the jawline."}
	legacy := req.GenerationPrompt()
	if !strings.Contains(legacy, "complete face, both eyes") || !strings.Contains(legacy, req.Prompt) {
		t.Fatal("legacy try-on lost its full-face framing")
	}
	req.FrozenComposition = true
	frozen := req.GenerationPrompt()
	if !strings.Contains(frozen, req.Prompt) || strings.Contains(frozen, "both eyes") ||
		!strings.Contains(frozen, "identity and skin tone") || !strings.Contains(frozen, "actual wearing position") {
		t.Fatal("brand try-on did not preserve the confirmed crop, identity and placement")
	}
	req.Prompt = frozen
	if req.GenerationPrompt() != frozen {
		t.Fatal("the stored final prompt and the sent prompt should be identical")
	}
}
