package dispatch

import (
	"context"
	"time"

	"github.com/developer-friendly/serversnag/internal/models"
)

const (
	statusDispatched = "event_dispatched"
	flushEvery       = 200 * time.Millisecond
	flushSize        = 200
)

type failKey struct {
	batch uint64
	dest  int64
}

// record is the only goroutine that writes delivery bookkeeping to the
// store, so workers never wait on the database.
func (d *Dispatcher) record(ctx context.Context) {
	var buf []models.Delivery
	counted := map[failKey]struct{}{}
	tick := time.NewTicker(flushEvery)
	defer tick.Stop()
	write := func() {
		if len(buf) == 0 {
			return
		}
		// A fresh context: a shutdown must not lose the last batch.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := d.store.RecordDeliveries(wctx, buf); err != nil {
			d.log.Error().Err(err).Int("deliveries", len(buf)).Msg("record deliveries")
		}
		buf = buf[:0]
	}
	for {
		select {
		case <-ctx.Done():
			d.drainOutcomes(&buf, counted)
			write()
			return
		case <-tick.C:
			write()
		case done := <-d.flush:
			d.drainOutcomes(&buf, counted)
			write()
			close(done)
		case o := <-d.outcomes:
			d.apply(ctx, o, &buf, counted)
			if len(buf) >= flushSize {
				write()
			}
		}
	}
}

func (d *Dispatcher) drainOutcomes(buf *[]models.Delivery, counted map[failKey]struct{}) {
	for {
		select {
		case o := <-d.outcomes:
			d.apply(context.Background(), o, buf, counted)
		default:
			return
		}
	}
}

func (d *Dispatcher) apply(ctx context.Context, o outcome, buf *[]models.Delivery, counted map[failKey]struct{}) {
	ctx = context.WithoutCancel(ctx)
	if o.status == statusDispatched {
		if err := d.store.MarkEventDispatched(ctx, o.job.alert.EventID, time.Now()); err != nil {
			d.log.Error().Err(err).Int64("event_id", o.job.alert.EventID).Msg("mark event dispatched")
		}
		return
	}
	j := o.job
	*buf = append(*buf, models.Delivery{
		DestinationID: j.dest.ID, EventID: j.alert.EventID, Channel: string(j.dest.Channel),
		Status: o.status, ErrorCode: o.code, DetectedAt: j.alert.DetectedAt, SentAt: o.at,
	})
	id := j.dest.ID
	switch o.status {
	case resultSent:
		if err := d.store.ResetFailures(ctx, id); err != nil {
			d.log.Error().Err(err).Int64("destination_id", id).Msg("reset failures")
		}
	case resultGone:
		if err := d.store.Disable(ctx, id); err != nil {
			d.log.Error().Err(err).Int64("destination_id", id).Msg("disable destination")
		}
	case resultFailed:
		k := failKey{batch: j.batch, dest: id}
		if _, seen := counted[k]; seen {
			return
		}
		if len(counted) > 10000 {
			clear(counted)
		}
		counted[k] = struct{}{}
		n, err := d.store.RecordFailure(ctx, id, o.code)
		if err != nil {
			d.log.Error().Err(err).Int64("destination_id", id).Msg("record failure")
			return
		}
		if n >= d.cfg.FailureLimit {
			if err := d.store.Disable(ctx, id); err != nil {
				d.log.Error().Err(err).Int64("destination_id", id).Msg("disable destination")
			}
		}
	default:
	}
}
