package main

import (
	"testing"

	"sookit/internal/queue"
)

func TestPendingTaskCountExcludesFailedCards(t *testing.T) {
	tasks := []queue.TaskSnapshot{
		{TaskID: "a", Status: queue.TaskStatusFailed},
		{TaskID: "b", Status: queue.TaskStatusCompleted},
	}
	if n := pendingTaskCount(tasks); n != 0 {
		t.Fatalf("failed/completed counted as pending: %d", n)
	}
	tasks = append(tasks,
		queue.TaskSnapshot{TaskID: "c", Status: queue.TaskStatusRunning},
		queue.TaskSnapshot{TaskID: "d", Status: queue.TaskStatusWaiting},
		queue.TaskSnapshot{TaskID: "e", Status: queue.TaskStatusPaused},
	)
	if n := pendingTaskCount(tasks); n != 3 {
		t.Fatalf("pending = %d, want 3", n)
	}
}
