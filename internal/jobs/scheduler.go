package jobs

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Job 是可由调度器周期执行的任务。
type Job struct {
	Name    string
	Timeout time.Duration
	Run     func(ctx context.Context) error
}

// Scheduler 以固定间隔顺序执行注册任务，单任务超时与 panic 不影响其他任务。
type Scheduler struct {
	interval time.Duration
	jobs     []Job
	cancel   context.CancelFunc
	done     chan struct{}
	once     sync.Once
}

// New 创建调度器，执行间隔默认 60 秒。
func New(interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = time.Minute
	}
	return &Scheduler{interval: interval, done: make(chan struct{})}
}

// Register 注册任务。
func (s *Scheduler) Register(job Job) {
	if job.Timeout <= 0 {
		job.Timeout = 30 * time.Second
	}
	s.jobs = append(s.jobs, job)
}

// Start 启动后台循环，立即执行一轮后每间隔执行。
func (s *Scheduler) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	go func() {
		defer close(s.done)
		s.runOnce(ctx)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.runOnce(ctx)
			}
		}
	}()
}

func (s *Scheduler) runOnce(ctx context.Context) {
	for _, job := range s.jobs {
		if ctx.Err() != nil {
			return
		}
		s.runJob(ctx, job)
	}
}

func (s *Scheduler) runJob(parent context.Context, job Job) {
	ctx, cancel := context.WithTimeout(parent, job.Timeout)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("job.panic", "job", job.Name, "panic", rec)
		}
	}()
	start := time.Now()
	if err := job.Run(ctx); err != nil {
		slog.Error("job.failed", "job", job.Name, "error", err, "duration_ms", time.Since(start).Milliseconds())
		return
	}
	slog.Debug("job.ok", "job", job.Name, "duration_ms", time.Since(start).Milliseconds())
}

// Stop 停止调度并等待当前轮结束。
func (s *Scheduler) Stop() {
	s.once.Do(func() {
		if s.cancel != nil {
			s.cancel()
			<-s.done
		}
	})
}
