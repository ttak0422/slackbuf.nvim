package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTracingBlocksSessionHost(t *testing.T) {
	if os.Getenv("SLACKBUF_TEST_START_HOST") == "1" {
		main()
		return
	}
	for _, debug := range []string{"http2debug=1", "http2debug=2,http2debug=0"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestTracingBlocksSessionHost$")
		cmd.Env = append(os.Environ(), "SLACKBUF_TEST_START_HOST=1", "GODEBUG="+debug)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "disable GODEBUG HTTP/2 header tracing") {
			t.Fatalf("host did not refuse tracing: %v %q", err, out)
		}
	}
}

func TestManualSessionRPCIsNotRegistered(t *testing.T) {
	for _, mode := range []string{"both", "session", "oauth"} {
		if _, exists := (&adapter{authMode: mode}).Handlers()["login_browser"]; exists {
			t.Fatalf("%s mode registered the manual session handler", mode)
		}
	}
}

func TestOAuthOnlyDoesNotRegisterSessionRPCs(t *testing.T) {
	oauth := (&adapter{authMode: "oauth"}).Handlers()
	for _, name := range []string{"browser_workspaces", "desktop_workspaces", "login_desktop", "login_profile"} {
		if _, exists := oauth[name]; exists {
			t.Fatalf("OAuth-only mode registered %s", name)
		}
	}
	if oauth["login_oauth"] == nil || oauth["post"] == nil {
		t.Fatal("missing official OAuth handlers")
	}
	session := (&adapter{authMode: "session"}).Handlers()
	if session["login_oauth"] != nil || session["login_desktop"] == nil {
		t.Fatal("session-only mode offered the wrong authentication methods")
	}
}
