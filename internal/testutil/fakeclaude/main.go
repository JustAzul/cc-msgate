// Command fakeclaude is the fake claude binary used by tests. Its behaviour is
// driven by FAKECLAUDE_* environment variables.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(os.Getenv("FAKECLAUDE_VERSION"))
		return
	}
	os.Exit(run())
}

func run() int {
	// Drain stdin first so the caller never blocks writing the prompt.
	stdin, _ := io.ReadAll(os.Stdin)

	if path := os.Getenv("FAKECLAUDE_RECORD"); path != "" {
		record(path, stdin)
	}
	if ms, _ := strconv.Atoi(os.Getenv("FAKECLAUDE_DELAY_MS")); ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	if f := os.Getenv("FAKECLAUDE_FIXTURE"); f != "" {
		fixture, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "fakeclaude: %v\n", err)
			return 99
		}
		os.Stdout.Write(fixture)
	}
	if s := os.Getenv("FAKECLAUDE_STDERR"); s != "" {
		fmt.Fprint(os.Stderr, s)
	}
	code, _ := strconv.Atoi(os.Getenv("FAKECLAUDE_EXIT"))
	return code
}

func record(path string, stdin []byte) {
	cwd, _ := os.Getwd()
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			env[k] = v
		}
	}
	data, _ := json.Marshal(map[string]any{
		"argv": os.Args, "stdin": string(stdin), "env": env, "cwd": cwd, "pid": os.Getpid(),
	})
	_ = os.WriteFile(path, data, 0o600)
}
