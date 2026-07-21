package tool

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"
)

const mock = "testdata/mock_upgrade_tool.sh"

func TestListDevices(t *testing.T) {
	devs, err := New(mock, nil).ListDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].PID != 0x350a {
		t.Fatalf("bad devices: %+v", devs)
	}
}

// TestWriteImageStreamsNativeOutputAndSucceeds verifies the tool forwards
// upgrade_tool's OWN output verbatim (we no longer render progress ourselves)
// and reports success purely by exit code.
func TestWriteImageStreamsNativeOutputAndSucceeds(t *testing.T) {
	var buf bytes.Buffer
	if err := New(mock, &buf).WriteImage("dummy.img"); err != nil {
		t.Fatalf("WriteImage err: %v", err)
	}
	out := buf.String()
	// mock WL prints upgrade_tool's native "Write LBA from file (NN%)" lines up to 100%.
	if !strings.Contains(out, "Write LBA from file") || !strings.Contains(out, "(100%)") {
		t.Fatalf("native upgrade_tool output not streamed through; got:\n%s", out)
	}
}

func TestNonZeroExitIsError(t *testing.T) {
	// Trigger FAILCMD directly via the internal run: exit code 3 must become an error.
	_, err := New(mock, nil).run(io.Discard, 10, "FAILCMD")
	if err == nil {
		t.Fatal("exit code 3 must be reported as error")
	}
}

func TestTimeoutKillsProcessAndReturnsError(t *testing.T) {
	// SLEEPCMD sleeps for 5s; with timeoutSec=1 it should be canceled by the
	// context and error out after about 1s, rather than waiting for the
	// command to finish naturally at 5s.
	start := time.Now()
	_, err := New(mock, nil).run(io.Discard, 1, "SLEEPCMD")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("run did not return promptly after timeout: took %v", elapsed)
	}
}
