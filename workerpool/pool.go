package workerpool

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Task struct {
	ID   string
	Job  func(ctx context.Context) error
	Name string
}

// WorkerPool 实现了基础的 worker pool 模式
type WorkerPool struct {
	workers   int                // worker 数量
	taskQueue chan Task          // 任务队列
	wg        sync.WaitGroup     // 等待所有 worker 完成
	ctx       context.Context    // 控制生命周期
	cancel    context.CancelFunc // 取消函数
	started   bool
	mu        sync.Mutex
}

// NewWorkerPool 创建一个新的 worker pool
func NewWorkerPool(workers int, queueSize int) *WorkerPool {
	ctx, cancel := context.WithCancel(context.Background())
	return &WorkerPool{
		workers:   workers,
		taskQueue: make(chan Task, queueSize),
		ctx:       ctx,
		cancel:    cancel,
		started:   false,
	}
}

// Start 启动所有 worker goroutines
func (wp *WorkerPool) Start() {
	wp.mu.Lock()
	defer wp.mu.Unlock()

	if wp.started {
		return
	}

	for i := 0; i < wp.workers; i++ {
		wp.wg.Add(1)
		go wp.worker(i)
	}

	wp.started = true
	fmt.Printf("WorkerPool started with %d workers\n", wp.workers)
}

// worker 是单个 worker goroutine 的执行逻辑
func (wp *WorkerPool) worker(id int) {
	defer wp.wg.Done()

	fmt.Printf("Worker %d started\n", id)

	for {
		select {
		case task, ok := <-wp.taskQueue:
			if !ok {
				fmt.Printf("Worker %d: queue closed, exiting\n", id)
				return
			}

			wp.executeTask(id, task)

		case <-wp.ctx.Done():
			fmt.Printf("Worker %d: received shutdown signal\n", id)
			return
		}
	}
}

// executeTask 执行单个任务
func (wp *WorkerPool) executeTask(workerID int, task Task) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("Worker %d: task %s panicked: %v\n", workerID, task.ID, r)
		}
	}()

	fmt.Printf("Worker %d: executing task %s\n", workerID, task.ID)

	taskCtx, cancel := context.WithCancel(wp.ctx)
	defer cancel()

	if err := task.Job(taskCtx); err != nil {
		fmt.Printf("Worker %d: task %s failed: %v\n", workerID, task.ID, err)
	} else {
		fmt.Printf("Worker %d: task %s completed\n", workerID, task.ID)
	}
}

// Submit 提交任务到队列
func (wp *WorkerPool) Submit(task Task) error {
	select {
	case wp.taskQueue <- task:
		return nil
	case <-wp.ctx.Done():
		return fmt.Errorf("worker pool is shutting down")
	}
}

// TrySubmit 尝试提交任务
func (wp *WorkerPool) TrySubmit(task Task) bool {
	select {
	case wp.taskQueue <- task:
		return true
	default:
		fmt.Printf("Task %s skipped: queue full\n", task.ID)
		return false
	}
}

// Shutdown 关闭 worker pool
func (wp *WorkerPool) Shutdown(timeout time.Duration) error {
	wp.mu.Lock()
	if !wp.started {
		wp.mu.Unlock()
		return nil
	}
	wp.mu.Unlock()

	fmt.Println("Initiating worker pool shutdown...")

	wp.cancel()

	close(wp.taskQueue)

	done := make(chan struct{})
	go func() {
		wp.wg.Wait()
		close(done)
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-done:
		fmt.Println("Worker pool shutdown complete")
		return nil
	case <-timer.C:
		fmt.Println("Worker pool shutdown timeout")
		return fmt.Errorf("shutdown timeout after %v", timeout)
	}
}

