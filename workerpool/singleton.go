package workerpool

import (
	"context"
	"fmt"
	"sync"
)


type SingletonManager struct {
	runners sync.Map 
}

// singletonRunner 为每个任务维护一个独立的执行器
type singletonRunner struct {
	jobID   string
	taskCh  chan Task          // 任务通道
	limiter chan struct{}      // 限制器，确保同时只有一个任务运行
	wg      sync.WaitGroup     // 等待任务完成
	ctx     context.Context    // 控制生命周期
	cancel  context.CancelFunc // 取消函数
}

// NewSingletonManager 创建新的单例管理器
func NewSingletonManager() *SingletonManager {
	return &SingletonManager{}
}

// Submit 提交任务
func (sm *SingletonManager) Submit(jobID string, task Task) bool {
	runner := sm.getOrCreateRunner(jobID)

	select {
	case runner.limiter <- struct{}{}:
		select {
		case runner.taskCh <- task:
			return true
		case <-runner.ctx.Done():
			<-runner.limiter 
			return false
		}
	default:
		fmt.Printf("Job %s is already running, skipped\n", jobID)
		return false
	}
}

// SubmitWait 提交任务
func (sm *SingletonManager) SubmitWait(jobID string, task Task) bool {
	runner := sm.getOrCreateRunner(jobID)

	select {
	case runner.limiter <- struct{}{}:
		select {
		case runner.taskCh <- task:
			return true
		case <-runner.ctx.Done():
			<-runner.limiter
			return false
		}
	case <-runner.ctx.Done():
		return false
	}
}

// getOrCreateRunner 获取或创建任务的 runner
func (sm *SingletonManager) getOrCreateRunner(jobID string) *singletonRunner {
	if val, ok := sm.runners.Load(jobID); ok {
		return val.(*singletonRunner)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runner := &singletonRunner{
		jobID:   jobID,
		taskCh:  make(chan Task, 10),
		limiter: make(chan struct{}, 1), 
		ctx:     ctx,
		cancel:  cancel,
	}

	actual, loaded := sm.runners.LoadOrStore(jobID, runner)
	if loaded {
		cancel() 
		return actual.(*singletonRunner)
	}

	runner.wg.Add(1)
	go runner.run()

	fmt.Printf("Singleton runner created for job %s\n", jobID)
	return runner
}

// run 运行单例任务执行器
func (sr *singletonRunner) run() {
	defer sr.wg.Done()
	fmt.Printf("Singleton runner for job %s started\n", sr.jobID)

	for {
		select {
		case task, ok := <-sr.taskCh:
			if !ok {
				fmt.Printf("Singleton runner for job %s: channel closed\n", sr.jobID)
				return
			}

			sr.executeTask(task)

			<-sr.limiter

		case <-sr.ctx.Done():
			fmt.Printf("Singleton runner for job %s: shutdown\n", sr.jobID)
			return
		}
	}
}

// executeTask 执行单个任务
func (sr *singletonRunner) executeTask(task Task) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("Singleton job %s panicked: %v\n", sr.jobID, r)
		}
	}()

	fmt.Printf("Singleton job %s: executing task %s\n", sr.jobID, task.ID)

	taskCtx, cancel := context.WithCancel(sr.ctx)
	defer cancel()

	if err := task.Job(taskCtx); err != nil {
		fmt.Printf("Singleton job %s: task failed: %v\n", sr.jobID, err)
	} else {
		fmt.Printf("Singleton job %s: task completed\n", sr.jobID)
	}
}

// Shutdown 关闭单例管理器
func (sm *SingletonManager) Shutdown() {
	fmt.Println("Shutting down singleton manager...")

	sm.runners.Range(func(key, value interface{}) bool {
		runner := value.(*singletonRunner)
		runner.cancel()
		close(runner.taskCh)
		return true
	})

	sm.runners.Range(func(key, value interface{}) bool {
		runner := value.(*singletonRunner)
		runner.wg.Wait()
		return true
	})

	fmt.Println("Singleton manager shutdown complete")
}

