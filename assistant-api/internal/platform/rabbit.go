package platform

import (
	"context"
	"errors"
	"log"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const interpretQueue = "assistant.interpret.v1"
const executeQueue = "assistant.execute.v1"

type Broker struct{ URL string }

func (b Broker) open() (*amqp.Connection, *amqp.Channel, error) {
	conn, err := amqp.DialConfig(b.URL, amqp.Config{Dial: amqp.DefaultDial(4 * time.Second), Heartbeat: 10 * time.Second})
	if err != nil {
		return nil, nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	for _, name := range []string{interpretQueue, executeQueue} {
		args := amqp.Table{"x-queue-type": "quorum", "x-max-length": int32(250), "x-overflow": "reject-publish", "x-delivery-limit": int32(8)}
		if _, err = ch.QueueDeclare(name, true, false, false, false, args); err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
	}
	return conn, ch, nil
}

func (b Broker) Relay(ctx context.Context, s Store) {
	for ctx.Err() == nil {
		if err := b.relay(ctx, s); err != nil && ctx.Err() == nil {
			log.Printf("assistant queue publisher: %v", err)
		}
		if !sleep(ctx, time.Second) {
			return
		}
	}
}

func (b Broker) relay(ctx context.Context, s Store) error {
	conn, ch, err := b.open()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = ch.Confirm(false); err != nil {
		return err
	}
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	cleanup := time.NewTicker(time.Minute)
	defer cleanup.Stop()
	for ctx.Err() == nil {
		for range 200 {
			publishCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			sent, err := s.PublishNext(publishCtx, func(rctx context.Context, kind, id string) error {
				queue := interpretQueue
				if kind == "execute" {
					queue = executeQueue
				}
				confirmation, err := ch.PublishWithDeferredConfirmWithContext(rctx, "", queue, true, false, amqp.Publishing{DeliveryMode: amqp.Persistent, ContentType: "text/plain", MessageId: id, Body: []byte(id)})
				if err != nil {
					return err
				}
				ok, err := confirmation.WaitContext(rctx)
				if err == nil && !ok {
					return errors.New("publication rejected")
				}
				return err
			})
			cancel()
			if err != nil {
				return err
			}
			if !sent {
				break
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-cleanup.C:
			if err := s.Cleanup(ctx); err != nil {
				log.Printf("assistant cleanup: %v", err)
			}
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

func (b Broker) Consume(ctx context.Context, kind string, process func(context.Context, string) error) {
	queue := interpretQueue
	if kind == "execute" {
		queue = executeQueue
	}
	for ctx.Err() == nil {
		if err := b.consume(ctx, queue, process); err != nil && ctx.Err() == nil {
			log.Printf("assistant consumer: %v", err)
		}
		if !sleep(ctx, time.Second) {
			return
		}
	}
}

func (b Broker) consume(ctx context.Context, queue string, process func(context.Context, string) error) error {
	conn, ch, err := b.open()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = ch.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.ConsumeWithContext(ctx, queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for delivery := range deliveries {
		err = process(ctx, string(delivery.Body))
		if err != nil {
			_ = delivery.Reject(true)
			return err
		}
		if err = delivery.Ack(false); err != nil {
			return err
		}
	}
	return errors.New("delivery channel closed")
}

func sleep(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
