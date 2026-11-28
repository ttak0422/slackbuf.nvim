package main

import (
	"context"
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

func TestManualLoginRejectsPersistenceFlag(t *testing.T) {
	a := adapter{}
	_, err := a.loginBrowser(context.Background(), nil, []any{int64(1), "xoxc-fixture", "cookie-fixture", true})
	if err == nil || err.Error() != "invalid browser login request" {
		t.Fatal("unexpected login result", err)
	}
}
