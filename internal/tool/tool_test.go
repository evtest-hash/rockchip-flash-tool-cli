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
	// 直接用内部 run 触发 FAILCMD:退出码 3 必须成 error。
	_, err := New(mock, nil).run(io.Discard, 10, "FAILCMD")
	if err == nil {
		t.Fatal("exit code 3 must be reported as error")
	}
}

func TestTimeoutKillsProcessAndReturnsError(t *testing.T) {
	// SLEEPCMD 睡 5s,timeoutSec=1 应在约 1s 内被 context 取消并报错,
	// 而不是等到 5s 命令自然结束。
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
