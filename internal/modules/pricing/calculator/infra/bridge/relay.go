package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/PapilioVPN/go-bridge/brokers/nats/publisher"
	"github.com/PapilioVPN/go-bridge/brokers/outbox"
	"github.com/ThreeDotsLabs/watermill/components/forwarder"
)

// Relay owns one reusable sender and the SDK worker. Configure before Start;
// Stop cancels and joins it before the process closes the borrowed database pool.
type Relay struct {
	Prices       *Publisher
	Config       publisher.Config
	CloseTimeout time.Duration
	Failed       func()

	sender *publisher.Publisher[Price]
	worker *forwarder.Forwarder
	cancel context.CancelFunc
	done   chan error
}

func (r *Relay) Start(ctx context.Context) error {
	var err error
	r.sender, err = publisher.New[Price](r.Config)
	if err != nil {
		return err
	}
	r.worker, err = r.Prices.Route.Relay(r.Prices.Pool, outbox.NATS(r.sender), outbox.RelayConfig{
		Forwarder: forwarder.Config{CloseTimeout: r.CloseTimeout},
	})
	if err != nil {
		return errors.Join(err, r.sender.Close(ctx))
	}
	runCtx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.done = make(chan error, 1)
	go func() {
		err := r.worker.Run(runCtx)
		r.done <- err
		if runCtx.Err() == nil && r.Failed != nil {
			r.Failed()
		}
	}()
	select {
	case <-r.worker.Running():
		return nil
	case err := <-r.done:
		cancel()
		return errors.Join(err, r.sender.Close(ctx))
	case <-ctx.Done():
		return errors.Join(ctx.Err(), r.Stop(ctx))
	}
}

func (r *Relay) Stop(ctx context.Context) error {
	r.cancel()
	closeErr := r.worker.Close()
	select {
	case err := <-r.done:
		if errors.Is(err, context.Canceled) {
			err = nil
		}
		return errors.Join(closeErr, err, r.sender.Close(ctx))
	case <-ctx.Done():
		return errors.Join(closeErr, ctx.Err(), r.sender.Close(ctx))
	}
}
