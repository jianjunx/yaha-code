// My Codex is a desktop client for Codex: it speaks to `codex app-server`
// over stdio and draws a native UI with MyGo, so there is no webview in the
// loop between you and the agent.
package main

import (
	"log"

	"my-codex/internal/agent"
)

func main() {
	if err := agent.Run(); err != nil {
		log.Fatal(err)
	}
}
