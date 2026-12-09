package positions_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

func TestWorker_DuplicateTickDoesNotEnqueueTwice(t *testing.T) {
	d := newDeps(t)
	t1 := stale(uuid.New())

	calls := make(chan struct{}, 8)
	release := make(chan struct{})
	d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return([]trip.StaleTrip{t1}, nil).AnyTimes()
	d.pusher.EXPECT().RequestPosition(gomock.Any(), t1.ID, t1.DriverID).DoAndReturn(
		func(_ context.Context, _, _ uuid.UUID) error {
			calls <- struct{}{}
			<-release
			return nil
		},
	).Times(1)

	w := newWorker(t, d, 1, 4)
	w.Start(context.Background())
	defer func() { _ = w.Stop(context.Background()) }()

	d.tick.Tick()
	waitResult(t, d.results, "queued")
	waitSignal(t, calls, "first push")

	d.tick.Tick()
	waitResult(t, d.results, "duplicate")
	if len(calls) != 0 {
		t.Fatal("second tick sent a duplicate push")
	}

	close(release)
	waitRequest(t, d.requests, "success")
}

func TestWorker_PositionCancelsQueuedRequest(t *testing.T) {
	d := newDeps(t)
	blocker := stale(uuid.New())
	target := stale(uuid.New())

	gomock.InOrder(
		d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return([]trip.StaleTrip{blocker}, nil),
		d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return([]trip.StaleTrip{target}, nil),
	)

	calls := make(chan struct{}, 8)
	release := make(chan struct{})
	d.pusher.EXPECT().RequestPosition(gomock.Any(), blocker.ID, blocker.DriverID).DoAndReturn(
		func(_ context.Context, _, _ uuid.UUID) error {
			calls <- struct{}{}
			<-release
			return nil
		},
	).Times(1)

	w := newWorker(t, d, 1, 4)
	w.Start(context.Background())
	defer func() { _ = w.Stop(context.Background()) }()

	d.tick.Tick()
	waitResult(t, d.results, "queued")
	waitSignal(t, calls, "first push")

	d.tick.Tick()
	waitResult(t, d.results, "queued")

	w.Cancel(target.ID)

	close(release)
	waitRequest(t, d.requests, "success")
	waitRequest(t, d.requests, "cancelled")
	if len(calls) != 0 {
		t.Fatal("cancelled trip was sent to Push Service")
	}
}

func TestWorker_OverflowDropsWithoutBlockingScanner(t *testing.T) {
	d := newDeps(t)
	blocker := stale(uuid.New())
	first := stale(uuid.New())
	second := stale(uuid.New())

	gomock.InOrder(
		d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return([]trip.StaleTrip{blocker}, nil),
		d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return([]trip.StaleTrip{first, second}, nil),
	)

	release := make(chan struct{})
	d.pusher.EXPECT().RequestPosition(gomock.Any(), blocker.ID, blocker.DriverID).DoAndReturn(
		func(context.Context, uuid.UUID, uuid.UUID) error {
			<-release
			return nil
		},
	).Times(1)
	d.pusher.EXPECT().RequestPosition(gomock.Any(), first.ID, first.DriverID).Return(nil).Times(1)

	w := newWorker(t, d, 1, 1)
	w.Start(context.Background())
	defer func() { _ = w.Stop(context.Background()) }()

	d.tick.Tick()
	waitResult(t, d.results, "queued")

	d.tick.Tick()
	waitResult(t, d.results, "queued")
	waitResult(t, d.results, "dropped")

	close(release)
	waitRequest(t, d.requests, "success")
	waitRequest(t, d.requests, "success")
}

func TestWorker_FixedPoolAndPushError(t *testing.T) {
	d := newDeps(t)
	const total = 8
	trips := make([]trip.StaleTrip, total)
	for i := range trips {
		trips[i] = stale(uuid.New())
	}
	failed := trips[3].ID

	d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return(trips, nil).Times(1)

	var active, maximum int64
	release := make(chan struct{})
	started := make(chan struct{}, total)
	d.pusher.EXPECT().RequestPosition(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, id, _ uuid.UUID) error {
			current := atomic.AddInt64(&active, 1)
			for {
				old := atomic.LoadInt64(&maximum)
				if current <= old || atomic.CompareAndSwapInt64(&maximum, old, current) {
					break
				}
			}
			started <- struct{}{}
			<-release
			atomic.AddInt64(&active, -1)
			if id == failed {
				return errPush
			}
			return nil
		},
	).Times(total)

	w := newWorker(t, d, 4, 16)
	w.Start(context.Background())
	defer func() { _ = w.Stop(context.Background()) }()

	d.tick.Tick()
	for i := 0; i < 4; i++ {
		waitSignal(t, started, "worker to start")
	}
	if got := atomic.LoadInt64(&maximum); got != 4 {
		t.Fatalf("max concurrent pushes = %d, want 4", got)
	}

	close(release)
	successes, errors := 0, 0
	for i := 0; i < total; i++ {
		switch waitAnyRequest(t, d.requests) {
		case "success":
			successes++
		case "error":
			errors++
		default:
			t.Fatal("unexpected position request result")
		}
	}
	if successes != total-1 || errors != 1 {
		t.Fatalf("results = %d success / %d error, want %d / 1", successes, errors, total-1)
	}
	if got := atomic.LoadInt64(&maximum); got != 4 {
		t.Fatalf("max concurrent pushes = %d, want 4", got)
	}
}

