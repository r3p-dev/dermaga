package notify

import (
	"context"
	"sync"
	"time"
)

const defaultQueueSize = 64

type deliveryJob struct {
	settings Settings
	event    Event
}

// Dispatcher writes notifications asynchronously to separate email and webhook queues so one slow
// channel never blocks the other or blocks deploys/requests. On shutdown, queued items are drained
// with a bounded timeout before returning.
type Dispatcher struct {
	webhook *WebhookSender
	email   *EmailSender
	onFail  func(channel, event, reason string)

	emailCh   chan deliveryJob
	webhookCh chan deliveryJob
	wg        sync.WaitGroup
	once      sync.Once
	cancel    context.CancelFunc
}

// NewDispatcher creates and starts a Dispatcher with one worker goroutine per channel.
func NewDispatcher(ctx context.Context, webhook *WebhookSender, email *EmailSender, onFail func(channel, event, reason string)) *Dispatcher {
	if webhook == nil {
		webhook = &WebhookSender{}
	}
	if email == nil {
		email = &EmailSender{}
	}
	wctx, cancel := context.WithCancel(ctx)
	d := &Dispatcher{
		webhook:   webhook,
		email:     email,
		onFail:    onFail,
		emailCh:   make(chan deliveryJob, defaultQueueSize),
		webhookCh: make(chan deliveryJob, defaultQueueSize),
		cancel:    cancel,
	}
	d.wg.Add(2)
	go d.runChannel(wctx, "email", d.emailCh, func(c context.Context, j deliveryJob) error {
		return d.email.Send(c, j.settings, j.event)
	})
	go d.runChannel(wctx, "webhook", d.webhookCh, func(c context.Context, j deliveryJob) error {
		return d.webhook.Send(c, j.settings.WebhookURL, j.settings.WebhookFormat, j.event)
	})
	return d
}

// Enqueue non-blockingly queues ev for any enabled and configured channel.
// Without a saved channel, nothing is queued and no failure is recorded.
func (d *Dispatcher) Enqueue(s Settings, ev Event) {
	sw, ok := s.Events[ev.Event]
	if !ok {
		return
	}
	if sw.Email && s.HasSMTP() {
		select {
		case d.emailCh <- deliveryJob{settings: s, event: ev}:
		default:
			if d.onFail != nil {
				d.onFail("email", ev.Event, "notification queue is full")
			}
		}
	}
	if sw.Webhook && s.HasWebhook() {
		select {
		case d.webhookCh <- deliveryJob{settings: s, event: ev}:
		default:
			if d.onFail != nil {
				d.onFail("webhook", ev.Event, "notification queue is full")
			}
		}
	}
}

// Close stops accepting new work and waits for queued workers to exit.
func (d *Dispatcher) Close() {
	d.once.Do(func() {
		d.cancel()
		d.wg.Wait()
	})
}

func (d *Dispatcher) runChannel(ctx context.Context, name string, ch <-chan deliveryJob, send func(context.Context, deliveryJob) error) {
	defer d.wg.Done()
	for {
		select {
		case <-ctx.Done():
			// Best-effort drain with short timeout on shutdown; un-sent items are dropped cleanly
			// (the bell row is already persisted in SQLite).
			drainCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			for {
				select {
				case job := <-ch:
					_ = send(drainCtx, job)
				default:
					cancel()
					return
				}
			}
		case job := <-ch:
			if err := send(ctx, job); err != nil && d.onFail != nil {
				d.onFail(name, job.event.Event, err.Error())
			}
		}
	}
}
