package scriptparse_test

import (
	"context"
	"strings"
	"testing"

	"github.com/danmo-ai/danmo-film/core/service/scriptparse"
)

// Reparsing an unchanged script must not regenerate any scene content.
func TestReparseIdenticalScriptGeneratesNothing(t *testing.T) {
	svc, llm, _, episodeID, _ := fullProduction(t)
	before := len(llm.sceneCalls)
	if _, err := svc.ReparseProduction(context.Background(), episodeID, scriptparse.ReparseOptions{
		PreserveScript: true, PreserveCharacters: true, PreserveScenes: true, PreserveProps: true,
		Model: "test/model", Locale: "zh",
	}); err != nil {
		t.Fatal(err)
	}
	var contentCalls []string
	for _, call := range llm.sceneCalls[before:] {
		if strings.HasPrefix(call, "story:") || strings.HasPrefix(call, "direction:") {
			contentCalls = append(contentCalls, call)
		}
	}
	if len(contentCalls) != 0 {
		t.Fatalf("an unchanged script must not regenerate content, got %v", contentCalls)
	}
}
