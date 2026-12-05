package broker

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"rtk-hackaton/logistics/internal/jobs"
)

const eventType = "logistics.plan.requested.v1"
const deliveryLimit = 5
const messageTTL = 2 * time.Hour

type Queue struct {
	url, name  string
	publishers chan struct{}
	terminal   bool
}

func New(url, name string) *Queue {
	return &Queue{url: url, name: name, publishers: make(chan struct{}, 16)}
}

func (q *Queue) Publish(ctx context.Context, event jobs.Event) error {
	select {
	case q.publishers <- struct{}{}:
		defer func() { <-q.publishers }()
	default:
		return jobs.ErrQueueFull
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, socket, err := q.connect(ctx)
	if err != nil {
		return jobs.ErrUnavailable
	}
	defer socket.Close()
	deadline, _ := ctx.Deadline()
	if err = socket.SetDeadline(deadline); err != nil {
		return jobs.ErrUnavailable
	}
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer stop()
	channel, err := q.channel(conn)
	if err != nil {
		return jobs.ErrUnavailable
	}
	if err = channel.Confirm(false); err != nil {
		return jobs.ErrUnavailable
	}
	returned := channel.NotifyReturn(make(chan amqp.Return, 1))
	raw, err := json.Marshal(event)
	if err != nil {
		return jobs.ErrInvalid
	}
	confirmation, err := channel.PublishWithDeferredConfirmWithContext(ctx, "", q.name, true, false, amqp.Publishing{
		ContentType: "application/json", DeliveryMode: amqp.Persistent, Type: eventType,
		MessageId: event.JobID, CorrelationId: event.TraceID, Timestamp: event.RequestedAt, Body: raw,
	})
	if err != nil {
		return jobs.ErrUnavailable
	}
	ack, err := confirmation.WaitContext(ctx)
	if err != nil {
		return jobs.ErrUnavailable
	}
	if !ack {
		if conn.IsClosed() || channel.IsClosed() {
			return jobs.ErrUnavailable
		}
		return jobs.ErrQueueFull
	}
	select {
	case <-returned:
		return jobs.ErrUnavailable
	default:
		return nil
	}
}

func (q *Queue) Run(ctx context.Context, process func(context.Context, jobs.Event) error) {
	failures := q.failureQueue()
	q.run(ctx, func(ctx context.Context, delivery amqp.Delivery) error {
		return handle(ctx, delivery, process, failures.Publish)
	})
}

func (q *Queue) RunFailures(ctx context.Context, fail func(context.Context, jobs.Event) error) {
	q.failureQueue().run(ctx, func(ctx context.Context, delivery amqp.Delivery) error {
		event, valid := readEvent(delivery)
		if !valid {
			return delivery.Reject(false)
		}
		if err := untilSaved(ctx, 2*time.Second, func(attempt context.Context) error { return fail(attempt, event) }); err != nil {
			return err
		}
		return delivery.Ack(false)
	})
}

func (q *Queue) failureQueue() *Queue {
	queue := New(q.url, q.name+".failed")
	queue.terminal = true
	return queue
}

func (q *Queue) Ping(ctx context.Context) error {
	conn, socket, err := q.connect(ctx)
	if socket == nil {
		return err
	}
	defer socket.Close()
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		if err := socket.SetDeadline(deadline); err != nil {
			return err
		}
	}
	_ = conn.Close()
	return nil
}

func (q *Queue) run(ctx context.Context, handle func(context.Context, amqp.Delivery) error) {
	for ctx.Err() == nil {
		if err := q.consume(ctx, handle); err != nil && ctx.Err() == nil {
			log.Print("rabbitmq consumer disconnected")
		}
		if !pause(ctx, time.Second) {
			return
		}
	}
}

