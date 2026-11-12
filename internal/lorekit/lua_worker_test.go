package lorekit

import (
	"strings"
	"testing"
	"time"

	rt "github.com/arnodel/golua/runtime"
)

func TestLuaWorkerSerializesJobs(t *testing.T) {
	vm := NewLuaRuntime(nil)
	started := make(chan struct{})
	release := make(chan struct{})
	secondStarted := make(chan struct{})
	vm.r.SetEnvGoFunc(vm.r.GlobalEnv(), "hold", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		close(started)
		<-release
		return c.Next(), nil
	}, 0, false)
	vm.r.SetEnvGoFunc(vm.r.GlobalEnv(), "second_started", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		close(secondStarted)
		return c.Next(), nil
	}, 0, false)
	if err := vm.Load(`return {profiles={p={maildir="/tmp"}},on_reply=function(profile,parent,reply)
		if parent.subject == "first" then hold() else second_started() end
	end}`); err != nil {
		t.Fatal(err)
	}
	worker := NewLuaWorker(vm)
	defer worker.Close()

	firstDone := make(chan error, 1)
	go func() {
		_, err := worker.CallOnReply("p", Mail{Subject: "first"}, Mail{})
		firstDone <- err
	}()
	<-started

	secondDone := make(chan error, 1)
	go func() {
		_, err := worker.CallOnReply("p", Mail{Subject: "second"}, Mail{})
		secondDone <- err
	}()
	select {
	case <-secondStarted:
		t.Fatal("second job entered Lua while first job was running")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first job: %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second job: %v", err)
	}
	select {
	case <-secondStarted:
	default:
		t.Fatal("second job did not run")
	}
}

func TestLuaWorkerEmitsCorrelatedEvents(t *testing.T) {
	vm := NewLuaRuntime(nil)
	if err := vm.Load(`return {profiles={p={maildir="/tmp",on_fetch=function()
		status(2, 4, "downloading")
		status("fetching things")
		event("custom", {value=42})
		return false
	end}}}`); err != nil {
		t.Fatal(err)
	}
	worker := NewLuaWorker(vm)
	defer worker.Close()
	if _, err := worker.FetchAndIndex(nil, "p", "/tmp", nil); err != nil {
		t.Fatal(err)
	}

	var jobID uint64
	for i := 0; i < 3; i++ {
		var event LuaEvent
		select {
		case event = <-worker.Events():
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for Lua event")
		}
		if jobID == 0 {
			jobID = event.JobID
		} else if event.JobID != jobID {
			t.Fatalf("event job ID = %d, want %d", event.JobID, jobID)
		}
		switch i {
		case 0:
			if event.Progress == nil || event.Progress.Done != 2 || event.Progress.Total == nil || *event.Progress.Total != 4 || event.Progress.Note != "downloading" {
				t.Fatalf("progress = %#v", event.Progress)
			}
		case 1:
			if event.Event == nil || statusTextForTest(*event.Event) != "fetching things" {
				t.Fatalf("status event = %#v", event.Event)
			}
		case 2:
			if event.Event == nil || event.Event.Method != "custom" {
				t.Fatalf("custom event = %#v", event.Event)
			}
		}
	}
}

func statusTextForTest(event Event) string {
	data, _ := event.Data.(map[string]any)
	text, _ := data["text"].(string)
	return text
}

func TestLuaWorkerInteractiveCommandResumesJob(t *testing.T) {
	vm := NewLuaRuntime(nil)
	afterExec := make(chan struct{})
	release := make(chan struct{})
	vm.r.SetEnvGoFunc(vm.r.GlobalEnv(), "after_exec", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		close(afterExec)
		<-release
		return c.Next(), nil
	}, 0, false)
	root := t.TempDir()
	if err := vm.Load(`return {profiles={p={maildir="` + root + `"}},on_send=function()
		local result = sh({"credential-helper"}, {interactive=true})
		if not result.ok or result.stdout ~= "secret" then error("bad credential result") end
		after_exec()
		return true
	end}`); err != nil {
		t.Fatal(err)
	}
	worker := NewLuaWorker(vm)
	defer worker.Close()

	type sendResult struct {
		ok  bool
		err error
	}
	done := make(chan sendResult, 1)
	go func() {
		_, ok, err := worker.SendMail("p", Mail{From: "A <a@b>", To: "C <c@d>", Subject: "s", MessageID: "<worker@id>", BodyText: "body", Headers: map[string]string{}})
		done <- sendResult{ok: ok, err: err}
	}()

	var request ExecRequest
	select {
	case request = <-worker.ExecRequests():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for exec request")
	}
	if request.JobID == 0 || request.Command == nil || request.Command.Args[0] != "credential-helper" {
		t.Fatalf("exec request = %#v", request)
	}
	request.Reply <- ExecResult{Stdout: "secret"}
	<-afterExec
	select {
	case result := <-done:
		t.Fatalf("send finished before the rest of its hook: %#v", result)
	default:
	}
	close(release)
	select {
	case result := <-done:
		if result.err != nil || !result.ok {
			t.Fatalf("send = %#v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("send did not finish")
	}
}

func TestLuaWorkerCloseInterruptsInteractiveRequest(t *testing.T) {
	vm := NewLuaRuntime(nil)
	if err := vm.Load(`return {profiles={p={maildir="/tmp"}},on_send=function()
		local result = sh({"credential-helper"}, {interactive=true})
		return result.ok
	end}`); err != nil {
		t.Fatal(err)
	}
	worker := NewLuaWorker(vm)
	done := make(chan error, 1)
	go func() {
		_, _, err := worker.SendMail("p", Mail{})
		done <- err
	}()
	select {
	case <-worker.ExecRequests():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for exec request")
	}
	worker.Close()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "closed") {
			t.Fatalf("send error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("interactive send remained blocked after Close")
	}
	if _, _, err := worker.SendMail("p", Mail{}); err == nil {
		t.Fatal("job submitted to closed worker succeeded")
	}
}
