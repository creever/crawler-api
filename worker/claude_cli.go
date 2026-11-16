package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// claudeCLITimeout bounds one headless Claude Code run.
const claudeCLITimeout = 10 * time.Minute

// claudeCLIResult is the part of `claude -p --output-format json` we read.
type claudeCLIResult struct {
	Result  string `json:"result"`
	IsError bool   `json:"is_error"`
	Subtype string `json:"subtype"`
}

// callClaudeCLI runs the prompt through the Claude Code CLI in print mode, so
// it is billed to the Claude subscription the token belongs to instead of the
// Anthropic API. token is a `claude setup-token` OAuth token; when it is empty
// the CLI uses whatever login the server's environment already has. The CLI
// gets no tools, MCP servers or settings files: it only answers the prompt.
// The binary is "claude" on the PATH unless CLAUDE_CLI_PATH names another.
func (p *Processor) callClaudeCLI(ctx context.Context, token, model, systemPrompt, userMessage string) (string, error) {
	bin := os.Getenv("CLAUDE_CLI_PATH")
	if bin == "" {
		bin = "claude"
	}
	ctx, cancel := context.WithTimeout(ctx, claudeCLITimeout)
	defer cancel()

	args := []string{
		"-p",
		"--output-format", "json",
		"--system-prompt", systemPrompt,
		"--tools", "",
		"--strict-mcp-config",
		"--setting-sources", "",
		"--no-session-persistence",
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = strings.NewReader(userMessage)
	// An empty working directory keeps any CLAUDE.md out of the prompt.
	cmd.Dir = os.TempDir()
	cmd.Env = claudeCLIEnv(os.Environ(), token)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	runErr := cmd.Run()
	var res claudeCLIResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		if runErr != nil {
			return "", fmt.Errorf("claude CLI: %v: %s", runErr, cliMessage(stderr.String(), stdout.String()))
		}
		return "", fmt.Errorf("decode claude CLI output: %w", err)
	}
	if res.IsError || runErr != nil {
		return "", fmt.Errorf("claude CLI error (%s): %s", res.Subtype, cliMessage(res.Result, stderr.String()))
	}
	if strings.TrimSpace(res.Result) == "" {
		return "", fmt.Errorf("claude CLI returned no content")
	}
	return res.Result, nil
}

// claudeCLIEnv passes the token to the CLI. With a token, an API key in the
// environment is dropped, because the CLI would otherwise bill the API.
func claudeCLIEnv(env []string, token string) []string {
	if token == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") || strings.HasPrefix(kv, "CLAUDE_CODE_OAUTH_TOKEN=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "CLAUDE_CODE_OAUTH_TOKEN="+token)
}

// cliMessage returns the first non-empty text, shortened for an error message.
func cliMessage(texts ...string) string {
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			if len(t) > 500 {
				t = t[:500] + "…"
			}
			return t
		}
	}
	return "no output"
}