func (q *Queue) consume(ctx context.Context, handle func(context.Context, amqp.Delivery) error) error {
	connectionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, socket, err := q.connect(connectionCtx)
	if err != nil {
		return err
	}
	defer socket.Close()
	closeOnCancel := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer closeOnCancel()
	deadline, _ := connectionCtx.Deadline()
	if err = socket.SetDeadline(deadline); err != nil {
		return err
	}
	channel, err := q.channel(conn)
	if err != nil {
		return err
	}
	if err = channel.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := channel.ConsumeWithContext(ctx, q.name, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	if err = socket.SetDeadline(time.Time{}); err != nil {
		return err
	}
	for delivery := range deliveries {
		if err = handle(ctx, delivery); err != nil {
			return err
		}
	}
	return nil
}

func readEvent(delivery amqp.Delivery) (jobs.Event, bool) {
	var event jobs.Event
	if delivery.Type != eventType || len(delivery.Body) > 4096 || json.Unmarshal(delivery.Body, &event) != nil || !event.Valid() || delivery.MessageId != event.JobID {
		return jobs.Event{}, false
	}
	return event, true
}

func handle(ctx context.Context, delivery amqp.Delivery, process, fail func(context.Context, jobs.Event) error) error {
	event, valid := readEvent(delivery)
	if !valid {
		log.Print("service=logistics-worker outcome=rejected reason=invalid_message")
		return delivery.Reject(false)
	}
	started := time.Now()
	count := deliveryCount(delivery.Headers["x-delivery-count"])
	until := time.Now().Add(32 * time.Second)
	for {
		attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := process(attempt, event)
		cancel()
		if err == nil {
			log.Printf("service=logistics-worker job_id=%s trace_id=%s outcome=completed duration_ms=%d", event.JobID, event.TraceID, time.Since(started).Milliseconds())
			return delivery.Ack(false)
		}
		if !errors.Is(err, jobs.ErrBusy) || time.Now().After(until) {
			break
		}
		if !pause(ctx, time.Second) {
			return ctx.Err()
		}
	}
	if count >= deliveryLimit-1 {
		log.Printf("service=logistics-worker job_id=%s trace_id=%s outcome=exhausted duration_ms=%d", event.JobID, event.TraceID, time.Since(started).Milliseconds())
		if err := untilSaved(ctx, 5*time.Second, func(attempt context.Context) error { return fail(attempt, event) }); err != nil {
			return err
		}
		return delivery.Ack(false)
	}
	log.Printf("service=logistics-worker job_id=%s trace_id=%s outcome=deferred attempt=%d duration_ms=%d", event.JobID, event.TraceID, count+1, time.Since(started).Milliseconds())
	if !pause(ctx, time.Second<<min(count, 2)) {
		return ctx.Err()
	}
	return delivery.Reject(true)
}

func deliveryCount(value any) int64 {
	switch count := value.(type) {
	case int32:
		return max(0, int64(count))
	case int64:
		return max(0, count)
	default:
		return 0
	}
}

func untilSaved(ctx context.Context, timeout time.Duration, save func(context.Context) error) error {
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, timeout)
		err := save(attempt)
		cancel()
		if err == nil {
			return nil
		}
		if !pause(ctx, 2*time.Second) {
			break
		}
	}
	return ctx.Err()
}

func (q *Queue) connect(ctx context.Context) (*amqp.Connection, net.Conn, error) {
	var socket net.Conn
	conn, err := amqp.DialConfig(q.url, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial: func(network, address string) (net.Conn, error) {
			var err error
			socket, err = (&net.Dialer{}).DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			deadline, _ := ctx.Deadline()
			if err = socket.SetDeadline(deadline); err != nil {
				_ = socket.Close()
				return nil, err
			}
			return socket, nil
		},
	})
	return conn, socket, err
}

func (q *Queue) channel(conn *amqp.Connection) (*amqp.Channel, error) {
	channel, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	limit := int32(deliveryLimit)
	if q.terminal {
		limit = -1
	}
	_, err = channel.QueueDeclare(q.name, true, false, false, false, amqp.Table{
		"x-queue-type":     "quorum",
		"x-max-length":     int32(500),
		"x-overflow":       "reject-publish",
		"x-delivery-limit": limit,
		"x-message-ttl":    int32(messageTTL / time.Millisecond),
	})
	return channel, err
}

func pause(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
