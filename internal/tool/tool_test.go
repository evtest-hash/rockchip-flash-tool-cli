package tool

import (
	"testing"
	"time"
)

const mock = "testdata/mock_upgrade_tool.sh"

func TestListDevices(t *testing.T) {
	devs, err := New(mock).ListDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].PID != 0x350a {
		t.Fatalf("bad devices: %+v", devs)
	}
}

func TestWriteImageProgressAndSuccess(t *testing.T) {
	maxPct := 0
	err := New(mock).WriteImage("dummy.img", func(pct int, line string) {
		if pct > maxPct {
			maxPct = pct
		}
	})
	if err != nil {
		t.Fatalf("WriteImage err: %v", err)
	}
	if maxPct != 100 {
		t.Fatalf("progress reached %d%%, want 100%%", maxPct)
	}
}

func TestNonZeroExitIsError(t *testing.T) {
	// 直接用内部 run 触发 FAILCMD:退出码 3 必须成 error。
	_, err := New(mock).run(10, nil, "FAILCMD")
	if err == nil {
		t.Fatal("exit code 3 must be reported as error")
	}
}

func TestTimeoutKillsProcessAndReturnsError(t *testing.T) {
	// SLEEPCMD 睡 5s,timeoutSec=1 应在约 1s 内被 context 取消并报错,
	// 而不是等到 5s 命令自然结束。
	start := time.Now()
	_, err := New(mock).run(1, nil, "SLEEPCMD")
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("run did not return promptly after timeout: took %v", elapsed)
	}
}
