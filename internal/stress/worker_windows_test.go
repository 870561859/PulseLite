package stress

import (
	"os"
	"strings"
	"testing"
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
)

func TestMain(m *testing.M) {
	if WorkerMode() {
		os.Exit(WorkerMain())
	}
	os.Exit(m.Run())
}

func TestWorkerProcesses(t *testing.T) {
	if os.Getenv("PULSE_CHILD_TEST") != "1" {
		t.Skip("opt in to child process checks")
	}
	if hardware.ReadMemory().LimitMiB() < 128 {
		t.Skip("system headroom")
	}
	for _, cancelEarly := range []bool{false, true} {
		s := launch(config{ram: 128, cpu: 20, cpuJob: processJob("CPU"), duration: 2 * time.Second, watchdog: 5 * time.Second}, processJob("RAM"), nil)
		if cancelEarly {
			time.Sleep(40 * time.Millisecond)
			s.stop()
		}
		select {
		case err := <-s.done:
			if err != nil {
				t.Fatal(err)
			}
			t.Log("cancel early", cancelEarly, "elapsed", time.Since(s.started), "written", s.written.Load()/settings.MiB, "verified", s.verified.Load()/settings.MiB, "pinned", s.pinned.Load())
			if cancelEarly {
				if s.pinned.Load() != 0 {
					t.Fatal("CPU started after cancellation")
				}
			} else if s.pinned.Load() == 0 || s.reportedThreads() == 0 || s.verified.Load() != 128*settings.MiB || s.active.Load() == nil || time.Since(*s.active.Load()) < 2*time.Second {
				t.Fatal("incomplete combined run")
			}
		case <-time.After(12 * time.Second):
			s.stop()
			t.Fatal("child did not terminate")
		}
	}
	t.Run("unresponsive window", func(t *testing.T) {
		const timeout = 2 * time.Second
		s := launch(config{ram: 128, cpu: 20, cpuJob: processJob("CPU"), duration: time.Minute, watchdog: timeout}, processJob("RAM"), nil)
		defer s.stop()
		// Service the UI timer until both children are active, then stop
		// updating it to simulate the window message loop stalling.
		for s.pinned.Load() == 0 {
			select {
			case err := <-s.done:
				t.Fatal("stopped before combined load", err)
			case <-time.After(50 * time.Millisecond):
				s.Beat()
			}
			if time.Since(s.started) > 10*time.Second {
				t.Fatal("slow child startup")
			}
		}
		if s.written.Load() != 128*settings.MiB {
			t.Fatal("CPU started before RAM was filled")
		}
		s.Beat()
		select {
		case err := <-s.done:
			stalled := time.Since(s.started) - time.Duration(s.heartbeat.Load())
			if err == nil || !strings.Contains(err.Error(), "未响应") || stalled < timeout {
				t.Fatal("unexpected shutdown", err, stalled)
			}
			t.Log("both children stopped after", stalled)
		case <-time.After(8 * time.Second):
			t.Fatal("children survived UI timeout")
		}
	})
}
