package lorekit

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"
)

var errLuaWorkerClosed = errors.New("lua worker is closed")

// LuaEvent is an asynchronous notice correlated with the job that produced it.
// Exactly one of Progress or Event is set.
type LuaEvent struct {
	JobID    uint64
	Progress *Progress
	Event    *Event
}

// ExecRequest asks a frontend to run an interactive command on behalf of the
// Lua worker. Command ownership transfers to the receiver until it sends one
// result on Reply. Reply is buffered so completion never depends on the Lua
// worker already being scheduled.
type ExecRequest struct {
	JobID   uint64
	Command *exec.Cmd
	Reply   chan ExecResult
}

type luaJobKind int

const (
	luaJobFetch luaJobKind = iota
	luaJobReply
	luaJobSend
	luaJobMenuAction
)

type luaJob struct {
	id        uint64
	kind      luaJobKind
	ctx       context.Context
	label     string
	maildir   string
	message   Mail
	parent    Mail
	menu      string
	sequence  []string
	selection MessageActionContext
	progress  ProgressSink
	reply     chan luaResult
}

type luaResult struct {
	mail    Mail
	ok      bool
	indexed int
	menu    MenuActionResult
	err     error
}

// LuaWorker is the sole owner of a LuaRuntime after construction. Jobs are
// executed sequentially by one goroutine. Public methods submit typed jobs over
// a channel and wait on a per-job buffered reply; callers in a TUI must invoke
// them from tea.Cmd goroutines, never from Bubble Tea's Update method.
type LuaWorker struct {
	jobs   chan luaJob
	events chan LuaEvent
	execs  chan ExecRequest
	stop   chan struct{}
	done   chan struct{}

	nextID atomic.Uint64
	once   sync.Once
	mu     sync.RWMutex
	closed bool

	profileOrder []string
}

// NewLuaWorker transfers ownership of vm to a new worker goroutine. The caller
// must finish configuration and all direct VM access before calling this.
func NewLuaWorker(vm *LuaRuntime) *LuaWorker {
	w := &LuaWorker{
		jobs:         make(chan luaJob, 16),
		events:       make(chan LuaEvent, 32),
		execs:        make(chan ExecRequest, 1),
		stop:         make(chan struct{}),
		done:         make(chan struct{}),
		profileOrder: vm.ProfileOrder(),
	}
	go w.run(vm)
	return w
}

// Events returns the asynchronous status/progress stream. Delivery is
// best-effort so a slow frontend cannot stall Lua execution.
func (w *LuaWorker) Events() <-chan LuaEvent { return w.events }

// ExecRequests returns reliable interactive command requests. Every received
// request must receive exactly one ExecResult, including frontend failures.
func (w *LuaWorker) ExecRequests() <-chan ExecRequest { return w.execs }

// ProfileOrder returns the immutable configuration snapshot captured when the
// worker took ownership; it does not call into the VM.
func (w *LuaWorker) ProfileOrder() []string {
	return append([]string(nil), w.profileOrder...)
}

// Close rejects new jobs, interrupts pending interactive requests, drains
// queued jobs, and closes the VM after the running job returns. Lua hooks and
// non-interactive external commands are not preempted.
func (w *LuaWorker) Close() {
	w.once.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.stop)
		close(w.jobs)
		w.mu.Unlock()
	})
	<-w.done
}

func (w *LuaWorker) run(vm *LuaRuntime) {
	defer close(w.done)
	defer close(w.execs)
	defer close(w.events)
	defer vm.Close()

	for job := range w.jobs {
		select {
		case <-w.stop:
			job.reply <- luaResult{err: errLuaWorkerClosed}
			continue
		default:
		}
		job.reply <- w.execute(vm, job)
	}
}

func (w *LuaWorker) execute(vm *LuaRuntime, job luaJob) (result luaResult) {
	previousProgress, previousEvents, previousInteractive := vm.progress, vm.events, vm.interactive
	defer func() {
		vm.progress, vm.events, vm.interactive = previousProgress, previousEvents, previousInteractive
	}()

	vm.progress = func(progress Progress) {
		copy := progress
		w.emit(LuaEvent{JobID: job.id, Progress: &copy})
		if job.progress != nil {
			job.progress(progress)
		}
	}
	vm.events = func(event Event) {
		copy := event
		w.emit(LuaEvent{JobID: job.id, Event: &copy})
	}
	vm.interactive = func(command *exec.Cmd) ExecResult {
		request := ExecRequest{JobID: job.id, Command: command, Reply: make(chan ExecResult, 1)}
		select {
		case w.execs <- request:
		case <-w.stop:
			return ExecResult{ExitCode: -1, Stderr: "sh: " + errLuaWorkerClosed.Error()}
		}
		select {
		case result := <-request.Reply:
			return result
		case <-w.stop:
			return ExecResult{ExitCode: -1, Stderr: "sh: " + errLuaWorkerClosed.Error()}
		}
	}

	switch job.kind {
	case luaJobFetch:
		result.indexed, result.err = vm.FetchAndIndex(job.ctx, job.label, job.maildir, nil)
	case luaJobReply:
		result.mail, result.err = vm.CallOnReply(job.label, job.parent, job.message)
	case luaJobSend:
		result.mail, result.ok, result.err = vm.SendMail(job.label, job.message)
	case luaJobMenuAction:
		result.menu, result.err = vm.RunMenuAction(job.menu, job.sequence, job.selection)
	default:
		result.err = errors.New("lua worker: unknown job")
	}
	return result
}

func (w *LuaWorker) emit(event LuaEvent) {
	select {
	case w.events <- event:
	default:
		// Progress and status are advisory; terminal job replies and exec
		// requests use their own reliable channels.
	}
}

func (w *LuaWorker) submit(job luaJob) (luaResult, error) {
	job.id = w.nextID.Add(1)
	job.reply = make(chan luaResult, 1)

	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return luaResult{}, errLuaWorkerClosed
	}
	select {
	case w.jobs <- job:
	case <-w.stop:
		w.mu.RUnlock()
		return luaResult{}, errLuaWorkerClosed
	}
	w.mu.RUnlock()

	select {
	case result := <-job.reply:
		return result, result.err
	case <-w.stop:
		return luaResult{}, errLuaWorkerClosed
	}
}

func (w *LuaWorker) FetchAndIndex(ctx context.Context, label, maildir string, progress ProgressSink) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	result, err := w.submit(luaJob{kind: luaJobFetch, ctx: ctx, label: label, maildir: maildir, progress: progress})
	return result.indexed, err
}

func (w *LuaWorker) CallOnReply(label string, parent, reply Mail) (Mail, error) {
	result, err := w.submit(luaJob{kind: luaJobReply, label: label, parent: parent, message: reply})
	if err != nil {
		return reply, err
	}
	return result.mail, nil
}

func (w *LuaWorker) SendMail(label string, message Mail) (Mail, bool, error) {
	result, err := w.submit(luaJob{kind: luaJobSend, label: label, message: message})
	if err != nil {
		return message, false, err
	}
	return result.mail, result.ok, nil
}

func (w *LuaWorker) RunMenuAction(menu string, sequence []string, selection MessageActionContext) (MenuActionResult, error) {
	result, err := w.submit(luaJob{kind: luaJobMenuAction, menu: menu, sequence: append([]string(nil), sequence...), selection: selection})
	return result.menu, err
}
