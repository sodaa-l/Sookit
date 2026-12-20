package queue

import "sync"

type subscriber struct {
	id int
	fn func(Event)
}

// eventQueue is an unbounded, ordered FIFO with one dispatcher goroutine.
// Manager state mutations append events while holding m.mu (locking ev.mu
// inside), and the dispatcher calls subscribers without any Manager lock or
// ev.mu held. This keeps event order deterministic and makes it safe for a
// subscriber to call back into the Manager (for example to fetch a snapshot).
type eventQueue struct {
	mu      sync.Mutex
	cond    *sync.Cond
	subs    []subscriber
	nextID  int
	items   []Event
	closing bool
	done    chan struct{}
}

func newEventQueue() *eventQueue {
	q := &eventQueue{done: make(chan struct{})}
	q.cond = sync.NewCond(&q.mu)
	go q.loop()
	return q
}

func (q *eventQueue) subscribe(fn func(Event)) func() {
	if fn == nil {
		return func() {}
	}
	q.mu.Lock()
	q.nextID++
	id := q.nextID
	if !q.closing {
		q.subs = append(q.subs, subscriber{id: id, fn: fn})
	}
	q.mu.Unlock()
	return func() {
		q.mu.Lock()
		for i, s := range q.subs {
			if s.id == id {
				q.subs = append(q.subs[:i], q.subs[i+1:]...)
				break
			}
		}
		q.mu.Unlock()
	}
}

func (q *eventQueue) enqueue(ev Event) {
	q.mu.Lock()
	if !q.closing {
		q.items = append(q.items, ev)
		q.cond.Signal()
	}
	q.mu.Unlock()
}

func (q *eventQueue) loop() {
	defer close(q.done)
	for {
		q.mu.Lock()
		for len(q.items) == 0 && !q.closing {
			q.cond.Wait()
		}
		if len(q.items) == 0 && q.closing {
			q.mu.Unlock()
			return
		}
		ev := q.items[0]
		q.items[0] = Event{}
		q.items = q.items[1:]
		if len(q.items) == 0 {
			q.items = nil
		}
		subs := append([]subscriber(nil), q.subs...)
		q.mu.Unlock()
		for _, s := range subs {
			invokeSubscriber(s.fn, ev)
		}
	}
}

func invokeSubscriber(fn func(Event), ev Event) {
	defer func() { _ = recover() }()
	fn(ev)
}

// close makes the dispatcher drain already queued events and exit. It does not
// wait for the dispatcher, so a subscriber may close the Manager without
// deadlocking itself; callbacks are invoked on a separate goroutine anyway.
func (q *eventQueue) close() {
	q.mu.Lock()
	if !q.closing {
		q.closing = true
		q.cond.Broadcast()
	}
	q.mu.Unlock()
}
