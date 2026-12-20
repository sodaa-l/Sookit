package queue

import (
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrencyLimitAndFIFO(t *testing.T) {
	m, _ := newTestManager(t, 2)
	gates := []chan struct{}{make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})}
	started := make(chan int, 8)
	var current, maxSeen int32
	makeExec := func(i int) Executor {
		return func(ctx *TaskContext) error {
			n := atomic.AddInt32(&current, 1)
			for {
				old := atomic.LoadInt32(&maxSeen)
				if n <= old || atomic.CompareAndSwapInt32(&maxSeen, old, n) {
					break
				}
			}
			started <- i
			<-gates[i]
			atomic.AddInt32(&current, -1)
			return nil
		}
	}

	ids := make([]string, 4)
	for i := 0; i < 4; i++ {
		snap, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: fmt.Sprintf("task-%d", i), Executor: makeExec(i)})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = snap.TaskID
	}

	order := make([]int, 0, 4)
	for i := 0; i < 2; i++ {
		select {
		case idx := <-started:
			order = append(order, idx)
		case <-time.After(3 * time.Second):
			t.Fatalf("timeout waiting for initial task start; started=%v", order)
		}
	}
	if !((order[0] == 0 && order[1] == 1) || (order[0] == 1 && order[1] == 0)) {
		t.Fatalf("initial started = %v, want tasks 0 and 1", order)
	}

	act := m.Active()
	if len(act) != 4 {
		t.Fatalf("active len = %d, want 4", len(act))
	}
	for i, wantID := range ids {
		if act[i].TaskID != wantID {
			t.Errorf("active[%d] id = %s, want %s (insertion order)", i, act[i].TaskID, wantID)
		}
	}
	if act[0].Status != TaskStatusRunning || act[1].Status != TaskStatusRunning {
		t.Errorf("first two statuses = %s,%s, want running,running", act[0].Status, act[1].Status)
	}
	if act[2].Status != TaskStatusWaiting || act[3].Status != TaskStatusWaiting {
		t.Errorf("last two statuses = %s,%s, want waiting,waiting", act[2].Status, act[3].Status)
	}

	// Release task 0: FIFO says task 2 (the first waiting one) starts next.
	close(gates[0])
	select {
	case idx := <-started:
		order = append(order, idx)
		if idx != 2 {
			t.Fatalf("after releasing task 0, started task %d, want waiting task 2", idx)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for queued task 2 to start")
	}
	if got := taskByID(t, m.Completed(), ids[0]).Status; got != TaskStatusCompleted {
		t.Errorf("task 0 status = %s, want completed", got)
	}

	close(gates[1])
	select {
	case idx := <-started:
		order = append(order, idx)
		if idx != 3 {
			t.Fatalf("after releasing task 1, started task %d, want waiting task 3", idx)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for queued task 3 to start")
	}
	close(gates[2])
	close(gates[3])
	waitFor(t, 8*time.Second, "all four tasks completed", func() bool {
		return len(m.Completed()) == 4 && len(m.Active()) == 0
	})
	if got := atomic.LoadInt32(&maxSeen); got != 2 {
		t.Errorf("max concurrent executors = %d, want 2", got)
	}
	if got := atomic.LoadInt32(&current); got != 0 {
		t.Errorf("current executors after completion = %d, want 0", got)
	}
	completed := m.Completed()
	for _, id := range ids {
		if s := taskByID(t, completed, id); s.Status != TaskStatusCompleted || s.Progress != 100 {
			t.Errorf("completed snapshot %s = status %s progress %v", id, s.Status, s.Progress)
		}
	}
	if len(order) != 4 || order[2] != 2 || order[3] != 3 {
		t.Errorf("start order = %v, want first two {0,1} then 2,3", order)
	}
}

func TestFailedTaskReleasesSlotAndRemove(t *testing.T) {
	m, _ := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()

	failed, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "will-fail", Executor: func(ctx *TaskContext) error {
		return errors.New("boom")
	}})
	if err != nil {
		t.Fatal(err)
	}

	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	second, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "second", Executor: func(ctx *TaskContext) error {
		started <- struct{}{}
		<-gate
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("failed task did not release its concurrency slot")
	}
	fe := waitFailedEvent(t, c, failed.TaskID)
	if fe.Task.Status != TaskStatusFailed || fe.Task.Error != "boom" {
		t.Errorf("failed event snapshot = %+v", fe.Task)
	}
	act := m.Active()
	if len(act) != 2 {
		t.Fatalf("active len = %d, want failed + running", len(act))
	}
	first := act[0]
	if first.TaskID != failed.TaskID || first.Status != TaskStatusFailed || first.Error != "boom" {
		t.Errorf("failed task snapshot = %+v", first)
	}
	if act[1].TaskID != second.TaskID || act[1].Status != TaskStatusRunning {
		t.Errorf("second task snapshot = %+v", act[1])
	}
	if len(m.Completed()) != 0 {
		t.Errorf("failed task must not be completed: %+v", m.Completed())
	}
	sawErrorLog := false
	for _, ev := range c.snapshot() {
		if ev.Type == EventTaskLog && ev.TaskID == failed.TaskID && ev.Message == "错误: boom" {
			sawErrorLog = true
		}
	}
	if !sawErrorLog {
		t.Errorf("expected error log event '错误: boom' before task_failed")
	}

	close(gate)
	waitCompletedEvent(t, c, second.TaskID)
	act = m.Active()
	if len(act) != 1 || act[0].TaskID != failed.TaskID || act[0].Status != TaskStatusFailed {
		t.Fatalf("after second completes, active = %+v, want only failed task", act)
	}
	if !m.Remove(failed.TaskID) {
		t.Fatal("Remove(failed) = false, want true")
	}
	if m.Remove(failed.TaskID) {
		t.Fatal("second Remove(failed) = true, want false")
	}
	if len(m.Active()) != 0 {
		t.Errorf("active after removing failed task = %+v", m.Active())
	}
	if !m.RemoveCompleted(second.TaskID) {
		t.Fatal("RemoveCompleted(second) = false, want true")
	}
	if len(m.Completed()) != 0 {
		t.Errorf("completed after remove = %+v", m.Completed())
	}
}

