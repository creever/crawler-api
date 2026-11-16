package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeClaudeCLI writes a shell script that stands in for the claude binary.
func fakeClaudeCLI(t *testing.T, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CLI_PATH", path)
}

func TestCallClaudeCLIReturnsResult(t *testing.T) {
	// The fake echoes the prompt from stdin, the model flag and the token.
	fakeClaudeCLI(t, `prompt=$(cat)
model=""
while [ $# -gt 0 ]; do [ "$1" = "--model" ] && model="$2"; shift; done
printf '{"type":"result","subtype":"success","is_error":false,"result":"%s|%s|%s|%s"}' "$prompt" "$model" "$CLAUDE_CODE_OAUTH_TOKEN" "$ANTHROPIC_API_KEY"`)
	t.Setenv("ANTHROPIC_API_KEY", "api-key")

	p := &Processor{}
	got, err := p.callClaudeCLI(context.Background(), "tok", "sonnet", "system", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello|sonnet|tok|" {
		t.Fatalf("got %q, want prompt, model and token passed and the API key dropped", got)
	}
}

func TestCallClaudeCLIReportsError(t *testing.T) {
	fakeClaudeCLI(t, `printf '{"type":"result","subtype":"success","is_error":true,"result":"Invalid API key"}'; exit 1`)

	p := &Processor{}
	_, err := p.callClaudeCLI(context.Background(), "", "", "system", "hello")
	if err == nil || !strings.Contains(err.Error(), "Invalid API key") {
		t.Fatalf("err = %v, want the CLI's message", err)
	}
}

func TestCallClaudeCLIMissingBinary(t *testing.T) {
	t.Setenv("CLAUDE_CLI_PATH", filepath.Join(t.TempDir(), "missing"))
	p := &Processor{}
	if _, err := p.callClaudeCLI(context.Background(), "", "", "s", "u"); err == nil {
		t.Fatal("want an error when the binary is missing")
	}
}

func TestIsClaudeCLIModel(t *testing.T) {
	for model, want := range map[string]bool{
		"sonnet": true, "opus": true, "claude-opus-5-5": true,
		"": false, "mistral-large-latest": false, "gemini-2.0-flash": false,
	} {
		if got := isClaudeCLIModel(model); got != want {
			t.Errorf("isClaudeCLIModel(%q) = %v, want %v", model, got, want)
		}
	}
}
