package claude

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/JustAzul/cc-msgate/internal/provider"
)

type rawUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
}

type contentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	Thinking string `json:"thinking"`
	Name     string `json:"name"`
	Input    struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		Pattern  string `json:"pattern"`
		Path     string `json:"path"`
	} `json:"input"`
}

type rawEvent struct {
	Type    string    `json:"type"`
	Subtype string    `json:"subtype"`
	IsError bool      `json:"is_error"`
	Result  string    `json:"result"`
	Errors  []any     `json:"errors"`
	Usage   *rawUsage `json:"usage"`
	Message *struct {
		Content []contentBlock `json:"content"`
	} `json:"message"`
}

// ParseEvent reads one line of `claude -p --output-format stream-json
// --verbose`. A line that is not JSON is unparseable; a type that shows nothing
// of interest is parsed and empty. The session id the stream names is never
// reported: the turn keeps no session, so a conversation must not record one
// to resume.
func (adapter) ParseEvent(line []byte) (provider.Event, bool) {
	var raw rawEvent
	if err := json.Unmarshal(line, &raw); err != nil {
		return provider.Event{}, false
	}
	switch raw.Type {
	case "assistant":
		if raw.Message != nil {
			return provider.Event{Progress: blockProgress(raw.Message.Content)}, true
		}
	case "result":
		return resultEvent(raw), true
	}
	return provider.Event{}, true
}

// blockProgress shows the last block that says something: a block without text
// or a target tells a person nothing.
func blockProgress(blocks []contentBlock) *provider.Progress {
	for i := len(blocks) - 1; i >= 0; i-- {
		if p := progressOf(blocks[i]); p != nil {
			return p
		}
	}
	return nil
}

// progressOf is what one block shows, or nil when it shows nothing.
func progressOf(b contentBlock) *provider.Progress {
	switch b.Type {
	case "text":
		return progress("message", b.Text)
	case "thinking":
		return progress("reasoning", b.Thinking)
	case "tool_use":
		return progress("command", toolText(b))
	}
	return nil
}

// progress is a Progress of kind and text, or nil for an empty text.
func progress(kind, text string) *provider.Progress {
	if text == "" {
		return nil
	}
	return &provider.Progress{Kind: kind, Text: text}
}

// toolText is what a tool did: the command of Bash, else the tool's name and
// the first of the file, pattern or path it works on. A tool without a name
// shows nothing.
func toolText(b contentBlock) string {
	if b.Name == "Bash" {
		return b.Input.Command
	}
	for _, target := range []string{b.Input.FilePath, b.Input.Pattern, b.Input.Path} {
		if target != "" {
			return b.Name + " " + target
		}
	}
	return b.Name
}

// resultEvent is the final event of a turn: its answer and usage, or its
// error. Claude's input_tokens leaves out the cache, which the engine counts
// within the input.
func resultEvent(raw rawEvent) provider.Event {
	ev := provider.Event{}
	if u := raw.Usage; u != nil {
		ev.Usage = &provider.Usage{
			InputTokens:           u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens,
			CachedInputTokens:     u.CacheReadInputTokens,
			CacheWriteInputTokens: u.CacheCreationInputTokens,
			OutputTokens:          u.OutputTokens,
		}
	}
	if raw.IsError || strings.HasPrefix(raw.Subtype, "error") {
		ev.ErrorMsg, ev.Failed = errorText(raw), true
		return ev
	}
	ev.Output = raw.Result
	return ev
}

// errorText is the result text of a failed turn, else its errors, else the
// subtype that names the failure.
func errorText(raw rawEvent) string {
	if raw.Result != "" {
		return raw.Result
	}
	var parts []string
	for _, e := range raw.Errors {
		parts = append(parts, fmt.Sprint(e))
	}
	if len(parts) > 0 {
		return strings.Join(parts, "; ")
	}
	if raw.Subtype != "" {
		return raw.Subtype
	}
	return "error"
}