func TestSetMaxConcurrentZeroPreventsStart(t *testing.T) {
	m, _ := newTestManager(t, 0)
	if got := m.MaxConcurrent(); got != DefaultMaxConcurrent {
		t.Fatalf("default MaxConcurrent = %d, want %d", got, DefaultMaxConcurrent)
	}
	c := collectEvents(m)
	defer c.stop()
	m.SetMaxConcurrent(0)
	started := make(chan struct{}, 1)
	snap, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "queued", Executor: func(ctx *TaskContext) error {
		started <- struct{}{}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
		t.Fatal("task started while MaxConcurrent was 0")
	case <-time.After(120 * time.Millisecond):
	}
	act := m.Active()
	if len(act) != 1 || act[0].Status != TaskStatusWaiting {
		t.Fatalf("active = %+v, want waiting task", act)
	}
	m.SetMaxConcurrent(1)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("task did not start after raising MaxConcurrent")
	}
	waitCompletedEvent(t, c, snap.TaskID)
}

func TestEventsAndContextProgress(t *testing.T) {
	m, _ := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()

	afterFirst := make(chan struct{})
	continueCh := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType: TaskTypeYTDLP,
		Title:    "progress-test",
		Executor: func(ctx *TaskContext) error {
			ctx.Log("[download]  14.1% of ~   1.12GiB at 4.42MiB/s ETA 03:52 (frag 142/1004)")
			close(afterFirst)
			<-continueCh
			ctx.Log("[download]  20.0% of 100MiB at 2.00MiB/s ETA Unknown (frag 20/100)")
			ctx.SetProgress(55.5, "合并中")
			ctx.SetProgressDetails(Progress{Percent: 66, HasPercent: true, Speed: "3.00MiB/s", HasSpeed: true, ETA: "00:05", Size: "100MiB", Text: "后处理"})
			ctx.Log("[youtube] ignored non-progress line")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-afterFirst:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not log first progress line")
	}
	waitFor(t, 3*time.Second, "first parsed progress", func() bool {
		cur, ok := m.Get(snap.TaskID)
		return ok && cur.Status == TaskStatusRunning && cur.ETA == "03:52" && approxEqual(cur.Progress, float64(142)/1004*100)
	})
	cur, _ := m.Get(snap.TaskID)
	if cur.Speed != "4.42MiB/s" || cur.Size != "1.12GiB" {
		t.Errorf("first progress speed/size = %q/%q", cur.Speed, cur.Size)
	}
	close(continueCh)
	waitCompletedEvent(t, c, snap.TaskID)

	var progressEvents []TaskSnapshot
	var logs []string
	var order []EventType
	for _, ev := range c.snapshot() {
		if ev.TaskID != snap.TaskID {
			continue
		}
		order = append(order, ev.Type)
		if ev.Type == EventTaskProgress {
			progressEvents = append(progressEvents, ev.Task)
		}
		if ev.Type == EventTaskLog {
			logs = append(logs, ev.Message)
		}
	}
	if len(progressEvents) != 4 {
		t.Fatalf("progress events = %d, want 4: %+v", len(progressEvents), progressEvents)
	}
	p0 := progressEvents[0]
	if p0.ETA != "03:52" || p0.Speed != "4.42MiB/s" || p0.Size != "1.12GiB" || !approxEqual(p0.Progress, float64(142)/1004*100) {
		t.Errorf("first progress event = %+v", p0)
	}
	p1 := progressEvents[1]
	if p1.ETA != "" || p1.Speed != "2.00MiB/s" || p1.Size != "100MiB" || !approxEqual(p1.Progress, 20) {
		t.Errorf("second progress event (ETA must clear, speed replace) = %+v", p1)
	}
	p2 := progressEvents[2]
	if !approxEqual(p2.Progress, 55.5) || p2.ProgressText != "合并中" || p2.ETA != "" || p2.Speed != "2.00MiB/s" {
		t.Errorf("SetProgress event = %+v", p2)
	}
	p3 := progressEvents[3]
	if !approxEqual(p3.Progress, 66) || p3.Speed != "3.00MiB/s" || p3.ETA != "00:05" || p3.Size != "100MiB" || p3.ProgressText != "后处理" {
		t.Errorf("SetProgressDetails event = %+v", p3)
	}
	if len(logs) != 3 {
		t.Errorf("log events = %d, want 3: %q", len(logs), logs)
	}
	if logs[len(logs)-1] != "[youtube] ignored non-progress line" {
		t.Errorf("last log = %q", logs[len(logs)-1])
	}
	// Event order: added, updated(running), started, ..., removed, completed.
	if len(order) < 5 || order[0] != EventTaskAdded || order[len(order)-2] != EventTaskRemoved || order[len(order)-1] != EventTaskCompleted {
		t.Errorf("lifecycle event order = %v", order)
	}
	hasUpdated := false
	for _, typ := range order {
		if typ == EventTaskUpdated {
			hasUpdated = true
		}
	}
	if !hasUpdated {
		t.Error("expected EventTaskUpdated alongside EventTaskProgress")
	}
	last := c.snapshot()[len(c.snapshot())-1]
	if last.Type != EventTaskCompleted || last.Task.Status != TaskStatusCompleted || last.Task.Progress != 100 || last.Task.Speed != "" || last.Task.ETA != "" {
		t.Errorf("completion event = %+v", last)
	}
}