func TestWorker_StopDrainsQueue(t *testing.T) {
	d := newDeps(t)
	const total = 5
	trips := make([]trip.StaleTrip, total)
	for i := range trips {
		trips[i] = stale(uuid.New())
	}

	d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).Return(trips, nil).Times(1)
	d.pusher.EXPECT().RequestPosition(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil).Times(total)

	w := newWorker(t, d, 2, 10)
	w.Start(context.Background())

	d.tick.Tick()
	for i := 0; i < total; i++ {
		waitResult(t, d.results, "queued")
	}

	if err := w.Stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	for i := 0; i < total; i++ {
		waitRequest(t, d.requests, "success")
	}
}

func TestWorker_PanicInOneTaskDoesNotStopPool(t *testing.T) {
	d := newDeps(t)
	panicking := stale(uuid.New())
	next := stale(uuid.New())

	d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).
		Return([]trip.StaleTrip{panicking, next}, nil).Times(1)

	started := make(chan struct{}, 2)
	d.pusher.EXPECT().RequestPosition(gomock.Any(), panicking.ID, panicking.DriverID).DoAndReturn(
		func(context.Context, uuid.UUID, uuid.UUID) error {
			started <- struct{}{}
			panic("gateway exploded")
		},
	).Times(1)
	d.pusher.EXPECT().RequestPosition(gomock.Any(), next.ID, next.DriverID).DoAndReturn(
		func(context.Context, uuid.UUID, uuid.UUID) error {
			started <- struct{}{}
			return nil
		},
	).Times(1)

	w := newWorker(t, d, 1, 4)
	w.Start(context.Background())
	defer func() { _ = w.Stop(context.Background()) }()

	d.tick.Tick()
	waitResult(t, d.results, "queued")
	waitResult(t, d.results, "queued")
	waitRequest(t, d.requests, "error")
	waitRequest(t, d.requests, "success")
	waitSignal(t, started, "panicking push")
	waitSignal(t, started, "next push")
}

func TestWorker_StopDeadlineCancelsPoolWithQueuedTasks(t *testing.T) {
	d := newDeps(t)
	blocker := stale(uuid.New())
	queuedFirst := stale(uuid.New())
	queuedSecond := stale(uuid.New())

	d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).
		Return([]trip.StaleTrip{blocker, queuedFirst, queuedSecond}, nil).Times(1)

	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()

	started := make(chan struct{}, 1)
	late := make(chan struct{}, 2)
	d.pusher.EXPECT().RequestPosition(gomock.Any(), blocker.ID, blocker.DriverID).DoAndReturn(
		func(context.Context, uuid.UUID, uuid.UUID) error {
			started <- struct{}{}
			<-release
			return nil
		},
	).Times(1)
	for _, tr := range []trip.StaleTrip{queuedFirst, queuedSecond} {
		d.pusher.EXPECT().RequestPosition(gomock.Any(), tr.ID, tr.DriverID).DoAndReturn(
			func(context.Context, uuid.UUID, uuid.UUID) error {
				late <- struct{}{}
				return nil
			},
		).AnyTimes()
	}

	w := newWorker(t, d, 1, 3)
	w.Start(context.Background())

	d.tick.Tick()
	for i := 0; i < 3; i++ {
		waitResult(t, d.results, "queued")
	}
	waitSignal(t, started, "first push")

	stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := w.Stop(stopCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop error = %v, want context.DeadlineExceeded", err)
	}

	unblock()
	select {
	case <-late:
		t.Fatal("a queued push started after the Stop deadline")
	case <-time.After(200 * time.Millisecond):
	}
	waitRequest(t, d.requests, "success")
}

func TestWorker_WaitsCheckIntervalFromActualSend(t *testing.T) {
	d := newDeps(t)
	target := stale(uuid.New())
	clock := newFakeClock()

	d.repo.EXPECT().StaleTrips(gomock.Any(), gomock.Any()).
		Return([]trip.StaleTrip{target}, nil).Times(3)

	var pushes atomic.Int32
	d.pusher.EXPECT().RequestPosition(gomock.Any(), target.ID, target.DriverID).DoAndReturn(
		func(context.Context, uuid.UUID, uuid.UUID) error {
			pushes.Add(1)
			return nil
		},
	).Times(2)

	w := newWorkerWithClock(t, d, 1, 4, 5*time.Second, clock.Now)
	w.Start(context.Background())
	defer func() { _ = w.Stop(context.Background()) }()

	d.tick.Tick()
	waitResult(t, d.results, "queued")
	waitRequest(t, d.requests, "success")

	d.tick.Tick()
	waitResult(t, d.results, "throttled")

	clock.Advance(5 * time.Second)
	d.tick.Tick()
	waitResult(t, d.results, "queued")
	waitRequest(t, d.requests, "success")

	if got := pushes.Load(); got != 2 {
		t.Fatalf("pushes = %d, want 2", got)
	}
}
