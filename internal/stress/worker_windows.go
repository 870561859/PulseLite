package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"pulselite/internal/hardware"
	"pulselite/internal/settings"
)

const childFlag = "--pulse-load"

type workerRequest struct {
	Task   string
	Amount int
}

type progress struct {
	Touched, Written, Verified, Checked uint64
	Bound, Working                      int32
	Failure                             string
}

func WorkerMode() bool { return len(os.Args) == 2 && os.Args[1] == childFlag }

// The same EXE runs one workload per process. Configuration is sent
// through inherited pipes. Closing the controller also closes stdin.
func WorkerMain() int {
	var request workerRequest
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		return 2
	}
	go func() { io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	var job workload
	var threads int
	switch request.Task {
	case "CPU":
		if request.Amount < 10 || request.Amount > 100 {
			return 2
		}
		groups := hardware.Groups()
		c := config{workers: cpuWorkers(groups), fill: fillers(groups)}
		threads = len(c.workers)
		job = c.localCPU
	case "RAM":
		if request.Amount < 64 || request.Amount > settings.MaxMiB || request.Amount%64 != 0 {
			return 2
		}
		job = ramTest
	default:
		return 2
	}
	s := newSession(threads)
	result := make(chan error, 1)
	go func() { result <- job(context.Background(), s, request.Amount) }()
	out := json.NewEncoder(os.Stdout)
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		var failure string
		select {
		case err := <-result:
			failure = "负载意外结束"
			if err != nil {
				failure = err.Error()
			}
		case <-tick.C:
		}
		p := progress{
			Touched: s.touched.Load(), Written: s.written.Load(),
			Verified: s.verified.Load(), Checked: s.checked.Load(),
			Bound: s.pinned.Load(), Working: s.workingThreads(), Failure: failure,
		}
		if out.Encode(p) != nil || failure != "" {
			return 1
		}
	}
}

func processJob(task string) workload {
	return func(ctx context.Context, s *Session, amount int) error {
		path, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, path, childFlag)
		in, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			in.Close()
			return err
		}
		if err = cmd.Start(); err != nil {
			return fmt.Errorf("启动 %s 测试失败：%w", task, err)
		}
		// CommandContext terminates only this child on cancellation. Wait
		// before reporting the session complete so the OS has reclaimed RAM.
		defer cmd.Wait()
		defer in.Close()
		if err = json.NewEncoder(in).Encode(workerRequest{task, amount}); err != nil {
			return err
		}
		decoder := json.NewDecoder(out)
		for {
			var p progress
			if err = decoder.Decode(&p); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("%s 测试进程已断开：%w", task, err)
			}
			if p.Failure != "" {
				return fmt.Errorf("%s：%s", task, p.Failure)
			}
			if task == "RAM" {
				s.touched.Store(p.Touched)
				s.checked.Store(p.Checked)
				s.verified.Store(p.Verified)
				s.written.Store(p.Written)
			} else {
				s.pinned.Store(p.Bound)
				s.recentCPU.Store(p.Working)
				s.lastReport.Store(int64(time.Since(s.started)))
			}
		}
	}
}