func TestFFmpegContextUsesDurationHeaderFallback(t *testing.T) {
	m, _ := newTestManager(t, 1)
	c := collectEvents(m)
	defer c.stop()
	logged := make(chan struct{})
	continueCh := make(chan struct{})
	snap, err := m.AddTask(TaskSpec{
		TaskType: TaskTypeFFMPEG,
		Title:    "ffmpeg-context",
		Executor: func(ctx *TaskContext) error {
			ctx.Log("Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'a.mp4':")
			ctx.Log("  Duration: 00:00:10.00, start: 0.000000, bitrate: 100 kb/s")
			ctx.Log("frame=  120 fps=30 q=28.0 size=    1024kB time=00:00:04.00 bitrate= 1.0kbits/s speed=2.0x")
			close(logged)
			<-continueCh
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-logged:
	case <-time.After(3 * time.Second):
		t.Fatal("ffmpeg task did not log")
	}
	waitFor(t, 3*time.Second, "ffmpeg parsed progress from Duration header", func() bool {
		cur, ok := m.Get(snap.TaskID)
		return ok && cur.Status == TaskStatusRunning && approxEqual(cur.Progress, 40) && cur.Speed == "2.0x" && cur.ETA == "00:03"
	})
	close(continueCh)
	waitCompletedEvent(t, c, snap.TaskID)
}

func TestSubscribeUnsubscribe(t *testing.T) {
	m, _ := newTestManager(t, 1)
	c := collectEvents(m)
	snap1, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "first", Executor: func(ctx *TaskContext) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	c.wait(t, 3*time.Second, "first task added", func(ev Event) bool {
		return ev.Type == EventTaskAdded && ev.TaskID == snap1.TaskID
	})
	c.wait(t, 3*time.Second, "first task completed", func(ev Event) bool {
		return ev.Type == EventTaskCompleted && ev.TaskID == snap1.TaskID
	})
	c.stop()
	// All events of the first task were delivered to the subscriber before it
	// unsubscribed; nothing from the second task may reach it.
	before := len(c.snapshot())
	snap2, err := m.AddTask(TaskSpec{TaskType: TaskTypeFFMPEG, Title: "second", Executor: func(ctx *TaskContext) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, 3*time.Second, "second task completes without subscriber", func() bool {
		for _, s := range m.Completed() {
			if s.TaskID == snap2.TaskID {
				return true
			}
		}
		return false
	})
	time.Sleep(50 * time.Millisecond)
	if got := len(c.snapshot()); got != before {
		t.Errorf("events collected after unsubscribe = %d -> %d, want no growth", before, got)
	}
}
